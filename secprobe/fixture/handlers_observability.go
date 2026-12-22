package fixture

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.zerohttp.dev/zerohttp/v2/middleware/servertiming"
	"go.zerohttp.dev/zerohttp/v2/trace"
)

// breakerKey scopes circuits per case through an explicit request header, so
// cases stay order-independent without a resettable circuit store.
func breakerKey(r *http.Request) string {
	key := r.Header.Get("X-Circuit-Key")
	if key == "" {
		return r.URL.Path
	}
	return r.URL.Path + "|" + key
}

func (s *State) circuitFail(w http.ResponseWriter, _ *http.Request) {
	s.writeJSON(w, http.StatusInternalServerError, map[string]any{
		"status": http.StatusInternalServerError,
		"detail": "origin failure",
	})
}

// circuitToggle lets a single route produce client errors, server errors, or
// successes so circuit state transitions can be exercised without restarts.
func (s *State) circuitToggle(w http.ResponseWriter, r *http.Request) {
	switch r.Header.Get("X-Origin") {
	case "fail":
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{
			"status": http.StatusInternalServerError,
			"detail": "origin failure",
		})
	case "client":
		s.writeJSON(w, http.StatusBadRequest, map[string]any{
			"status": http.StatusBadRequest,
			"detail": "bad request",
		})
	default:
		s.ok(w, r)
	}
}

func (s *State) serverTimingEcho(w http.ResponseWriter, r *http.Request) {
	servertiming.Add(r.Context(), servertiming.Metric{
		Name:        "db",
		Duration:    12 * time.Millisecond,
		Description: "database",
	})
	servertiming.Add(r.Context(), servertiming.Metric{
		Name:     "render",
		Duration: 3500 * time.Microsecond,
	})
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *State) serverTimingInvalidName(w http.ResponseWriter, r *http.Request) {
	servertiming.Add(r.Context(), servertiming.Metric{
		Name:     "bad name!",
		Duration: time.Millisecond,
	})
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *State) serverTimingEscaped(w http.ResponseWriter, r *http.Request) {
	servertiming.Add(r.Context(), servertiming.Metric{
		Name:        "desc",
		Duration:    5 * time.Millisecond,
		Description: `say "hi" \ now`,
	})
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *State) requestLoggerEcho(w http.ResponseWriter, r *http.Request) {
	_, _ = io.ReadAll(r.Body)
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *State) requestLoggerFail(w http.ResponseWriter, _ *http.Request) {
	s.writeJSON(w, http.StatusInternalServerError, map[string]any{
		"status": http.StatusInternalServerError,
		"detail": "origin failure",
	})
}

// requestLoggerSecretResponse writes a response body with a sensitive field so
// cases can assert that response body logging masks it.
func (s *State) requestLoggerSecretResponse(w http.ResponseWriter, _ *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"password": "hunter2",
		"note":     "ok",
	})
}

func (s *State) requestLoggerLast(w http.ResponseWriter, _ *http.Request) {
	level, fields, _, found := s.logSink.snapshot()
	s.writeJSON(w, http.StatusOK, map[string]any{
		"found":  found,
		"level":  level,
		"fields": fields,
	})
}

// requestLoggerText exposes the captured record as a text handler would render
// it, so cases can assert that control characters are escaped.
func (s *State) requestLoggerText(w http.ResponseWriter, _ *http.Request) {
	_, _, text, _ := s.logSink.snapshot()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, text)
}

// traceLast exposes the most recent recorded span. It waits briefly for the
// span to end, because the middleware ends the span after writing the
// response, and the client can observe the response first.
func (s *State) traceLast(w http.ResponseWriter, _ *http.Request) {
	span, found := s.traceSink.wait(2 * time.Second)
	if !found {
		s.writeJSON(w, http.StatusOK, map[string]any{"found": false})
		return
	}
	snapshot := span.snapshot()
	snapshot["found"] = true
	s.writeJSON(w, http.StatusOK, snapshot)
}

// recordingSpan captures span state for the fixture introspection route.
type recordingSpan struct {
	mu            sync.Mutex
	name          string
	attributes    map[string]any
	status        trace.Code
	statusDesc    string
	ended         bool
	incoming      bool
	incomingTrace string
}

func (s *recordingSpan) End() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ended = true
}

func (s *recordingSpan) SetStatus(code trace.Code, description string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = code
	s.statusDesc = description
}

func (s *recordingSpan) SetAttributes(attrs ...trace.Attribute) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, attr := range attrs {
		s.attributes[attr.Key] = attr.Value
	}
}

func (s *recordingSpan) RecordError(err error, opts ...trace.ErrorOption) {
	attrs := trace.AttributesFromErrorOptions(opts...)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.attributes["error.message"] = err.Error()
	}
	for _, attr := range attrs {
		s.attributes["error."+attr.Key] = attr.Value
	}
}

// SetName is optional for trace.Span and is used by the tracer middleware to
// rename a span once the route pattern is known.
func (s *recordingSpan) SetName(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.name = name
}

func (s *recordingSpan) snapshot() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	attrs := make(map[string]any, len(s.attributes))
	maps.Copy(attrs, s.attributes)
	return map[string]any{
		"name":               s.name,
		"attributes":         attrs,
		"status":             int(s.status),
		"status_description": s.statusDesc,
		"ended":              s.ended,
		"incoming":           s.incoming,
		"incoming_trace_id":  s.incomingTrace,
	}
}

func (s *recordingSpan) isEnded() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ended
}

// traceSink keeps spans created by the recording tracer in request order.
type traceSink struct {
	mu    sync.Mutex
	spans []*recordingSpan
}

func (s *traceSink) add(span *recordingSpan) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.spans = append(s.spans, span)
}

// wait returns the newest span, waiting for it to end when one exists. When no
// span has been recorded it returns immediately, so an excluded route does not
// delay the introspection response.
func (s *traceSink) wait(timeout time.Duration) (*recordingSpan, bool) {
	deadline := time.Now().Add(timeout)
	for {
		s.mu.Lock()
		n := len(s.spans)
		var span *recordingSpan
		if n > 0 {
			span = s.spans[n-1]
		}
		s.mu.Unlock()
		if span == nil {
			return nil, false
		}
		if span.isEnded() || !time.Now().Before(deadline) {
			return span, true
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func (s *traceSink) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.spans = nil
}

// recordingTracer records spans in-process instead of exporting them.
type recordingTracer struct {
	sink *traceSink
}

func (t *recordingTracer) Start(ctx context.Context, name string, opts ...trace.SpanOption) (context.Context, trace.Span) {
	span := &recordingSpan{
		name:       name,
		attributes: make(map[string]any),
	}
	for _, attr := range trace.AttributesFromSpanOptions(opts...) {
		span.attributes[attr.Key] = attr.Value
	}
	if tc, ok := trace.TraceContextFromContext(ctx); ok {
		span.incoming = true
		span.incomingTrace = tc.TraceID
	}
	t.sink.add(span)
	return trace.ContextWithSpan(ctx, span), span
}

// requestLogSink captures request logger records so cases can assert what was
// logged without reading process output.
type requestLogSink struct {
	mu     sync.Mutex
	level  string
	fields map[string]any
	text   string
	found  bool
}

func (s *requestLogSink) store(level string, fields map[string]any, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.level = level
	s.fields = fields
	s.text = text
	s.found = true
}

func (s *requestLogSink) snapshot() (string, map[string]any, string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fields := make(map[string]any, len(s.fields))
	maps.Copy(fields, s.fields)
	return s.level, fields, s.text, s.found
}

func (s *requestLogSink) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.level = ""
	s.fields = nil
	s.text = ""
	s.found = false
}

type requestLogHandler struct {
	sink *requestLogSink
}

func (h *requestLogHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *requestLogHandler) Handle(ctx context.Context, record slog.Record) error {
	if record.Message != "Request completed" {
		return nil
	}
	fields := make(map[string]any, record.NumAttrs())
	record.Attrs(func(attr slog.Attr) bool {
		fields[attr.Key] = attr.Value.Any()
		return true
	})

	var text bytes.Buffer
	textHandler := slog.NewTextHandler(&text, &slog.HandlerOptions{
		ReplaceAttr: func(groups []string, attr slog.Attr) slog.Attr {
			if len(groups) == 0 && attr.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return attr
		},
	})
	if err := textHandler.Handle(ctx, record); err != nil {
		return err
	}
	h.sink.store(record.Level.String(), fields, strings.TrimSuffix(text.String(), "\n"))
	return nil
}

func (h *requestLogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }

func (h *requestLogHandler) WithGroup(string) slog.Handler { return h }
