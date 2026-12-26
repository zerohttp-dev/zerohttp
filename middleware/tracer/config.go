package tracer

import (
	"net/http"
	"slices"
	"strings"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/trace"
)

// Config holds configuration for the tracing middleware.
type Config struct {
	// TracerField is the tracer implementation. When nil, a no-op tracer is
	// used.
	TracerField trace.Tracer

	// ExcludedPaths is a list of paths that should not be traced.
	// Requests to these paths will not create spans.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where tracing is explicitly applied.
	// If set, tracing will only occur for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, tracing applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string

	// SpanNameFormatter is a custom function to generate span names.
	// If nil, the middleware starts with "{method} {route pattern}" when
	// RoutePattern or the matched request pattern is available, and with only
	// the method otherwise. After routing it renames the span to
	// "{method} {route pattern}" (or "{method} unmatched") when the tracer
	// supports renaming.
	// Default: nil
	SpanNameFormatter func(r *http.Request) string

	// RoutePattern resolves the registered route pattern for a request, for
	// example "/users/{id}". The server sets it automatically for the built-in
	// tracer so the default span name does not use the raw, attacker-controlled
	// path. It is ignored when SpanNameFormatter is set.
	// Default: nil
	RoutePattern func(r *http.Request) (string, bool)

	// TrustIncomingTraceContext accepts a valid W3C traceparent header as the
	// parent trace context. Disable it when clients can reach the server
	// directly and should not control trace sampling.
	// Default: true
	TrustIncomingTraceContext *bool

	// TrustForwardedProto trusts X-Forwarded-Proto when setting the
	// http.scheme attribute. Enable it only when a trusted proxy sets the
	// header.
	// Default: false
	TrustForwardedProto *bool
}

// DefaultConfig returns the default values for Config.
func DefaultConfig() Config {
	return Config{
		ExcludedPaths:             []string{},
		IncludedPaths:             []string{},
		SpanNameFormatter:         nil,
		TrustIncomingTraceContext: new(true),
		TrustForwardedProto:       new(false),
	}
}

// WithDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) WithDefaults() Config {
	d := DefaultConfig()
	if c.TracerField != nil {
		d.TracerField = c.TracerField
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	if c.SpanNameFormatter != nil {
		d.SpanNameFormatter = c.SpanNameFormatter
	}
	if c.RoutePattern != nil {
		d.RoutePattern = c.RoutePattern
	}
	if c.TrustIncomingTraceContext != nil {
		d.TrustIncomingTraceContext = zconfig.ClonePtr(c.TrustIncomingTraceContext)
	}
	if c.TrustForwardedProto != nil {
		d.TrustForwardedProto = zconfig.ClonePtr(c.TrustForwardedProto)
	}
	return d
}

// DefaultSpanNameFormatter returns the default span name for a request.
// Format: "{method} {route pattern}" when the router has already matched the
// request (for example, when the middleware is applied to a route). When no
// pattern is available yet, only the method is used: the raw path is
// attacker-controlled and would create unbounded span-name cardinality for
// tracers that cannot rename spans. The middleware renames the span from the
// matched route pattern after routing when the tracer supports renaming.
func DefaultSpanNameFormatter(r *http.Request) string {
	if pattern := requestPattern(r); pattern != "" {
		return r.Method + " " + pattern
	}
	return r.Method
}

// requestPattern returns the route pattern carried by the request with the
// method prefix removed. ServeMux stores the matched pattern with its method
// (for example "GET /users/{id}"), so naming a span with it directly would
// duplicate the method.
func requestPattern(r *http.Request) string {
	return stripMethodPrefix(r.Pattern, r.Method)
}

// stripMethodPrefix removes a leading method from a ServeMux pattern. The
// pattern reported by the router may carry a different method than the request:
// implicit HEAD and generated OPTIONS/405 responses resolve to the registered
// route's method (for example "GET /users/{id}"). Matching on the request
// method would leave that prefix in the span name.
func stripMethodPrefix(pattern, method string) string {
	if pattern == "" {
		return ""
	}
	if prefix, rest, ok := strings.Cut(pattern, " "); ok {
		if strings.EqualFold(prefix, method) || isMethodToken(prefix) {
			return strings.TrimSpace(rest)
		}
	}
	return pattern
}

// isMethodToken reports whether s is a valid HTTP method token as accepted
// by net/http (RFC 9110 token characters).
func isMethodToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isHTTPTokenChar(s[i]) {
			return false
		}
	}
	return true
}

func isHTTPTokenChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	switch c {
	case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
		return true
	default:
		return false
	}
}

// ConfigWrapper wraps Config to provide helper methods.
type ConfigWrapper struct {
	Config Config
}

// Wrap creates a new ConfigWrapper.
func (c Config) Wrap() *ConfigWrapper {
	return &ConfigWrapper{Config: c}
}

// GetSpanName returns the span name for a request.
func (w *ConfigWrapper) GetSpanName(r *http.Request) string {
	if w.Config.SpanNameFormatter != nil {
		return w.Config.SpanNameFormatter(r)
	}
	if w.Config.RoutePattern != nil {
		if pattern, ok := w.Config.RoutePattern(r); ok && pattern != "" {
			return r.Method + " " + pattern
		}
	}
	return DefaultSpanNameFormatter(r)
}
