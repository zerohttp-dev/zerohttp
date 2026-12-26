package recover

import (
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/log"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestid"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// New creates a recover middleware with the provided configuration that recovers from panics,
// logs the panic (and a backtrace), and returns HTTP 500 if possible.
// It prints a request ID if one is provided. The logger comes from the
// request context ([log.FromContext]) and defaults to [slog.Default].
//
// Note: Handler errors are handled directly by the router without panic.
// This middleware only catches actual panics from unexpected errors or explicit panic() calls.
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("recover.New", cfg); ok {
		c = user.WithDefaults()
	}

	if c.StackSize < 0 {
		panic("recover: StackSize must not be negative")
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// rwutil.ResponseWriter tracks final headers, body writes, flushes,
			// and hijacks, which determines whether a panic can still be
			// reported or the connection must be aborted.
			rw := rwutil.NewResponseWriter(w)

			defer func() {
				if rvr := recover(); rvr != nil {
					if rvr == http.ErrAbortHandler { //nolint:errorlint // panic sentinel, not a wrapped error
						panic(rvr)
					}

					if state := mwutil.PanicStateFromContext(r.Context()); state != nil {
						state.Set(rvr)
					}

					metrics.CounterInc(r.Context(), metrics.SafeRegistry(metrics.GetRegistry(r.Context())).Counter("recover_panics_total"))

					// Real panic - log as error with stack trace. The requestid
					// middleware's context value is authoritative; the header is
					// the fallback when that middleware is not installed.
					reqID := redactRequestID(requestid.Get(r.Context()))
					if reqID == "" {
						reqID = redactRequestID(r.Header.Get(c.RequestIDHeader))
					}
					if reqID == "" {
						reqID = fmt.Sprintf("recover-%d", time.Now().UnixNano())
					}

					attrs := []any{
						"panic", rvr,
						"request_id", reqID,
					}

					if zconfig.OrDefault(c.EnableStackTrace, true) {
						stack := make([]byte, c.StackSize)
						length := runtime.Stack(stack, false)
						attrs = append(attrs, "stack", string(stack[:length]))
					}

					log.FromContext(r.Context()).ErrorContext(r.Context(), "Recovered from panic", attrs...)

					// Once the handler has committed the response, the
					// headers, a flush, or a hijack have already reached the
					// client. Returning normally would let a truncated body
					// look complete, so abort the connection instead. net/http
					// recognizes ErrAbortHandler and closes the connection
					// without logging a second panic.
					if rw.Committed() {
						panic(http.ErrAbortHandler)
					}

					// Nothing has been sent yet, including for protocol upgrade
					// requests, so the panic can be reported as a normal 500.
					// A 500 is not cacheable by default, unlike the empty 200 an
					// upgrade request would otherwise leave behind.
					clearFramingHeaders(rw.Header())
					detail := problem.NewDetail(http.StatusInternalServerError, "Internal server error")
					_ = detail.RenderAuto(rw, r)
				}
			}()
			next.ServeHTTP(rw, r)
		})
	}
}

// clearFramingHeaders removes headers that describe the body the handler was
// going to write so the replacement error response is framed by the server.
func clearFramingHeaders(h http.Header) {
	h.Del(httpx.HeaderContentLength)
	h.Del(httpx.HeaderTransferEncoding)
	h.Del(httpx.HeaderTrailer)
}

const maxRequestIDLength = 128

// redactRequestID removes control characters and caps the length of a
// client-supplied request ID before it is written to a log. Request IDs are
// correlation identifiers, not credentials, but they must not be able to
// inject log content.
func redactRequestID(value string) string {
	var b strings.Builder
	b.Grow(min(len(value), maxRequestIDLength))
	for _, r := range value {
		if b.Len() >= maxRequestIDLength {
			break
		}
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
