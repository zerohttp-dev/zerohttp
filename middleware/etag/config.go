package etag

import (
	"maps"
	"net/http"
	"slices"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// Algorithm defines the hashing algorithm for ETag generation
type Algorithm string

const (
	// FNV uses FNV-1a 64-bit hash (fast, good for most use cases)
	FNV Algorithm = "fnv"
	// MD5 uses MD5 hash (slower, more collision-resistant)
	MD5 Algorithm = "md5"
)

// Config allows customization of ETag middleware behavior
type Config struct {
	// Algorithm selects the hashing function.
	// Default: FNV
	Algorithm Algorithm

	// Weak determines if ETags should be prefixed with "W/". A HEAD response
	// with no body always uses a weak ETag because its metadata cannot prove
	// byte equality.
	// Use a pointer to distinguish between "not set" and "explicitly set to false".
	// Default: false
	Weak *bool

	// MaxBufferSize is the maximum response body size to buffer for ETag
	// generation. Nil uses the default; an explicit 0 means unlimited; a
	// negative value panics.
	// Use a pointer to distinguish between "not set" and an explicit 0.
	// Default: 1MB
	MaxBufferSize *int64

	// SkipStatusCodes contains status codes that should not have ETags generated.
	// Default: error status codes (4xx, 5xx, redirects)
	SkipStatusCodes map[int]struct{}

	// SkipContentTypes contains content types that should not have ETags generated.
	// Default: [text/event-stream]
	SkipContentTypes map[string]struct{}

	// ExcludedPaths contains paths to skip ETag generation.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where ETag generation is explicitly applied.
	// If set, ETag will only be generated for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, ETag applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string

	// ExcludedFunc is a custom function to determine if ETag generation should be skipped for a request
	ExcludedFunc func(r *http.Request) bool

	// Validator supplies a precomputed validator for the response before the
	// handler runs. It is consulted only for GET and HEAD requests, after the
	// path filters and ExcludedFunc, and only when it returns ok.
	//
	// When ok is true, the middleware sets the ETag to tag, evaluates If-Match
	// and If-None-Match against it, and calls the handler without buffering the
	// response. This lets handlers stream with http.Flusher while still
	// answering conditional requests. A matching If-None-Match is answered with
	// 304 without calling the handler unless If-Match is absent and a valid
	// If-Unmodified-Since must be evaluated first.
	//
	// The value must be a complete entity-tag, including quotes and an optional
	// W/ prefix. Return ok only when the handler deterministically produces the
	// representation the tag identifies; the middleware cannot verify it
	// against the body without buffering. A weak tag never satisfies If-Match,
	// per RFC 9110. If compression may encode the response, return a weak or
	// coding-specific tag: an outer compressor forces a strong tag weak, while
	// compression inside this middleware is not visible here.
	//
	// On this path the validator is authoritative: Weak, Algorithm,
	// SkipStatusCodes, SkipContentTypes, and MaxBufferSize do not apply (except
	// compression-forced weakening), and the handler must not set a different
	// ETag. Range requests are left to the handler.
	//
	// Default: nil (generate the validator from the buffered response body)
	Validator func(r *http.Request) (tag string, ok bool)

	// Vary lists header field names to add to the Vary response header when
	// Validator supplies a tag, including when the middleware answers
	// If-None-Match with 304 without calling the handler. It describes a
	// precomputed validator's response that varies on request headers, such as
	// Accept-Encoding when compression runs outside this middleware.
	//
	// Vary is not applied when Validator is nil or returns ok = false.
	//
	// Default: nil
	Vary []string
}

// DefaultConfig returns the default values for ETag configuration
func DefaultConfig() Config {
	return Config{
		Algorithm:     FNV,
		Weak:          new(false),
		MaxBufferSize: new(int64(1024 * 1024)), // 1MB
		SkipStatusCodes: map[int]struct{}{
			http.StatusNoContent:           {},
			http.StatusPartialContent:      {},
			http.StatusMovedPermanently:    {},
			http.StatusFound:               {},
			http.StatusNotModified:         {},
			http.StatusTemporaryRedirect:   {},
			http.StatusPermanentRedirect:   {},
			http.StatusBadRequest:          {},
			http.StatusUnauthorized:        {},
			http.StatusForbidden:           {},
			http.StatusNotFound:            {},
			http.StatusMethodNotAllowed:    {},
			http.StatusInternalServerError: {},
			http.StatusBadGateway:          {},
			http.StatusServiceUnavailable:  {},
		},
		SkipContentTypes: map[string]struct{}{
			httpx.MIMETextEventStream: {}, // SSE streaming
		},
		ExcludedPaths: []string{},
		IncludedPaths: []string{},
		ExcludedFunc:  nil,
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.Algorithm != "" {
		d.Algorithm = c.Algorithm
	}
	if c.Weak != nil {
		d.Weak = zconfig.ClonePtr(c.Weak)
	}
	if c.MaxBufferSize != nil {
		d.MaxBufferSize = zconfig.ClonePtr(c.MaxBufferSize)
	}
	if c.SkipStatusCodes != nil {
		d.SkipStatusCodes = maps.Clone(c.SkipStatusCodes)
	}
	if c.SkipContentTypes != nil {
		d.SkipContentTypes = maps.Clone(c.SkipContentTypes)
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	if c.ExcludedFunc != nil {
		d.ExcludedFunc = c.ExcludedFunc
	}
	if c.Validator != nil {
		d.Validator = c.Validator
	}
	if c.Vary != nil {
		d.Vary = slices.Clone(c.Vary)
	}
	return d
}
