package tracer

import (
	"io"
	"net/http"
	"net/url"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/trace"
)

// New creates a tracer middleware with the provided configuration that traces HTTP requests
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("tracer.New", cfg); ok {
		c = user.WithDefaults()
	}

	tracer := c.TracerField
	if tracer == nil {
		tracer = trace.NewNoopTracer()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "tracer")

	wrapper := c.Wrap()
	trustIncoming := zconfig.OrDefault(c.TrustIncomingTraceContext, true)
	trustForwarded := zconfig.OrDefault(c.TrustForwardedProto, false)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			// Let the router report the pattern ServeMux matched so the span
			// can be renamed after routing. Reuse an existing state so nested
			// middleware such as metrics shares the same update.
			patternState, ctx, added := mwutil.RoutePatternStateFor(r.Context())
			if added {
				r = r.WithContext(ctx)
			}
			ctx = r.Context()

			spanName := wrapper.GetSpanName(r)

			tc, hasTraceContext := trace.Extract(r.Header)
			hasTraceContext = hasTraceContext && trustIncoming
			if hasTraceContext {
				ctx = trace.ContextWithTraceContext(ctx, tc)
			}

			ctx, span := tracer.Start(ctx, spanName,
				trace.WithAttributes(
					trace.String("http.method", r.Method),
					trace.String("http.target", traceTarget(r)),
					trace.String("http.scheme", scheme(r, trustForwarded)),
					trace.String("http.host", r.Host),
				),
			)
			defer span.End()

			if provider, ok := span.(trace.SpanContextProvider); ok {
				if sc := provider.SpanContext(); sc.Valid() {
					ctx = trace.ContextWithSpanContext(ctx, sc)
				}
			}

			if hasTraceContext {
				// Keep the trace context available even if the tracer replaced
				// the context it was given.
				if _, ok := trace.TraceContextFromContext(ctx); !ok {
					ctx = trace.ContextWithTraceContext(ctx, tc)
				}
				span.SetAttributes(
					trace.String("trace.id", tc.TraceID),
					trace.String("span.parent_id", tc.SpanID),
					trace.Bool("trace.sampled", tc.Sampled()),
				)
			}

			if r.ContentLength > 0 {
				span.SetAttributes(trace.Int64("http.request_content_length", r.ContentLength))
			}

			rw := rwutil.NewResponseWriter(w)
			wrapped := &tracingResponseWriter{
				ResponseWriter: rw,
				span:           span,
			}

			next.ServeHTTP(wrapped, r.WithContext(ctx))

			// A handler that returns without writing is still a 200 response.
			if !wrapped.HeaderWritten() {
				span.SetAttributes(trace.Int("http.status_code", http.StatusOK))
			}

			if c.SpanNameFormatter == nil {
				// Prefer the pattern reported by the router. For middleware
				// installed around the router, r.Pattern is set on an inner
				// request copy and reported through patternState; for
				// middleware installed on a route, it is already set on r.
				pattern := requestPattern(r)
				if matched := patternState.Pattern(); matched != "" {
					pattern = stripMethodPrefix(matched, r.Method)
				}
				name := r.Method + " unmatched"
				if pattern != "" {
					name = r.Method + " " + pattern
				}
				if namer, ok := span.(interface{ SetName(string) }); ok {
					namer.SetName(name)
				}
			}

			if wrapped.StatusCode() >= 500 {
				span.SetStatus(trace.CodeError, http.StatusText(wrapped.StatusCode()))
			} else {
				span.SetStatus(trace.CodeOk, "")
			}
		})
	}
}

type tracingResponseWriter struct {
	*rwutil.ResponseWriter
	span trace.Span
}

func (w *tracingResponseWriter) WriteHeader(code int) {
	if rwutil.IsInformational(code) {
		// Informational responses do not commit the final status.
		w.ResponseWriter.WriteHeader(code)
		return
	}
	w.ResponseWriter.WriteHeader(code)
	w.span.SetAttributes(trace.Int("http.status_code", code))
}

func (w *tracingResponseWriter) Write(p []byte) (int, error) {
	// Write commits an implicit 200 when the handler did not call WriteHeader.
	if !w.HeaderWritten() {
		w.span.SetAttributes(trace.Int("http.status_code", http.StatusOK))
	}
	// Relaying through io.Writer makes the pass-through explicit and avoids
	// false-positive XSS reports from taint analysis.
	return io.Writer(w.ResponseWriter).Write(p)
}

// scheme returns the request scheme. A forwarded protocol header is honored
// only when trustForwarded is set, because any client can send it. The first
// comma-separated value is used and only "http" or "https" is accepted.
func scheme(r *http.Request, trustForwarded bool) string {
	if r.TLS != nil {
		return "https"
	}
	if trustForwarded {
		if proto, _, _ := strings.Cut(r.Header.Get(httpx.HeaderXForwardedProto), ","); proto != "" {
			proto = strings.ToLower(strings.TrimSpace(proto))
			if proto == "http" || proto == "https" {
				return proto
			}
		}
	}
	return "http"
}

// signatureQueryParameters are query parameter names that carry signed URL or
// HMAC credentials. Their values must never reach a trace.
var signatureQueryParameters = map[string]struct{}{
	"api_key":              {},
	"apikey":               {},
	"token":                {},
	"access_token":         {},
	"id_token":             {},
	"refresh_token":        {},
	"client_secret":        {},
	"sig":                  {},
	"signature":            {},
	"x-amz-credential":     {},
	"x-amz-security-token": {},
	"x-amz-signature":      {},
	"x-hmac-credential":    {},
	"x-hmac-signature":     {},
}

// traceTarget returns the request target for the http.target attribute with
// credential-carrying query parameter values redacted. A malformed query is
// reduced to the path so a partially parsed signature cannot leak. Requests
// without sensitive parameters keep their original request URI.
func traceTarget(r *http.Request) string {
	if r.URL.RawQuery == "" {
		return r.URL.RequestURI()
	}

	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return r.URL.EscapedPath()
	}

	redacted := false
	for name, values := range query {
		if _, ok := signatureQueryParameters[strings.ToLower(name)]; !ok {
			continue
		}
		for i := range values {
			values[i] = "REDACTED"
		}
		redacted = true
	}
	if !redacted {
		return r.URL.RequestURI()
	}
	return r.URL.EscapedPath() + "?" + query.Encode()
}
