package runner

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Severity ranks. A higher number is more severe.
var severityRank = map[string]int{
	"critical": 4,
	"high":     3,
	"medium":   2,
	"low":      1,
	"info":     0,
}

// ValidSeverity reports whether s is a known severity.
func ValidSeverity(s string) bool {
	_, ok := severityRank[s]
	return ok
}

// SeverityRank returns the rank of s, or -1 when s is unknown.
func SeverityRank(s string) int {
	if rank, ok := severityRank[s]; ok {
		return rank
	}
	return -1
}

// Options configures a run.
type Options struct {
	// BaseURL is the running fixture's base URL, for example
	// http://127.0.0.1:8099.
	BaseURL string

	// CasesDir is the directory searched recursively for case files.
	CasesDir string

	// Client is the HTTP client. Nil uses a client with a 10 second timeout.
	Client *http.Client

	// NoReset skips the POST /tests/meta/reset call before each case. Reset is
	// on by default because the fixture keeps state between cases.
	NoReset bool

	// Manifest, when set, filters cases by declared capability and enables the
	// fixture metadata check before the run.
	Manifest *Manifest

	// Compat, when set, applies declared per-case assertion overrides and skips.
	Compat *Compat

	// AllowDisabled permits running against a fixture that reports disabled
	// groups. It exists for the negative control and is not for conformance
	// runs.
	AllowDisabled bool

	// Profile selects the transport profile: http (default), tls, or mtls.
	// TLS profiles require a Manifest that declares the profile and its CA
	// (and client certificate for mtls) relative paths.
	Profile string

	// ShardIndex and ShardCount select one 1-based shard of the corpus for
	// parallel CI runs. Both zero disables sharding.
	ShardIndex int
	ShardCount int
}

// Normalize fills defaults.
func (o *Options) Normalize() {
	if o.BaseURL == "" {
		o.BaseURL = "http://127.0.0.1:8099"
	}
	if o.CasesDir == "" {
		o.CasesDir = "cases"
	}
	if o.Profile == "" {
		o.Profile = "http"
	}
	o.Profile = strings.ToLower(strings.TrimSpace(o.Profile))
}

// CaseResult is the outcome of one case.
type CaseResult struct {
	Case       *Case
	Failures   []string
	Err        error
	Skipped    bool
	SkipReason string
	Duration   time.Duration
}

// Passed reports whether the case passed. A skipped case is not a pass.
func (r CaseResult) Passed() bool {
	return !r.Skipped && r.Err == nil && len(r.Failures) == 0
}

// Failed reports whether the case ran and failed.
func (r CaseResult) Failed() bool {
	return !r.Skipped && !r.Passed()
}

// Run loads and executes every case below opts.CasesDir.
func Run(ctx context.Context, opts Options) ([]CaseResult, error) {
	opts.Normalize()
	allCases, err := LoadDir(opts.CasesDir)
	if err != nil {
		return nil, err
	}
	client, baseURL, tlsConfig, err := configureProfile(opts.Profile, opts.BaseURL, opts.Manifest, opts.Client)
	if err != nil {
		return nil, err
	}
	if opts.Compat != nil {
		if err := opts.Compat.ValidateCases(allCases); err != nil {
			return nil, err
		}
	}
	cases := casesForProfile(allCases, opts.Profile)
	if opts.ShardCount > 0 {
		if err := validateShard(opts.ShardIndex, opts.ShardCount); err != nil {
			return nil, err
		}
		cases = shardCases(cases, opts.ShardIndex, opts.ShardCount)
	} else if opts.ShardIndex != 0 {
		return nil, fmt.Errorf("shard index requires a shard count")
	}
	if len(cases) == 0 {
		return nil, fmt.Errorf("no cases run under profile %q", opts.Profile)
	}
	if opts.Manifest != nil {
		if err := checkFixtureMetadata(ctx, client, baseURL, opts.Manifest, opts.Profile, opts.AllowDisabled); err != nil {
			return nil, err
		}
	}

	results := make([]CaseResult, 0, len(cases))
	for _, c := range cases {
		result := CaseResult{Case: c}
		if skip, reason, err := opts.Compat.Apply(c); err != nil {
			result.Err = err
			results = append(results, result)
			continue
		} else if skip {
			result.Skipped = true
			result.SkipReason = reason
			results = append(results, result)
			continue
		}
		if opts.Manifest != nil {
			if missing := opts.Manifest.MissingCapabilities(c); len(missing) > 0 {
				result.Skipped = true
				result.SkipReason = "missing capabilities: " + strings.Join(missing, ", ")
				results = append(results, result)
				continue
			}
		}
		start := time.Now()
		if !opts.NoReset {
			if err := reset(ctx, client, baseURL); err != nil {
				result.Err = fmt.Errorf("reset before case: %w", err)
				result.Duration = time.Since(start)
				results = append(results, result)
				continue
			}
		}
		result.Failures, result.Err = runCase(ctx, client, baseURL, tlsConfig, c)
		result.Duration = time.Since(start)
		results = append(results, result)
	}
	return results, nil
}

func validateShard(index, count int) error {
	if count < 1 {
		return fmt.Errorf("shard count must be positive")
	}
	if index < 1 || index > count {
		return fmt.Errorf("shard index %d is outside 1..%d", index, count)
	}
	return nil
}

// shardFor assigns a case ID to a 1-based shard. FNV-1a keeps the assignment
// stable across runs and independent of case order.
func shardFor(caseID string, count int) int {
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(caseID))
	return int(hash.Sum64()%uint64(count)) + 1 //nolint:gosec // count is validated positive before sharding
}

func shardCases(cases []*Case, index, count int) []*Case {
	selected := make([]*Case, 0, len(cases)/count+1)
	for _, c := range cases {
		if shardFor(c.ID, count) == index {
			selected = append(selected, c)
		}
	}
	return selected
}

// fixtureMetadata is the subset of GET /tests/meta the runner consumes.
type fixtureMetadata struct {
	Contract     int      `json:"contract"`
	Name         string   `json:"name"`
	Capabilities []string `json:"capabilities"`
	Transports   []string `json:"transports"`
	Profiles     []string `json:"profiles"`
	Disabled     []string `json:"disabled"`
}

func fetchFixtureMetadata(ctx context.Context, client *http.Client, baseURL string) (*fixtureMetadata, error) {
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		strings.TrimRight(baseURL, "/")+"/tests/meta",
		nil,
	)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	var meta fixtureMetadata
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		return nil, fmt.Errorf("decode meta: %w", err)
	}
	return &meta, nil
}

func checkFixtureMetadata(
	ctx context.Context,
	client *http.Client,
	baseURL string,
	manifest *Manifest,
	profile string,
	allowDisabled bool,
) error {
	meta, err := fetchFixtureMetadata(ctx, client, baseURL)
	if err != nil {
		return fmt.Errorf("fixture metadata: %w", err)
	}
	if meta.Contract != 0 && meta.Contract != 1 {
		return fmt.Errorf("fixture reports unsupported contract version %d", meta.Contract)
	}
	if meta.Name != "" && meta.Name != manifest.Name {
		return fmt.Errorf("fixture name %q does not match manifest %q", meta.Name, manifest.Name)
	}
	if profile != "http" && !fixtureSupportsProfile(meta, profile) {
		return fmt.Errorf(
			"fixture does not report profile %q; available: %s",
			profile,
			profileSummary(meta.Profiles),
		)
	}
	if len(meta.Disabled) > 0 && !allowDisabled {
		return fmt.Errorf(
			"fixture reports disabled groups %s; conformance runs need the full stack",
			strings.Join(meta.Disabled, ", "),
		)
	}
	return nil
}

func runCase(
	ctx context.Context,
	client *http.Client,
	baseURL string,
	tlsConfig *tls.Config,
	c *Case,
) ([]string, error) {
	baseline := 0
	if c.Leak != nil {
		count, err := fetchLeakCount(ctx, client, baseURL, c.Leak)
		if err != nil {
			return nil, fmt.Errorf("leak baseline: %w", err)
		}
		baseline = count
	}

	failures, err := runSteps(ctx, client, baseURL, tlsConfig, c)
	if err != nil {
		return failures, err
	}
	if c.Leak != nil && len(failures) == 0 {
		failures = append(failures, checkLeak(ctx, client, baseURL, c.Leak, baseline)...)
	}
	return failures, nil
}

func runSteps(
	ctx context.Context,
	client *http.Client,
	baseURL string,
	tlsConfig *tls.Config,
	c *Case,
) ([]string, error) {
	vars := make(map[string]string)
	var jar *cookieJar
	if c.Cookies {
		jar = newCookieJar()
	}

	if c.Request != nil {
		_, failures, err := runStep(ctx, client, baseURL, tlsConfig, c, 0, *c.Request, *c.Expect, vars, jar)
		return failures, err
	}

	var failures []string
	for i := range c.Steps {
		step := c.Steps[i]
		resp, stepFailures, err := runStep(ctx, client, baseURL, tlsConfig, c, i, step.Request, step.Expect, vars, jar)
		if err != nil {
			return failures, fmt.Errorf("step %d: %w", i+1, err)
		}
		failures = append(failures, stepFailures...)
		if len(stepFailures) > 0 {
			// Later steps usually depend on this response, so stop rather than
			// reporting a cascade of missing-variable errors.
			return failures, nil
		}
		if err := applyCaptures(step.Capture, resp, vars); err != nil {
			return failures, fmt.Errorf("step %d: %w", i+1, err)
		}
	}
	return failures, nil
}

// defaultLeakEndpoint reports goroutine counts for leak assertions.
const defaultLeakEndpoint = "/tests/meta/goroutines"

func fetchLeakCount(ctx context.Context, client *http.Client, baseURL string, leak *LeakAssertion) (int, error) {
	endpoint := leak.Endpoint
	if endpoint == "" {
		endpoint = defaultLeakEndpoint
	}
	target, err := url.Parse(strings.TrimRight(baseURL, "/") + endpoint)
	if err != nil {
		return 0, err
	}
	query := target.Query()
	query.Set("match", leak.Match)
	target.RawQuery = query.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, err
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("%s returned %d", target.Path, resp.StatusCode)
	}
	var count struct {
		Matched int `json:"matched"`
	}
	if err := json.Unmarshal(body, &count); err != nil {
		return 0, fmt.Errorf("decode %s: %w", target.Path, err)
	}
	return count.Matched, nil
}

func checkLeak(ctx context.Context, client *http.Client, baseURL string, leak *LeakAssertion, baseline int) []string {
	settle := time.Duration(leak.SettleMillis) * time.Millisecond
	if settle <= 0 {
		settle = time.Second
	}
	deadline := time.Now().Add(settle)
	last := baseline
	peak := baseline
	for {
		count, err := fetchLeakCount(ctx, client, baseURL, leak)
		if err != nil {
			return []string{fmt.Sprintf("leak check: %v", err)}
		}
		last = count
		peak = max(peak, count)
		if count-baseline <= leak.MaxDelta {
			break
		}
		if !time.Now().Before(deadline) {
			last = count
			break
		}
		select {
		case <-ctx.Done():
			return []string{fmt.Sprintf("leak check: %v", ctx.Err())}
		case <-time.After(20 * time.Millisecond):
		}
	}
	if last-baseline > leak.MaxDelta {
		return []string{fmt.Sprintf(
			"leak: %d goroutines matching %q remained after %dms (baseline %d, delta %d, max %d)",
			last, leak.Match, settle/time.Millisecond, baseline, last-baseline, leak.MaxDelta,
		)}
	}
	if peak-baseline < leak.MinPeak {
		return []string{fmt.Sprintf(
			"leak: match %q never reached %d goroutines (peak delta %d)",
			leak.Match, leak.MinPeak, peak-baseline,
		)}
	}
	return nil
}

type response struct {
	StatusCode int
	Header     http.Header
	Trailer    http.Header
	Body       []byte
	Closed     bool
	TLS        *tls.ConnectionState
}

func runStep(
	ctx context.Context,
	client *http.Client,
	baseURL string,
	tlsConfig *tls.Config,
	c *Case,
	stepIndex int,
	request Request,
	expect Expect,
	vars map[string]string,
	jar *cookieJar,
) (*response, []string, error) {
	resolved, err := resolveRequest(request, vars)
	if err != nil {
		return nil, nil, err
	}
	if resolved.Path == "" {
		resolved.Path, err = substituteVariables(c.Endpoint, vars)
		if err != nil {
			return nil, nil, fmt.Errorf("endpoint: %w", err)
		}
	}
	if jar != nil {
		jar.addTo(&resolved)
	}
	if resolved.DelayMillis > 0 {
		timer := time.NewTimer(time.Duration(resolved.DelayMillis) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-timer.C:
		}
	}
	requestStart := time.Now()
	resp, err := doRequest(ctx, client, baseURL, tlsConfig, c, resolved)
	requestDuration := time.Since(requestStart)
	if err != nil {
		return nil, nil, err
	}
	if jar != nil {
		jar.store(resp)
	}

	failures := checkResponse(resp, expect)
	failures = append(failures, checkDuration(requestDuration, expect.Duration)...)
	if expect.Close {
		if request.Transport != "raw" {
			failures = append(failures, "connection: close assertion requires the raw transport")
		} else if !resp.Closed {
			failures = append(failures, "connection: want close, still open")
		}
	}
	if len(failures) == 0 {
		return resp, nil, nil
	}
	prefix := ""
	if len(c.Steps) > 0 {
		prefix = fmt.Sprintf("step %d: ", stepIndex+1)
	}
	for i := range failures {
		failures[i] = prefix + failures[i]
	}
	return resp, failures, nil
}

// opaqueReader hides the concrete reader type so net/http cannot infer a
// Content-Length, which forces chunked transfer encoding.
type opaqueReader struct {
	io.Reader
}

func doRequest(
	ctx context.Context,
	client *http.Client,
	baseURL string,
	tlsConfig *tls.Config,
	c *Case,
	request Request,
) (*response, error) {
	if request.Transport == "raw" {
		return doRawRequest(ctx, baseURL, tlsConfig, request)
	}
	if request.Transport == "upgrade" {
		return doUpgradeRequest(ctx, baseURL, tlsConfig, c, request)
	}

	url := strings.TrimRight(baseURL, "/") + c.evalPath(&request)

	var body io.Reader
	if request.Body != "" {
		if request.Chunked {
			body = opaqueReader{Reader: strings.NewReader(request.Body)}
		} else {
			body = strings.NewReader(request.Body)
		}
	}

	httpRequest, err := http.NewRequestWithContext(ctx, request.Method, url, body)
	if err != nil {
		return nil, err
	}
	if request.Host != "" {
		httpRequest.Host = request.Host
	}
	if !hasHeader(request.Headers, "Accept") {
		httpRequest.Header.Set("Accept", "application/json")
	}
	for name, value := range request.Headers {
		httpRequest.Header.Set(name, value)
	}
	if request.Chunked {
		httpRequest.ContentLength = 0
	}

	resp, err := client.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		resp.Body.Close()
		return nil, err
	}
	resp.Body.Close()
	result := &response{
		StatusCode: resp.StatusCode,
		Header:     resp.Header,
		Trailer:    resp.Trailer,
		Body:       responseBody,
	}
	if resp.TLS != nil {
		state := *resp.TLS
		result.TLS = &state
	}
	return result, nil
}

func doUpgradeRequest(
	ctx context.Context,
	baseURL string,
	tlsConfig *tls.Config,
	c *Case,
	request Request,
) (*response, error) {
	target, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}
	if target.Scheme != "http" && target.Scheme != "https" {
		return nil, fmt.Errorf("upgrade transport requires an http or https base URL")
	}
	if target.Host == "" {
		return nil, fmt.Errorf("base URL has no host")
	}
	if target.Scheme == "https" && tlsConfig == nil {
		return nil, fmt.Errorf("upgrade transport over https requires a TLS profile")
	}

	dialer := &net.Dialer{}
	conn, err := dialer.DialContext(ctx, "tcp", target.Host)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()

	var tlsState *tls.ConnectionState
	if target.Scheme == "https" {
		cfg := tlsConfig.Clone()
		if cfg.ServerName == "" {
			cfg.ServerName = target.Hostname()
		}
		tlsConn := tls.Client(conn, cfg)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return nil, err
		}
		conn = tlsConn
		state := tlsConn.ConnectionState()
		tlsState = &state
	}

	path := c.evalPath(&request)
	httpRequest, err := http.NewRequestWithContext(ctx, request.Method, target.Scheme+"://"+target.Host+path, nil)
	if err != nil {
		return nil, err
	}
	if request.Host != "" {
		httpRequest.Host = request.Host
	}
	for name, value := range request.Headers {
		httpRequest.Header.Set(name, value)
	}

	timeout := time.Second
	if request.Upgrade.ReadTimeoutMillis > 0 {
		timeout = time.Duration(request.Upgrade.ReadTimeoutMillis) * time.Millisecond
	}
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return nil, err
	}
	if err := httpRequest.Write(conn); err != nil {
		return nil, err
	}

	reader := bufio.NewReader(conn)
	resp, err := http.ReadResponse(reader, httpRequest)
	if err != nil {
		return nil, err
	}

	var body []byte
	if resp.StatusCode == http.StatusSwitchingProtocols {
		if request.Upgrade.Send != "" {
			if _, err := io.WriteString(conn, request.Upgrade.Send); err != nil {
				return nil, fmt.Errorf("write upgrade bytes: %w", err)
			}
		}
		if request.Upgrade.ReadBytes > 0 {
			body = make([]byte, request.Upgrade.ReadBytes)
			if _, err := io.ReadFull(reader, body); err != nil {
				return nil, fmt.Errorf("read upgrade bytes: %w", err)
			}
		}
	} else {
		body, err = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if err != nil {
			return nil, err
		}
	}

	return &response{
		StatusCode: resp.StatusCode,
		Header:     resp.Header,
		Trailer:    resp.Trailer,
		Body:       body,
		TLS:        tlsState,
	}, nil
}

func doRawRequest(ctx context.Context, baseURL string, tlsConfig *tls.Config, request Request) (*response, error) {
	target, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}
	if target.Scheme != "http" && target.Scheme != "https" {
		return nil, fmt.Errorf("raw transport requires an http or https base URL")
	}
	if target.Scheme == "https" && tlsConfig == nil {
		return nil, fmt.Errorf("raw transport over https requires a TLS profile")
	}
	authority := target.Host
	if authority == "" {
		return nil, fmt.Errorf("base URL has no host")
	}

	raw := strings.ReplaceAll(request.Raw, "{{authority}}", authority)

	dialer := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", authority)
	if err != nil {
		return nil, err
	}

	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		_ = conn.Close()
		return nil, err
	}
	var tlsState *tls.ConnectionState
	if target.Scheme == "https" {
		config := tlsConfig.Clone()
		if config.ServerName == "" {
			config.ServerName = target.Hostname()
		}
		tlsConn := tls.Client(conn, config)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("TLS handshake: %w", err)
		}
		state := tlsConn.ConnectionState()
		tlsState = &state
		conn = tlsConn
	}
	defer conn.Close()

	if _, err := io.WriteString(conn, raw); err != nil {
		return nil, fmt.Errorf("write raw request: %w", err)
	}

	httpResponse, err := http.ReadResponse(
		bufio.NewReader(conn),
		&http.Request{Method: rawMethod(raw)},
	)
	if err != nil {
		return nil, fmt.Errorf("read raw response: %w", err)
	}
	body, err := io.ReadAll(httpResponse.Body)
	httpResponse.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("read raw response body: %w", err)
	}

	closed := false
	_ = conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	var one [1]byte
	n, readErr := conn.Read(one[:])
	if errors.Is(readErr, io.EOF) || (readErr == nil && n == 0) {
		closed = true
	}

	return &response{
		StatusCode: httpResponse.StatusCode,
		Header:     httpResponse.Header,
		Trailer:    httpResponse.Trailer,
		Body:       body,
		Closed:     closed,
		TLS:        tlsState,
	}, nil
}

// rawMethod extracts the method token from a raw request line. It only affects
// response body handling for HEAD.
func rawMethod(raw string) string {
	line, _, _ := strings.Cut(raw, "\r\n")
	method, _, _ := strings.Cut(line, " ")
	if method == "" {
		return http.MethodGet
	}
	return method
}

func reset(ctx context.Context, client *http.Client, baseURL string) error {
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		strings.TrimRight(baseURL, "/")+"/tests/meta/reset",
		nil,
	)
	if err != nil {
		return err
	}
	resp, err := client.Do(request)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	return nil
}

func checkResponse(resp *response, expect Expect) []string {
	var failures []string
	if resp.StatusCode != expect.Status {
		failures = append(failures, fmt.Sprintf("status: want %d, got %d", expect.Status, resp.StatusCode))
	}

	failures = append(failures, checkHeaderSet("header", resp.Header, expect.Headers)...)
	failures = append(failures, checkHeaderSet("trailer", resp.Trailer, expect.Trailers)...)
	if expect.TLS != nil {
		failures = append(failures, checkTLS(resp.TLS, *expect.TLS)...)
	}

	if expect.Body != nil {
		failures = append(failures, checkBody(resp.Body, *expect.Body)...)
	}
	return failures
}

func checkHeaderSet(scope string, actual http.Header, assertions map[string]HeaderAssertion) []string {
	var failures []string
	names := make([]string, 0, len(assertions))
	for name := range assertions {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		assertion := assertions[name]
		values := actual.Values(name)
		joined := strings.Join(values, ", ")
		switch {
		case assertion.Absent:
			if len(values) > 0 {
				failures = append(failures, fmt.Sprintf("%s %s: want absent, got %q", scope, name, joined))
			}
		case assertion.Equals != nil:
			if joined != *assertion.Equals {
				failures = append(failures, fmt.Sprintf("%s %s: want equals %q, got %q", scope, name, *assertion.Equals, joined))
			}
		case assertion.Contains != nil:
			if !strings.Contains(joined, *assertion.Contains) {
				failures = append(failures, fmt.Sprintf("%s %s: want contains %q, got %q", scope, name, *assertion.Contains, joined))
			}
		case assertion.Matches != nil:
			ok, err := regexp.MatchString(*assertion.Matches, joined)
			if err != nil {
				failures = append(failures, fmt.Sprintf("%s %s: invalid regexp %q: %v", scope, name, *assertion.Matches, err))
			} else if !ok {
				failures = append(failures, fmt.Sprintf("%s %s: want matches %q, got %q", scope, name, *assertion.Matches, joined))
			}
		case assertion.Count != nil:
			if len(values) != *assertion.Count {
				failures = append(failures, fmt.Sprintf("%s %s: want count %d, got %d (%q)", scope, name, *assertion.Count, len(values), joined))
			}
		}
	}
	return failures
}

func checkDuration(elapsed time.Duration, assertion *DurationAssertion) []string {
	if assertion == nil {
		return nil
	}
	millis := elapsed.Milliseconds()
	var failures []string
	if assertion.MinMillis > 0 && millis < int64(assertion.MinMillis) {
		failures = append(failures, fmt.Sprintf("duration: want at least %dms, got %dms", assertion.MinMillis, millis))
	}
	if assertion.MaxMillis > 0 && millis > int64(assertion.MaxMillis) {
		failures = append(failures, fmt.Sprintf("duration: want at most %dms, got %dms", assertion.MaxMillis, millis))
	}
	return failures
}

func checkTLS(state *tls.ConnectionState, assertion TLSAssertion) []string {
	if state == nil {
		return []string{"tls: connection is not TLS"}
	}
	var failures []string
	version := tls.VersionName(state.Version)
	if assertion.MinVersion != "" {
		minRank, _ := tlsVersionRank(assertion.MinVersion)
		if int(state.Version) < minRank {
			failures = append(failures, fmt.Sprintf("tls version: want at least %s, got %s", assertion.MinVersion, version))
		}
	}
	if assertion.MaxVersion != "" {
		maxRank, _ := tlsVersionRank(assertion.MaxVersion)
		if int(state.Version) > maxRank {
			failures = append(failures, fmt.Sprintf("tls version: want at most %s, got %s", assertion.MaxVersion, version))
		}
	}
	if len(assertion.Ciphers) > 0 {
		cipher := tls.CipherSuiteName(state.CipherSuite)
		allowed := false
		for _, candidate := range assertion.Ciphers {
			if candidate == cipher {
				allowed = true
				break
			}
		}
		if !allowed {
			failures = append(failures, fmt.Sprintf("tls cipher: %s is not in %v", cipher, assertion.Ciphers))
		}
	}
	return failures
}

func checkBody(body []byte, assertion BodyAssertion) []string {
	switch {
	case assertion.Equals != nil:
		if string(body) != *assertion.Equals {
			return []string{fmt.Sprintf("body: want equals %q, got %q", *assertion.Equals, string(body))}
		}
	case assertion.JSON != nil:
		var got any
		if err := json.Unmarshal(body, &got); err != nil {
			return []string{fmt.Sprintf("body: want JSON subset, got invalid JSON %q: %v", string(body), err)}
		}
		if !jsonSubset(assertion.JSON, got) {
			want, _ := json.Marshal(assertion.JSON)
			gotJSON, _ := json.Marshal(got)
			return []string{fmt.Sprintf("body: want JSON subset %s, got %s", want, gotJSON)}
		}
	case assertion.Matches != nil:
		ok, err := regexp.MatchString(*assertion.Matches, string(body))
		if err != nil {
			return []string{fmt.Sprintf("body: invalid regexp %q: %v", *assertion.Matches, err)}
		}
		if !ok {
			return []string{fmt.Sprintf("body: want matches %q, got %q", *assertion.Matches, string(body))}
		}
	}
	return nil
}

func hasHeader(headers map[string]string, name string) bool {
	for key := range headers {
		if strings.EqualFold(key, name) {
			return true
		}
	}
	return false
}

// jsonSubset reports whether want is a recursive subset of got. Object keys in
// want must exist in got, arrays must have the same length, and scalars must be
// equal.
func jsonSubset(want, got any) bool {
	switch wantValue := want.(type) {
	case map[string]any:
		gotValue, ok := got.(map[string]any)
		if !ok {
			return false
		}
		for key, wantMember := range wantValue {
			gotMember, ok := gotValue[key]
			if !ok || !jsonSubset(wantMember, gotMember) {
				return false
			}
		}
		return true
	case []any:
		gotValue, ok := got.([]any)
		if !ok || len(gotValue) != len(wantValue) {
			return false
		}
		for i := range wantValue {
			if !jsonSubset(wantValue[i], gotValue[i]) {
				return false
			}
		}
		return true
	default:
		return reflect.DeepEqual(want, got)
	}
}

// DescribeSkip formats a skipped result for the CLI.
func DescribeSkip(result CaseResult) string {
	return fmt.Sprintf("SKIP %s (%s): %s", result.Case.ID, result.Case.Severity, result.SkipReason)
}

// DescribeFailure formats a result for the CLI.
func DescribeFailure(result CaseResult) string {
	var builder bytes.Buffer
	fmt.Fprintf(&builder, "FAIL %s (%s)\n", result.Case.ID, result.Case.Severity)
	if result.Err != nil {
		fmt.Fprintf(&builder, "  error: %v\n", result.Err)
	}
	for _, failure := range result.Failures {
		fmt.Fprintf(&builder, "  %s\n", failure)
	}
	return strings.TrimRight(builder.String(), "\n")
}
