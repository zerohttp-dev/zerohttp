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
// The middleware buffers GET and HEAD responses and generates an ETag from the
// bytes that will be sent. If-None-Match uses the weak comparison required for
// cache validation and produces 304 Not Modified when it matches. If-Match uses
// the strong comparison required by RFC 9110: a weak validator never satisfies
// it, and a mismatch produces 412 Precondition Failed.
//
// Unsafe methods such as PUT, PATCH, and DELETE are not buffered. The
// middleware cannot know the current representation's validator before the
// handler runs, so a conditional write must be enforced by the handler before
// it mutates state.
//
// # Precomputed validators
//
// A streamed response cannot receive a body-derived ETag because the headers
// are sent before the complete representation is known. Config.Validator
// supplies a validator that is known before the handler runs. When it returns
// ok, the middleware sets the ETag, evaluates If-Match and If-None-Match, and
// calls the handler without buffering, so the handler may stream with
// http.Flusher. A matching If-None-Match is answered with 304 Not Modified
// without calling the handler. Return a validator only when the handler
// deterministically produces the representation it describes.
//
//	// Hash each static page once at startup.
//	homeETag, err := etag.WeakETag(func(w io.Writer) error {
//	    return homePage.Render(context.Background(), w)
//	})
//	if err != nil {
//	    log.Fatal(err)
//	}
//
//	app.Use(etag.New(etag.Config{
//	    Validator: etag.ByPath(map[string]string{"/": homeETag}),
//	    Vary:      []string{httpx.HeaderAcceptEncoding},
//	}))
//
// WeakTag formats a validator known out of band, such as a build version. Set
// Vary for request headers that select the representation, so that a 304
// carries the same Vary as the 200 it replaces.
//
// # Ranges
//
// GET and HEAD responses with a Range header are served as 206 Partial Content
// when the buffered representation is available and If-Range allows it. If-Range
// accepts a strong entity tag or a date that is equal to or later than the
// response's Last-Modified header. A weak tag, a stale date, or a missing
// Last-Modified header falls back to the full 200 response. Unsatisfiable ranges
// produce 416 Range Not Satisfiable with a Content-Range header. Multiple ranges
// are not supported and fall back to the full representation.
//
// # Streaming and HEAD
//
// A Flush commits the response without an ETag because the complete
// representation is no longer available; hashing only the flushed prefix would
// produce a validator for the wrong bytes. A precomputed validator from
// Config.Validator is unaffected by flushes because it is set before the
// handler runs. A HEAD response whose handler writes
// the GET body receives the same content ETag as GET. A HEAD handler that writes
// no body receives a weak ETag derived from the response metadata; write the
// same body as GET when an exact validator is required.
//
// # Middleware order
//
// Place this middleware before compression (etag outer) so the ETag covers the
// bytes actually sent after content encoding. When compression is outside, the
// ETag describes the uncompressed representation while the response is
// compressed.
package etag
