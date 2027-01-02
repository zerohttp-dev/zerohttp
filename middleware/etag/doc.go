// Package etag provides ETag generation and validation middleware.
//
// ETags enable HTTP conditional requests, allowing clients to cache
// responses and avoid re-downloading unchanged content.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/etag"
//
//	// Use defaults (FNV-based ETags)
//	app.Use(etag.New())
//
//	// Custom configuration
//	app.Use(etag.New(etag.Config{
//	    Weak: new(true), // Use weak ETags (prefixed with W/)
//	}))
//
// # Conditional requests
//
// GET and HEAD responses are buffered and receive an ETag from the sent bytes.
// If-None-Match uses weak comparison and returns 304; If-Match uses strong
// comparison and returns 412 on mismatch. For successful 2xx responses with
// Last-Modified, If-Modified-Since and If-Unmodified-Since follow RFC 9110
// precedence. Entity-tag conditions take precedence; malformed or repeated
// date headers are ignored. Error and redirect responses are not rewritten.
//
// Unsafe methods are not buffered. Handlers enforce conditional writes before
// mutating state.
//
// # Precomputed validators
//
// Config.Validator supplies a validator known before the handler runs. When it
// returns ok, the middleware sets ETag, evaluates If-Match and If-None-Match,
// and streams without buffering. A matching If-None-Match returns 304 before
// the handler unless no If-Match is present and a valid If-Unmodified-Since
// must be evaluated first; then the handler or ServeContent evaluates date
// precedence. Early 304 responses omit handler-generated headers, so set
// Config.Vary for selecting headers such as Accept-Encoding. Non-static
// handlers own date conditionals. If compression may encode the response,
// return a weak or coding-specific tag: an outer compressor weakens a strong
// tag, but compression inside this middleware is not visible here.
//
//	app.Use(etag.New(etag.Config{
//	    Validator: etag.ByPath(map[string]string{"/": homeETag}),
//	    Vary:      []string{httpx.HeaderAcceptEncoding},
//	}))
//
// # Ranges
//
// GET and HEAD with Range are served as 206 when the buffered body is
// available and If-Range permits it. If-Range accepts a strong ETag or a date
// no earlier than Last-Modified; weak tags, stale dates, and missing
// Last-Modified fall back to 200. Unsatisfiable ranges return 416 with
// Content-Range; multiple ranges fall back to 200. Encoded bodies are never
// sliced. Compression skips Range requests, even if a handler returns 200.
//
// # Streaming and HEAD
//
// Flush commits without an ETag. A HEAD handler that writes the GET body gets
// the GET ETag; one that writes no body gets a weak metadata ETag. Static HEAD
// shares the identity file ETag, or the weak coding-specific ETag when encoded.
//
// # Middleware order
//
// Place ETag before compression so encoded responses get coding-specific weak
// validators. With compression outside, identity and encoded responses share
// one weak file ETag, strong tags are forced weak, and Range stays strong.
//
// # Static files
//
// Static handlers set Content-Type and Cache-Control before conditionals and
// stream using file metadata. With ETag before compression:
//
//   - Identity GET, identity HEAD, and Range share the file ETag (weak when
//     Weak is enabled).
//   - Encoded GET and HEAD share a distinct weak ETag derived from the file ETag
//     and content coding.
//
// With compression outside, identity and encoded responses share one weak file
// ETag and Range stays strong. Compression-only static responses use weak
// non-range validators. Cache middleware preserves the static validator across
// hits, including coding-specific validators.
//
// Static serving falls back to the file ETag and ServeContent validation for
// empty files, files over MaxBufferSize, skipped content type or 200 status,
// and no-store responses. Non-range fallback under compression uses weak
// validators, coding-derived for encoded requests. Range requests use
// ServeContent and stay uncompressed.
//
// Precomputed validators are not overwritten. ServeContent handles ranges and
// date precedence, and early precomputed 304s omit static headers unless
// Config.Vary is set. Without this middleware, static files keep standalone
// file ETags and ServeContent conditionals.
package etag
