package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"reflect"
	"runtime/debug"
	"strings"
	"sync"
)

const modulePath = "go.zerohttp.dev/client/v2"

// Version is the client runtime version. When the runtime is imported as a
// module dependency, the version recorded in the build information is used.
// Release builds can override it with -ldflags -X.
var Version = "devel"

// DefaultUserAgent is sent when no user agent is configured. It tracks
// [Version].
var DefaultUserAgent = "zhclient/" + Version

func init() {
	if Version == "devel" {
		if version := moduleVersion(); version != "" {
			Version = version
		}
	}
	DefaultUserAgent = "zhclient/" + Version
}

func moduleVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	return versionFromBuildInfo(info)
}

func versionFromBuildInfo(info *debug.BuildInfo) string {
	if info == nil {
		return ""
	}
	if version := usableVersion(info.Main); version != "" {
		return version
	}
	for _, dep := range info.Deps {
		if dep == nil || dep.Path != modulePath {
			continue
		}
		return usableVersion(*dep)
	}
	return ""
}

func usableVersion(mod debug.Module) string {
	if mod.Path != modulePath || mod.Version == "" || mod.Version == "(devel)" {
		return ""
	}
	return mod.Version
}

// DefaultMaxErrorBytes limits how much of an error response body is retained.
const DefaultMaxErrorBytes int64 = 1 << 20

// TokenSource supplies a bearer token for a request.
type TokenSource interface {
	Token(context.Context) (string, error)
}

// TokenSourceFunc adapts a function to [TokenSource].
type TokenSourceFunc func(context.Context) (string, error)

// Token implements [TokenSource].
func (f TokenSourceFunc) Token(ctx context.Context) (string, error) {
	return f(ctx)
}

// Option configures a [Client].
type Option func(*config) error

type config struct {
	baseURL          string
	httpClient       *http.Client
	jar              http.CookieJar
	cookieAuth       bool
	tokenSource      TokenSource
	basic            *basicAuth
	apiKey           *apiKey
	requestEditors   []RequestEditor
	responseEditors  []ResponseEditor
	csrf             *CSRFConfig
	refresh          *RefreshConfig
	unauthorized     func()
	userAgent        string
	maxErrorBytes    int64
	retry            *RetryConfig
	security         map[string]namedAuth
	apiVersionHeader string
	apiVersion       string
	defaultAccept    string
}

type basicAuth struct {
	username string
	password string
}

type apiKey struct {
	in    string
	name  string
	value string
}

// WithBaseURL sets the API base URL. It is required unless the generated
// client supplies a default from the OpenAPI servers list.
func WithBaseURL(baseURL string) Option {
	return func(cfg *config) error {
		cfg.baseURL = baseURL

		return nil
	}
}

// WithHTTPClient uses hc as the transport. The client takes a copy, so the
// original is not modified.
func WithHTTPClient(hc *http.Client) Option {
	return func(cfg *config) error {
		if hc == nil {
			return errors.New("client: HTTP client cannot be nil")
		}
		cfg.httpClient = hc

		return nil
	}
}

// WithCookieJar stores and sends cookies with jar.
func WithCookieJar(jar http.CookieJar) Option {
	return func(cfg *config) error {
		if jar == nil {
			return errors.New("client: cookie jar cannot be nil")
		}
		cfg.jar = jar

		return nil
	}
}

// WithCookieAuth enables an in-memory cookie jar, giving the client browser
// session semantics without a browser. A jar is also created automatically
// when CSRF or session refresh is configured and no jar is supplied.
func WithCookieAuth() Option {
	return func(cfg *config) error {
		cfg.cookieAuth = true

		return nil
	}
}

// WithBearerToken sends token as the bearer token on every request.
func WithBearerToken(token string) Option {
	return WithBearerTokenSource(TokenSourceFunc(func(context.Context) (string, error) {
		return token, nil
	}))
}

// WithBearerTokenSource calls src for every request and sends the returned
// token as a bearer token. An empty token is omitted.
func WithBearerTokenSource(src TokenSource) Option {
	return func(cfg *config) error {
		if src == nil {
			return errors.New("client: token source cannot be nil")
		}
		cfg.tokenSource = src

		return nil
	}
}

// WithBasicAuth sends HTTP basic authentication on every request.
func WithBasicAuth(username, password string) Option {
	return func(cfg *config) error {
		cfg.basic = &basicAuth{username: username, password: password}

		return nil
	}
}

// WithAPIKey sends an API key in a request header.
func WithAPIKey(name, value string) Option {
	return WithAPIKeyIn("header", name, value)
}

// WithAPIKeyIn sends an API key in a header, query parameter, or cookie. The
// location must be "header", "query", or "cookie".
func WithAPIKeyIn(in, name, value string) Option {
	return func(cfg *config) error {
		switch in {
		case "header", "query", "cookie":
		default:
			return fmt.Errorf("client: API key location %q must be header, query, or cookie", in)
		}
		if name == "" {
			return errors.New("client: API key name is required")
		}
		cfg.apiKey = &apiKey{in: in, name: name, value: value}

		return nil
	}
}

// WithRequestEditor adds an outgoing request editor.
func WithRequestEditor(editor RequestEditor) Option {
	return func(cfg *config) error {
		if editor == nil {
			return errors.New("client: request editor cannot be nil")
		}
		cfg.requestEditors = append(cfg.requestEditors, editor)

		return nil
	}
}

// WithResponseEditor adds a response editor.
func WithResponseEditor(editor ResponseEditor) Option {
	return func(cfg *config) error {
		if editor == nil {
			return errors.New("client: response editor cannot be nil")
		}
		cfg.responseEditors = append(cfg.responseEditors, editor)

		return nil
	}
}

// WithCSRF enables CSRF token management. If no cookie jar is configured, an
// in-memory jar is created so the CSRF cookie is retained.
func WithCSRF(csrf CSRFConfig) Option {
	return func(cfg *config) error {
		copied := csrf
		cfg.csrf = &copied

		return nil
	}
}

// WithSessionRefresh enables transparent session refresh on 401. If no cookie
// jar is configured, an in-memory jar is created so refreshed session cookies
// are retained.
func WithSessionRefresh(refresh RefreshConfig) Option {
	return func(cfg *config) error {
		copied := refresh
		cfg.refresh = &copied

		return nil
	}
}

// WithUnauthorizedHandler sets a callback invoked when the session cannot be
// refreshed. It is called without any client locks held and may block.
func WithUnauthorizedHandler(handler func()) Option {
	return func(cfg *config) error {
		cfg.unauthorized = handler

		return nil
	}
}

// WithUserAgent overrides the default user agent.
func WithUserAgent(userAgent string) Option {
	return func(cfg *config) error {
		cfg.userAgent = userAgent

		return nil
	}
}

// WithMaxErrorBytes changes how much of an error response body is retained.
func WithMaxErrorBytes(limit int64) Option {
	return func(cfg *config) error {
		if limit <= 0 {
			return errors.New("client: max error bytes must be positive")
		}
		cfg.maxErrorBytes = limit

		return nil
	}
}

// WithRetry enables opt-in request retries.
func WithRetry(retry RetryConfig) Option {
	return func(cfg *config) error {
		copied := retry
		cfg.retry = &copied

		return nil
	}
}

// Client is the runtime shared by generated zerohttp clients. It is safe for
// concurrent use.
type Client struct {
	baseURL          *url.URL
	httpClient       *http.Client
	requestEditors   []RequestEditor
	responseEditors  []ResponseEditor
	tokenSource      TokenSource
	basic            *basicAuth
	apiKey           *apiKey
	csrfConfig       *CSRFConfig
	refreshConfig    *RefreshConfig
	csrfManagers     map[string]*csrfManager
	refreshManagers  map[string]*refreshManager
	managersMu       sync.Mutex
	redirectGuard    bool
	unauthorized     func()
	userAgent        string
	maxErrorBytes    int64
	retry            *retryPolicy
	security         map[string]namedAuth
	apiVersionHeader string
	apiVersion       string
	defaultAccept    string
}

// New creates a client. WithBaseURL is required unless a generated client
// supplies a default.
func New(opts ...Option) (*Client, error) {
	cfg := config{
		userAgent:     DefaultUserAgent,
		maxErrorBytes: DefaultMaxErrorBytes,
	}
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}

	if cfg.baseURL == "" {
		return nil, errors.New("client: base URL is required")
	}
	baseURL, err := url.Parse(cfg.baseURL)
	if err != nil {
		return nil, fmt.Errorf("client: parse base URL: %w", err)
	}
	if baseURL.Scheme != "http" && baseURL.Scheme != "https" {
		return nil, fmt.Errorf("client: base URL scheme %q must be http or https", baseURL.Scheme)
	}
	if baseURL.Host == "" {
		return nil, errors.New("client: base URL must include a host")
	}
	if cfg.tokenSource != nil && cfg.basic != nil {
		return nil, errors.New("client: bearer and basic authentication are mutually exclusive")
	}

	hc := cfg.httpClient
	if hc == nil {
		hc = http.DefaultClient
	}
	httpClient := *hc
	if cfg.jar != nil {
		httpClient.Jar = cfg.jar
	}
	if httpClient.Jar == nil && (cfg.cookieAuth || cfg.csrf != nil || cfg.refresh != nil) {
		jar, err := cookiejar.New(nil)
		if err != nil {
			return nil, fmt.Errorf("client: create cookie jar: %w", err)
		}
		httpClient.Jar = jar
	}
	redirectGuard := cfg.csrf != nil || cfg.refresh != nil ||
		cfg.tokenSource != nil || cfg.basic != nil || cfg.apiKey != nil ||
		cfg.cookieAuth || cfg.jar != nil || len(cfg.security) > 0 ||
		httpClient.Jar != nil
	// The guard only blocks redirects for requests that carry credentials,
	// which send marks by attaching the session origin to the request.
	httpClient.CheckRedirect = sessionRedirectGuard(httpClient.CheckRedirect)

	c := &Client{
		baseURL:          baseURL,
		httpClient:       &httpClient,
		requestEditors:   cfg.requestEditors,
		responseEditors:  cfg.responseEditors,
		tokenSource:      cfg.tokenSource,
		basic:            cfg.basic,
		apiKey:           cfg.apiKey,
		unauthorized:     cfg.unauthorized,
		userAgent:        cfg.userAgent,
		maxErrorBytes:    cfg.maxErrorBytes,
		security:         cfg.security,
		apiVersionHeader: cfg.apiVersionHeader,
		apiVersion:       cfg.apiVersion,
		defaultAccept:    cfg.defaultAccept,
		csrfManagers:     make(map[string]*csrfManager),
		refreshManagers:  make(map[string]*refreshManager),
		redirectGuard:    redirectGuard,
	}
	if cfg.csrf != nil {
		copied := *cfg.csrf
		c.csrfConfig = &copied
		csrf, err := newCSRFManager(c, copied)
		if err != nil {
			return nil, err
		}
		c.csrfManagers[c.sessionKey("")] = csrf
	}
	if cfg.refresh != nil {
		copied := *cfg.refresh
		c.refreshConfig = &copied
		refresh, err := newRefreshManager(c, copied)
		if err != nil {
			return nil, err
		}
		c.refreshManagers[c.sessionKey("")] = refresh
	}
	if cfg.retry != nil {
		retry, err := newRetryPolicy(*cfg.retry)
		if err != nil {
			return nil, err
		}
		c.retry = retry
	}

	return c, nil
}

// BaseURL returns the configured base URL.
func (c *Client) BaseURL() string {
	return c.baseURL.String()
}

// HTTPClient returns the HTTP client used for requests. It may be modified,
// for example to change the transport.
func (c *Client) HTTPClient() *http.Client {
	return c.httpClient
}

// CSRFToken returns the current CSRF token, or an empty string when CSRF is
// not configured or no token has been seen.
func (c *Client) CSRFToken() string {
	manager := c.csrfManager("")
	if manager == nil {
		return ""
	}

	return manager.tokenValue()
}

// FetchCSRFToken fetches a new CSRF token eagerly. It returns an error when
// CSRF is not configured.
func (c *Client) FetchCSRFToken(ctx context.Context) error {
	manager := c.csrfManager("")
	if manager == nil {
		return errors.New("client: CSRF is not configured")
	}

	return manager.fetch(ctx, true, "")
}

// Refresh performs a session refresh eagerly. It returns an error when session
// refresh is not configured.
func (c *Client) Refresh(ctx context.Context) error {
	manager := c.refreshManager("")
	if manager == nil {
		return errors.New("client: session refresh is not configured")
	}

	return manager.refresh(ctx, 0, true, "")
}

// Do sends req and decodes a successful JSON response into out. Pass a nil out
// when the operation has no response body.
func (c *Client) Do(ctx context.Context, req Request, out any) error {
	if err := validateRequest(req); err != nil {
		return err
	}
	body, contentType, replayable, err := prepareRequest(req)
	if err != nil {
		return err
	}

	resp, err := c.do(ctx, req, body, contentType, doOptions{
		allowCSRF:    replayable,
		allowRefresh: replayable,
		skipRetry:    !replayable,
	})
	if err != nil {
		return err
	}

	return decodeResponse(resp, out)
}

// Stream is a successful response whose body is read by the caller. Close the
// Body when finished.
type Stream struct {
	StatusCode  int
	Header      http.Header
	ContentType string
	Body        io.ReadCloser
	Request     *http.Request
}

// Close closes the stream body.
func (s *Stream) Close() error {
	if s == nil || s.Body == nil {
		return nil
	}
	return s.Body.Close()
}

// DoStream sends req and returns a successful response without reading its
// body. Response editors do not run for a streamed success body. A streaming
// request body (Request.BodyReader) disables transparent CSRF retry, session
// refresh, and request retries because it cannot be replayed.
func (c *Client) DoStream(ctx context.Context, req Request) (*Stream, error) {
	if err := validateRequest(req); err != nil {
		return nil, err
	}
	body, contentType, replayable, err := prepareRequest(req)
	if err != nil {
		return nil, err
	}

	resp, err := c.do(ctx, req, body, contentType, doOptions{
		allowCSRF:    replayable,
		allowRefresh: replayable,
		skipRetry:    !replayable,
		stream:       true,
	})
	if err != nil {
		return nil, err
	}

	stream := &Stream{
		StatusCode:  resp.status,
		Header:      resp.header.Clone(),
		ContentType: resp.contentType,
		Request:     resp.request,
	}
	if resp.bodyReader != nil {
		stream.Body = resp.bodyReader
	} else {
		stream.Body = io.NopCloser(bytes.NewReader(resp.body))
	}
	return stream, nil
}

func validateRequest(req Request) error {
	if strings.TrimSpace(req.Method) == "" {
		return errors.New("client: request method is required")
	}
	if req.Path == "" {
		return errors.New("client: request path is required")
	}
	if req.JSON != nil && (req.Body != nil || req.BodyReader != nil) {
		return errors.New("client: request JSON and body are mutually exclusive")
	}
	if req.Body != nil && req.BodyReader != nil {
		return errors.New("client: request body and body reader are mutually exclusive")
	}
	return nil
}

// prepareRequest encodes a JSON body and reports whether the body can be
// replayed for a retry or an authentication challenge.
func prepareRequest(req Request) ([]byte, string, bool, error) {
	body := req.Body
	contentType := req.ContentType
	if req.JSON != nil {
		encoded, err := json.Marshal(req.JSON)
		if err != nil {
			return nil, "", false, fmt.Errorf("client: encode request body: %w", err)
		}
		body = encoded
		if contentType == "" {
			contentType = "application/json"
		}
	}
	return body, contentType, req.BodyReader == nil, nil
}

type doOptions struct {
	allowCSRF      bool
	allowRefresh   bool
	skipRetry      bool
	skipCSRF       bool
	refreshRequest bool
	stream         bool
	// maxBodyBytes caps a successful response body. Zero leaves it unbounded.
	maxBodyBytes int64
}

type attemptState struct {
	refreshed    bool
	csrfAttempts int
}

// DoText sends req and returns a successful response body as text. Response
// editors run before the body is returned.
func (c *Client) DoText(ctx context.Context, req Request) (string, error) {
	if err := validateRequest(req); err != nil {
		return "", err
	}
	body, contentType, replayable, err := prepareRequest(req)
	if err != nil {
		return "", err
	}

	resp, err := c.do(ctx, req, body, contentType, doOptions{
		allowCSRF:    replayable,
		allowRefresh: replayable,
		skipRetry:    !replayable,
	})
	if err != nil {
		return "", err
	}
	return string(resp.body), nil
}

func (c *Client) do(ctx context.Context, req Request, body []byte, contentType string, opts doOptions) (*response, error) {
	state := attemptState{}
	sessionBase, requestSession := c.sessionBaseURL(req)
	var csrf *csrfManager
	if opts.allowCSRF && requestSession {
		csrf = c.csrfManager(sessionBase)
	}
	var refresh *refreshManager
	if opts.allowRefresh && requestSession {
		refresh = c.refreshManager(sessionBase)
	}
	for attempt := 0; ; attempt++ {
		var revision uint64
		if refresh != nil {
			revision = refresh.revision()
		}
		csrfToken := ""
		if csrf != nil {
			csrfToken = csrf.tokenValue()
		}

		resp, err := c.send(ctx, req, body, contentType, opts)
		if err != nil {
			if !opts.skipRetry && c.retry != nil && attempt < c.retry.maxAttempts-1 && c.retry.retryableError(err, req) {
				if err := c.retry.wait(ctx, attempt, 0); err != nil {
					return nil, err
				}
				continue
			}
			return nil, err
		}

		if (resp.status >= 200 && resp.status < 300) ||
			(req.AllowNotModified && resp.status == http.StatusNotModified) {
			return resp, nil
		}

		apiErr := c.newError(resp)

		if csrf != nil && resp.session && apiErr.StatusCode == http.StatusForbidden &&
			state.csrfAttempts < csrf.maxRetries && isCSRFProblem(apiErr.Problem) {
			state.csrfAttempts++
			if rotated := resp.header.Get(csrf.headerName); rotated != "" && rotated != csrfToken {
				// The failed response supplied a new token; retry with it
				// instead of asking the token endpoint again.
				continue
			}
			if err := c.refetchCSRF(ctx, csrf, sessionBase, opts); err != nil {
				return nil, err
			}
			continue
		}

		if refresh != nil && resp.session && apiErr.StatusCode == http.StatusUnauthorized &&
			!refresh.isAuthPath(req.Path) {
			if state.refreshed {
				c.notifyUnauthorized()
				return nil, decodeError(req, apiErr)
			}
			if err := refresh.refresh(ctx, revision, false, sessionBase); err != nil {
				if isUnauthorizedProblem(err) {
					c.notifyUnauthorized()
				}
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return nil, err
				}
				return nil, decodeError(req, apiErr)
			}
			state.refreshed = true
			continue
		}

		if !opts.skipRetry && c.retry != nil && attempt < c.retry.maxAttempts-1 && c.retry.retryableStatus(resp.status, req) {
			if err := c.retry.wait(ctx, attempt, retryAfter(resp.header)); err != nil {
				return nil, err
			}
			continue
		}

		return nil, decodeError(req, apiErr)
	}
}

// isNilValue reports whether value is nil, including a typed nil pointer
// stored in a non-nil interface.
func isNilValue(value any) bool {
	if value == nil {
		return true
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return rv.IsNil()
	default:
		return false
	}
}

// decodeError returns the typed error requested by req, or the base error when
// the request does not carry an error decoder.
func decodeError(req Request, apiErr *Error) error {
	decoder := req.ErrorDecoder
	if isNilValue(decoder) {
		return apiErr
	}
	if err := decoder.DecodeError(apiErr); err != nil {
		return &DecodeError{
			StatusCode:  apiErr.StatusCode,
			ContentType: apiErr.Header.Get("Content-Type"),
			Body:        apiErr.Body,
			Err:         err,
		}
	}
	return decoder
}

type response struct {
	status      int
	header      http.Header
	body        []byte
	contentType string
	request     *http.Request
	bodyReader  io.ReadCloser
	session     bool
}

// csrfRefreshContext returns the refresh manager that can recover a CSRF
// bootstrap failure and the generation captured before the bootstrap starts.
// Requests that are themselves refreshes do not recurse.
func (c *Client) csrfRefreshContext(
	sessionBase string,
	opts doOptions,
) (*refreshManager, uint64) {
	if opts.refreshRequest {
		return nil, 0
	}
	refresh := c.refreshManager(sessionBase)
	if refresh == nil {
		return nil, 0
	}
	return refresh, refresh.revision()
}

// ensureCSRF ensures a token is available. When the token endpoint rejects an
// expired session, it refreshes once without a CSRF token so the two bootstrap
// paths cannot deadlock. Bootstrap failures are not retried by the transport.
func (c *Client) ensureCSRF(
	ctx context.Context,
	csrf *csrfManager,
	sessionBase string,
	opts doOptions,
) error {
	refresh, revision := c.csrfRefreshContext(sessionBase, opts)
	err := csrf.ensure(ctx, sessionBase)
	if err != nil && refresh != nil && isUnauthorizedProblem(err) {
		if refreshErr := refresh.refreshWithoutCSRF(ctx, revision, false, sessionBase); refreshErr == nil {
			err = csrf.ensure(ctx, sessionBase)
		} else if isUnauthorizedProblem(refreshErr) {
			c.notifyUnauthorized()
		}
	}
	if err != nil {
		return nonRetryable(&csrfBootstrapError{err: err})
	}
	return nil
}

// refetchCSRF fetches a fresh token after a CSRF rejection. It applies the
// same expired-session recovery as the pre-send bootstrap.
func (c *Client) refetchCSRF(
	ctx context.Context,
	csrf *csrfManager,
	sessionBase string,
	opts doOptions,
) error {
	refresh, revision := c.csrfRefreshContext(sessionBase, opts)
	err := csrf.fetch(ctx, true, sessionBase)
	if err != nil && refresh != nil && isUnauthorizedProblem(err) {
		if refreshErr := refresh.refreshWithoutCSRF(ctx, revision, false, sessionBase); refreshErr == nil {
			err = csrf.fetch(ctx, true, sessionBase)
		} else if isUnauthorizedProblem(refreshErr) {
			c.notifyUnauthorized()
		}
	}
	return err
}

func (c *Client) send(ctx context.Context, req Request, body []byte, contentType string, opts doOptions) (*response, error) {
	u, err := c.resolveURL(req.Path, req.BaseURL)
	if err != nil {
		return nil, nonRetryable(err)
	}
	sessionBase, session := c.sessionBaseURL(req)
	var csrf *csrfManager
	if c.csrfConfig != nil && session {
		csrf = c.csrfManager(sessionBase)
	}
	if csrf != nil && !opts.skipCSRF && !csrf.isSafe(req.Method) {
		if err := c.ensureCSRF(ctx, csrf, sessionBase, opts); err != nil {
			return nil, err
		}
	}

	header := make(http.Header, len(req.Header)+4)
	for name, values := range req.Header {
		header[name] = append([]string(nil), values...)
	}
	query := make(url.Values, len(req.Query))
	for name, values := range req.Query {
		query[name] = append([]string(nil), values...)
	}
	cookies := append([]*http.Cookie(nil), req.Cookies...)

	if err := c.applyAuth(ctx, req, header, query, &cookies); err != nil {
		return nil, nonRetryable(err)
	}

	if c.apiVersionHeader != "" && header.Get(c.apiVersionHeader) == "" {
		header.Set(c.apiVersionHeader, c.apiVersion)
	}
	if header.Get("Accept") == "" {
		accept := req.Accept
		if accept == "" {
			accept = c.defaultAccept
		}
		if accept == "" {
			accept = "application/json"
		}
		header.Set("Accept", accept)
	}
	if header.Get("User-Agent") == "" && c.userAgent != "" {
		header.Set("User-Agent", c.userAgent)
	}
	if contentType != "" && header.Get("Content-Type") == "" {
		header.Set("Content-Type", contentType)
	}
	if csrf != nil && !opts.skipCSRF && !csrf.isSafe(req.Method) {
		if token := csrf.tokenValue(); token != "" && header.Get(csrf.headerName) == "" {
			header.Set(csrf.headerName, token)
		}
	}
	csrfSensitive := csrf != nil &&
		(opts.skipCSRF || (!csrf.isSafe(req.Method) && header.Get(csrf.headerName) != ""))
	redirectSensitive := csrfSensitive || c.redirectGuard ||
		len(req.Security) > 0 || len(req.Cookies) > 0 ||
		header.Get("Authorization") != "" || header.Get("Cookie") != ""
	if len(query) > 0 {
		merged, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			return nil, nonRetryable(fmt.Errorf("client: parse URL query: %w", err))
		}
		for name, values := range query {
			merged[name] = append(merged[name], values...)
		}
		u.RawQuery = merged.Encode()
	}
	if req.RawQuery != "" {
		raw := strings.TrimPrefix(req.RawQuery, "&")
		if u.RawQuery == "" {
			u.RawQuery = raw
		} else {
			u.RawQuery += "&" + raw
		}
	}

	var reader io.Reader
	switch {
	case req.BodyReader != nil:
		reader = req.BodyReader
	case body != nil:
		reader = bytes.NewReader(body)
	}
	httpReq, err := http.NewRequestWithContext(ctx, req.Method, u.String(), reader)
	if err != nil {
		return nil, nonRetryable(fmt.Errorf("client: create request: %w", err))
	}
	httpReq.Header = header
	if host := httpReq.Header.Get("Host"); host != "" {
		httpReq.Host = host
		httpReq.Header.Del("Host")
	}
	for _, cookie := range cookies {
		if cookie != nil {
			httpReq.AddCookie(cookie)
		}
	}
	if redirectSensitive {
		origin := u.Scheme + "://" + u.Host
		httpReq = httpReq.WithContext(
			context.WithValue(httpReq.Context(), sessionOriginKey{}, origin),
		)
	}

	for _, editor := range c.requestEditors {
		if err := editor(ctx, httpReq); err != nil {
			return nil, nonRetryable(err)
		}
	}

	httpResp, err := c.httpClient.Do(httpReq)
	if err != nil {
		if errors.Is(err, errCrossOriginRedirect) {
			return nil, nonRetryable(err)
		}
		return nil, err
	}

	sessionResponse := session
	if httpResp.Request != nil {
		sessionResponse = sessionResponse && sameOrigin(httpResp.Request.URL, u)
	}
	if csrf != nil && sessionResponse {
		csrf.observe(httpResp.Header)
	}

	if opts.stream && httpResp.StatusCode >= 200 && httpResp.StatusCode < 300 {
		return &response{
			status:      httpResp.StatusCode,
			header:      httpResp.Header.Clone(),
			contentType: httpResp.Header.Get("Content-Type"),
			request:     httpReq,
			bodyReader:  httpResp.Body,
			session:     sessionResponse,
		}, nil
	}

	defer func() {
		_ = httpResp.Body.Close()
	}()

	var data []byte
	switch {
	case httpResp.StatusCode >= 300:
		data, err = io.ReadAll(io.LimitReader(httpResp.Body, c.maxErrorBytes))
	case opts.maxBodyBytes > 0:
		data, err = io.ReadAll(io.LimitReader(httpResp.Body, opts.maxBodyBytes))
	default:
		data, err = io.ReadAll(httpResp.Body)
	}
	if err != nil {
		return nil, fmt.Errorf("client: read response body: %w", err)
	}

	for _, editor := range c.responseEditors {
		synthetic := &http.Response{
			Status:        httpResp.Status,
			StatusCode:    httpResp.StatusCode,
			Proto:         httpResp.Proto,
			ProtoMajor:    httpResp.ProtoMajor,
			ProtoMinor:    httpResp.ProtoMinor,
			Header:        httpResp.Header.Clone(),
			Body:          io.NopCloser(bytes.NewReader(data)),
			ContentLength: int64(len(data)),
			Trailer:       httpResp.Trailer.Clone(),
			Request:       httpReq,
		}
		if err := editor(ctx, synthetic); err != nil {
			_ = synthetic.Body.Close()
			return nil, nonRetryable(err)
		}
		_ = synthetic.Body.Close()
	}

	return &response{
		status:      httpResp.StatusCode,
		header:      httpResp.Header.Clone(),
		body:        data,
		contentType: httpResp.Header.Get("Content-Type"),
		request:     httpReq,
		session:     sessionResponse,
	}, nil
}

var errCrossOriginRedirect = errors.New("client: refused cross-origin redirect")

type sessionOriginKey struct{}

func sessionRedirectGuard(
	next func(*http.Request, []*http.Request) error,
) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if next != nil {
			if err := next(req, via); err != nil {
				return err
			}
		} else if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return rejectCrossOriginSessionRedirect(req, via)
	}
}

func rejectCrossOriginSessionRedirect(req *http.Request, via []*http.Request) error {
	raw, ok := req.Context().Value(sessionOriginKey{}).(string)
	if !ok {
		for _, previous := range via {
			raw, ok = previous.Context().Value(sessionOriginKey{}).(string)
			if ok {
				break
			}
		}
	}
	if !ok {
		return nil
	}
	origin, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("client: parse session origin: %w", err)
	}
	if sameOrigin(req.URL, origin) {
		return nil
	}
	return fmt.Errorf("%w to %s", errCrossOriginRedirect, req.URL.Redacted())
}

func (c *Client) sessionKey(baseOverride string) string {
	base := c.baseURL
	if baseOverride != "" {
		if parsed, err := url.Parse(baseOverride); err == nil {
			base = parsed
		}
	}
	key := strings.ToLower(base.Scheme) + "://" + originHost(base)
	if path := strings.TrimSuffix(base.EscapedPath(), "/"); path != "" {
		key += path
	}
	return key
}

func (c *Client) csrfManager(baseOverride string) *csrfManager {
	if c.csrfConfig == nil {
		return nil
	}
	key := c.sessionKey(baseOverride)
	c.managersMu.Lock()
	defer c.managersMu.Unlock()
	if manager := c.csrfManagers[key]; manager != nil {
		return manager
	}
	manager, err := newCSRFManager(c, *c.csrfConfig)
	if err != nil {
		return nil
	}
	if c.csrfManagers == nil {
		c.csrfManagers = make(map[string]*csrfManager)
	}
	c.csrfManagers[key] = manager
	return manager
}

func (c *Client) refreshManager(baseOverride string) *refreshManager {
	if c.refreshConfig == nil {
		return nil
	}
	key := c.sessionKey(baseOverride)
	c.managersMu.Lock()
	defer c.managersMu.Unlock()
	if manager := c.refreshManagers[key]; manager != nil {
		return manager
	}
	manager, err := newRefreshManager(c, *c.refreshConfig)
	if err != nil {
		return nil
	}
	if c.refreshManagers == nil {
		c.refreshManagers = make(map[string]*refreshManager)
	}
	c.refreshManagers[key] = manager
	return manager
}

// sessionBaseURL reports the base URL override for session endpoints and
// whether req targets the client origin. A request to another origin never
// uses managed CSRF or refresh.
func (c *Client) sessionBaseURL(req Request) (string, bool) {
	if req.BaseURL == "" {
		return "", true
	}
	parsed, err := url.Parse(req.BaseURL)
	if err != nil || !sameOrigin(parsed, c.baseURL) {
		return "", false
	}
	return req.BaseURL, true
}

func sameOrigin(a, b *url.URL) bool {
	if !strings.EqualFold(a.Scheme, b.Scheme) {
		return false
	}
	return strings.EqualFold(originHost(a), originHost(b))
}

func originHost(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	return net.JoinHostPort(host, port)
}

func (c *Client) resolveURL(reqPath, baseOverride string) (*url.URL, error) {
	if strings.HasPrefix(reqPath, "http://") || strings.HasPrefix(reqPath, "https://") {
		return nil, errors.New("client: request path must be relative to the base URL")
	}

	baseURL := c.baseURL
	if baseOverride != "" {
		parsed, err := url.Parse(baseOverride)
		if err != nil {
			return nil, fmt.Errorf("client: parse base URL override: %w", err)
		}
		if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, errors.New("client: base URL override must be an absolute http or https URL")
		}
		if parsed.User != nil {
			return nil, errors.New("client: base URL override must not contain user information")
		}
		baseURL = parsed
	}

	base := *baseURL
	base.RawQuery = ""
	base.Fragment = ""
	baseString := strings.TrimSuffix(base.String(), "/")
	if !strings.HasPrefix(reqPath, "/") {
		reqPath = "/" + reqPath
	}

	u, err := url.Parse(baseString + reqPath)
	if err != nil {
		return nil, err
	}
	if baseURL.RawQuery != "" {
		// A base URL may carry required parameters, such as an API version.
		baseQuery, err := url.ParseQuery(baseURL.RawQuery)
		if err != nil {
			return nil, fmt.Errorf("client: parse base URL query: %w", err)
		}
		for name, values := range u.Query() {
			baseQuery[name] = append(baseQuery[name], values...)
		}
		u.RawQuery = baseQuery.Encode()
	}
	return u, nil
}

func (c *Client) newError(resp *response) *Error {
	return &Error{
		StatusCode: resp.status,
		Header:     resp.header.Clone(),
		Problem:    decodeProblem(resp.status, resp.contentType, resp.body),
		Body:       resp.body,
		Request:    resp.request,
	}
}

func (c *Client) notifyUnauthorized() {
	if c.unauthorized != nil {
		c.unauthorized()
	}
}

// ResponseDecoder decodes a successful response using its status, headers, and
// raw body. Generated result types implement it for operations with multiple
// success statuses or response headers.
type ResponseDecoder interface {
	DecodeResponse(status int, header http.Header, body []byte) error
}

func decodeResponse(resp *response, out any) error {
	if out == nil {
		return nil
	}
	if isNilValue(out) {
		return &DecodeError{
			StatusCode:  resp.status,
			ContentType: resp.contentType,
			Body:        resp.body,
			Err:         errors.New("nil response target"),
		}
	}
	if decoder, ok := out.(ResponseDecoder); ok {
		if err := decoder.DecodeResponse(resp.status, resp.header.Clone(), resp.body); err != nil {
			return &DecodeError{
				StatusCode:  resp.status,
				ContentType: resp.contentType,
				Body:        resp.body,
				Err:         err,
			}
		}
		return nil
	}
	if len(resp.body) == 0 {
		return &DecodeError{
			StatusCode:  resp.status,
			ContentType: resp.contentType,
			Body:        resp.body,
			Err:         errors.New("empty response body"),
		}
	}
	if !isJSONContentType(resp.contentType) {
		return &DecodeError{
			StatusCode:  resp.status,
			ContentType: resp.contentType,
			Body:        resp.body,
			Err:         fmt.Errorf("unexpected content type %q", resp.contentType),
		}
	}
	if err := json.Unmarshal(resp.body, out); err != nil {
		return &DecodeError{
			StatusCode:  resp.status,
			ContentType: resp.contentType,
			Body:        resp.body,
			Err:         err,
		}
	}

	return nil
}
