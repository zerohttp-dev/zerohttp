// Package runner loads and executes security testkit cases.
package runner

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Case is one case file.
type Case struct {
	Schema     string    `json:"$schema,omitempty"`
	Version    int       `json:"version"`
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Group      string    `json:"group"`
	Requires   []string  `json:"requires,omitempty"`
	Negative   *Negative `json:"negative,omitempty"`
	Severity   string    `json:"severity"`
	Profiles   []string  `json:"profiles,omitempty"`
	Cookies    bool      `json:"cookies,omitempty"`
	References []string  `json:"references"`
	Endpoint   string    `json:"endpoint,omitempty"`
	Request    *Request  `json:"request,omitempty"`
	Expect     *Expect   `json:"expect,omitempty"`
	Steps      []Step    `json:"steps,omitempty"`
	pathOnDisk string
}

// Negative describes how a case participates in the per-case negative control.
// Exactly one of Guard and Exempt must be set when the object is present.
type Negative struct {
	// Guard names the capability whose absence this case must catch. When it
	// is empty, the case guards every capability in Requires, or its group.
	Guard string `json:"guard,omitempty"`

	// Exempt documents why the case does not need to fail when its capability
	// is disabled, such as an assertion that a feature is absent.
	Exempt string `json:"exempt,omitempty"`
}

// Step is one request and its expectation in a sequential case.
type Step struct {
	Request Request            `json:"request"`
	Expect  Expect             `json:"expect"`
	Capture map[string]Capture `json:"capture,omitempty"`
}

// Capture extracts a value from a response into a case-scoped variable.
// Exactly one source may be set.
type Capture struct {
	Header string `json:"header,omitempty"`
	Cookie string `json:"cookie,omitempty"`
	JSON   string `json:"json,omitempty"`
	Regex  string `json:"regex,omitempty"`
}

// Request describes one HTTP request. Transport is "http" (the default) or
// "raw". A raw request supplies complete bytes in Raw, with {{authority}}
// replaced by the target host and port.
type Request struct {
	Transport   string            `json:"transport,omitempty"`
	Method      string            `json:"method,omitempty"`
	Path        string            `json:"path,omitempty"`
	Host        string            `json:"host,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Body        string            `json:"body,omitempty"`
	Chunked     bool              `json:"chunked,omitempty"`
	Raw         string            `json:"raw,omitempty"`
	DelayMillis int               `json:"delayMillis,omitempty"`
}

// Expect describes the assertions for one response.
type Expect struct {
	Status  int                        `json:"status"`
	Headers map[string]HeaderAssertion `json:"headers,omitempty"`
	Body    *BodyAssertion             `json:"body,omitempty"`
	// Close requires the server to close the TCP connection after the
	// response. It is only supported with the raw transport.
	Close bool `json:"close,omitempty"`
}

// HeaderAssertion is one header assertion. Exactly one field is set.
type HeaderAssertion struct {
	Equals   *string `json:"equals,omitempty"`
	Contains *string `json:"contains,omitempty"`
	Matches  *string `json:"matches,omitempty"`
	Absent   bool    `json:"absent,omitempty"`
}

// BodyAssertion is one response body assertion. Exactly one field is set.
type BodyAssertion struct {
	Equals  *string `json:"equals,omitempty"`
	JSON    any     `json:"json,omitempty"`
	Matches *string `json:"matches,omitempty"`
}

var (
	caseIDPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*[a-z0-9]$`)
	groupPattern      = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	capabilityPattern = regexp.MustCompile(`^[a-z0-9]+([.-][a-z0-9]+)*$`)
	variablePattern   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// LoadDir loads every .json case below dir, validates it, and returns the
// cases sorted by ID.
func LoadDir(dir string) ([]*Case, error) {
	var cases []*Case
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			return nil
		}
		caseFile, err := loadFile(path)
		if err != nil {
			return err
		}
		cases = append(cases, caseFile)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(cases) == 0 {
		return nil, fmt.Errorf("no cases found under %q", dir)
	}
	seen := make(map[string]string, len(cases))
	for _, c := range cases {
		if previous, ok := seen[c.ID]; ok {
			return nil, fmt.Errorf("%s: duplicate case id %q (already in %s)", c.pathOnDisk, c.ID, previous)
		}
		seen[c.ID] = c.pathOnDisk
	}
	sort.Slice(cases, func(i, j int) bool { return cases[i].ID < cases[j].ID })
	return cases, nil
}

// LoadFile loads and validates one case file.
func LoadFile(path string) (*Case, error) {
	return loadFile(path)
}

func loadFile(path string) (*Case, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var c Case
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	c.pathOnDisk = path
	if err := c.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &c, nil
}

func (c *Case) validate() error {
	if c.Version != 1 {
		return fmt.Errorf("unsupported version %d", c.Version)
	}
	if !caseIDPattern.MatchString(c.ID) {
		return fmt.Errorf("invalid id %q", c.ID)
	}
	if c.Name == "" {
		return fmt.Errorf("name is required")
	}
	if !groupPattern.MatchString(c.Group) {
		return fmt.Errorf("invalid group %q (want lowercase letters, digits, and hyphens)", c.Group)
	}
	seenRequires := make(map[string]bool, len(c.Requires))
	for _, capability := range c.Requires {
		if !capabilityPattern.MatchString(capability) {
			return fmt.Errorf("invalid requires entry %q", capability)
		}
		if seenRequires[capability] {
			return fmt.Errorf("duplicate requires entry %q", capability)
		}
		seenRequires[capability] = true
	}
	if c.Negative != nil {
		if err := c.Negative.validate(); err != nil {
			return err
		}
	}
	if !ValidSeverity(c.Severity) {
		return fmt.Errorf("unknown severity %q", c.Severity)
	}
	seenProfiles := make(map[string]bool, len(c.Profiles))
	for _, profile := range c.Profiles {
		switch profile {
		case "http", "tls", "mtls":
		default:
			return fmt.Errorf("unknown profile %q", profile)
		}
		if seenProfiles[profile] {
			return fmt.Errorf("duplicate profile %q", profile)
		}
		seenProfiles[profile] = true
	}
	if len(c.References) == 0 {
		return fmt.Errorf("case must carry at least one public RFC/CWE reference")
	}

	hasSingle := c.Request != nil || c.Expect != nil
	hasSteps := len(c.Steps) > 0
	if hasSingle == hasSteps {
		return fmt.Errorf("exactly one of request/expect or steps is required")
	}
	if hasSingle && (c.Request == nil || c.Expect == nil) {
		return fmt.Errorf("request and expect must be set together")
	}

	if hasSingle {
		if err := c.validateRequest(c.Request, 0); err != nil {
			return err
		}
		if err := c.Expect.validate(); err != nil {
			return fmt.Errorf("expect: %w", err)
		}
		return nil
	}

	for i := range c.Steps {
		step := &c.Steps[i]
		if err := c.validateRequest(&step.Request, i); err != nil {
			return fmt.Errorf("step %d: %w", i+1, err)
		}
		if err := step.Expect.validate(); err != nil {
			return fmt.Errorf("step %d expect: %w", i+1, err)
		}
		for name, capture := range step.Capture {
			if err := validateCapture(name, capture); err != nil {
				return fmt.Errorf("step %d capture: %w", i+1, err)
			}
		}
	}
	if c.Cookies {
		for _, request := range c.requests() {
			if request.Transport == "raw" {
				return fmt.Errorf("cookies require the http transport; raw steps cannot use a cookie jar")
			}
		}
	}
	return nil
}

// validate checks that exactly one negative-control mode is set.
func (n *Negative) validate() error {
	guardSet := n.Guard != ""
	exemptSet := n.Exempt != ""
	if guardSet == exemptSet {
		return fmt.Errorf("negative must set exactly one of guard or exempt")
	}
	if guardSet && !capabilityPattern.MatchString(n.Guard) {
		return fmt.Errorf("invalid negative.guard %q", n.Guard)
	}
	if exemptSet && strings.TrimSpace(n.Exempt) == "" {
		return fmt.Errorf("negative.exempt must explain the exemption")
	}
	return nil
}

func validateCapture(name string, capture Capture) error {
	if !variablePattern.MatchString(name) {
		return fmt.Errorf("invalid variable name %q", name)
	}
	if name == "authority" {
		return fmt.Errorf("variable name %q is reserved", name)
	}
	sources := 0
	if capture.Header != "" {
		sources++
	}
	if capture.Cookie != "" {
		sources++
	}
	if capture.JSON != "" {
		sources++
	}
	if capture.Regex != "" {
		sources++
	}
	if sources != 1 {
		return fmt.Errorf("capture %q must set exactly one source", name)
	}
	if capture.Regex != "" {
		if _, err := regexp.Compile(capture.Regex); err != nil {
			return fmt.Errorf("capture %q regex: %w", name, err)
		}
	}
	if capture.JSON != "" {
		for _, segment := range strings.Split(capture.JSON, ".") {
			if segment == "" {
				return fmt.Errorf("capture %q has an empty JSON path segment", name)
			}
		}
	}
	return nil
}

// requests returns every request in a case.
func (c *Case) requests() []*Request {
	if c.Request != nil {
		return []*Request{c.Request}
	}
	requests := make([]*Request, 0, len(c.Steps))
	for i := range c.Steps {
		requests = append(requests, &c.Steps[i].Request)
	}
	return requests
}

func (c *Case) validateRequest(req *Request, _ int) error {
	if req.DelayMillis < 0 {
		return fmt.Errorf("delayMillis must not be negative")
	}
	req.Transport = strings.ToLower(strings.TrimSpace(req.Transport))
	if req.Transport == "" {
		req.Transport = "http"
	}
	switch req.Transport {
	case "raw":
		if req.Raw == "" {
			return fmt.Errorf("raw request must set raw")
		}
		if req.Method != "" || req.Path != "" || req.Host != "" || len(req.Headers) > 0 || req.Body != "" || req.Chunked {
			return fmt.Errorf("raw request must not set HTTP request fields")
		}
		return nil
	case "http":
		if req.Raw != "" {
			return fmt.Errorf("http request must not set raw")
		}
	default:
		return fmt.Errorf("unknown transport %q", req.Transport)
	}

	if req.Method == "" {
		return fmt.Errorf("method is required")
	}
	req.Method = strings.ToUpper(req.Method)
	path := req.Path
	if path == "" {
		path = c.Endpoint
	}
	if path == "" {
		return fmt.Errorf("request path or case endpoint is required")
	}
	if !strings.HasPrefix(path, "/") {
		return fmt.Errorf("path %q must start with /", path)
	}
	return nil
}

func (e *Expect) validate() error {
	if e.Status < 100 || e.Status > 599 {
		return fmt.Errorf("invalid status %d", e.Status)
	}
	for name, assertion := range e.Headers {
		if err := validateHeaderAssertion(name, assertion); err != nil {
			return err
		}
	}
	if e.Body != nil {
		return e.Body.validate()
	}
	return nil
}

func validateHeaderAssertion(name string, assertion HeaderAssertion) error {
	if name == "" {
		return fmt.Errorf("header name is empty")
	}
	count := 0
	if assertion.Equals != nil {
		count++
	}
	if assertion.Contains != nil {
		count++
	}
	if assertion.Matches != nil {
		count++
	}
	if assertion.Absent {
		count++
	}
	if count != 1 {
		return fmt.Errorf("header %q must set exactly one assertion", name)
	}
	return nil
}

func (b *BodyAssertion) validate() error {
	count := 0
	if b.Equals != nil {
		count++
	}
	if b.JSON != nil {
		count++
	}
	if b.Matches != nil {
		count++
	}
	if count != 1 {
		return fmt.Errorf("body must set exactly one assertion")
	}
	return nil
}

// AllowsProfile reports whether the case runs under a transport profile. A
// case without an explicit profiles list runs under http only.
func (c *Case) AllowsProfile(profile string) bool {
	if len(c.Profiles) == 0 {
		return profile == "http"
	}
	for _, declared := range c.Profiles {
		if declared == profile {
			return true
		}
	}
	return false
}

// RequiredCapabilities returns the capabilities a case needs to run. A case
// without an explicit requires list requires its group.
func (c *Case) RequiredCapabilities() []string {
	if len(c.Requires) > 0 {
		return c.Requires
	}
	return []string{c.Group}
}

// NegativeGuards returns the root capabilities whose absence this case must
// catch. An exempt case guards nothing. An explicit guard replaces the
// derived set.
func (c *Case) NegativeGuards() []string {
	if c.Negative != nil {
		if c.Negative.Exempt != "" {
			return nil
		}
		if c.Negative.Guard != "" {
			return []string{capabilityRoot(c.Negative.Guard)}
		}
	}
	capabilities := c.RequiredCapabilities()
	guards := make([]string, 0, len(capabilities))
	seen := make(map[string]bool, len(capabilities))
	for _, capability := range capabilities {
		root := capabilityRoot(capability)
		if seen[root] {
			continue
		}
		seen[root] = true
		guards = append(guards, root)
	}
	return guards
}

func capabilityRoot(capability string) string {
	root, _, _ := strings.Cut(capability, ".")
	return root
}

// NegativeExempt reports whether the case declares a negative-control
// exemption.
func (c *Case) NegativeExempt() bool {
	return c.Negative != nil && c.Negative.Exempt != ""
}

// SourcePath returns the case file path recorded while loading the corpus.
func (c *Case) SourcePath() string {
	return c.pathOnDisk
}

// evalPath returns the path for a request, falling back to the case endpoint.
func (c *Case) evalPath(req *Request) string {
	if req.Path != "" {
		return req.Path
	}
	return c.Endpoint
}
