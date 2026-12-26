package log

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/trace"
)

const (
	testTraceID = "0123456789abcdef0123456789abcdef"
	testSpanID  = "0123456789abcdef"
)

func testTraceContext(flags byte) trace.TraceContext {
	return trace.TraceContext{
		TraceID:    testTraceID,
		SpanID:     testSpanID,
		Flags:      flags,
		TraceState: "vendor=value",
	}
}

func traceCtx(flags byte) context.Context {
	return trace.ContextWithSpanContext(context.Background(), testTraceContext(flags))
}

func decodeJSON(t *testing.T, raw string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decode JSON %q: %v", raw, err)
	}
	return out
}

func TestTraceHandlerDefaults(t *testing.T) {
	var buf bytes.Buffer
	h := NewTraceHandler(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	slog.New(h).InfoContext(traceCtx(1), "hello")

	out := decodeJSON(t, buf.String())
	if out["trace_id"] != testTraceID {
		t.Fatalf("trace_id = %v, want %s", out["trace_id"], testTraceID)
	}
	if out["span_id"] != testSpanID {
		t.Fatalf("span_id = %v, want %s", out["span_id"], testSpanID)
	}
	if _, ok := out["flags"]; ok {
		t.Fatalf("unexpected flags field: %v", out)
	}
}

func TestTraceHandlerFlagsAndCustomKeys(t *testing.T) {
	var buf bytes.Buffer
	h := NewTraceHandler(slog.NewJSONHandler(&buf, nil),
		WithTraceIDKey("trace.id"),
		WithSpanIDKey("span.id"),
		WithTraceFlagsKey("trace.flags"),
	)
	slog.New(h).InfoContext(traceCtx(1), "hello")

	out := decodeJSON(t, buf.String())
	if out["trace.id"] != testTraceID || out["span.id"] != testSpanID {
		t.Fatalf("custom keys missing: %v", out)
	}
	if out["trace.flags"] != "01" {
		t.Fatalf("trace.flags = %v, want 01", out["trace.flags"])
	}
}

func TestTraceHandlerDisabledKeys(t *testing.T) {
	var buf bytes.Buffer
	h := NewTraceHandler(slog.NewJSONHandler(&buf, nil),
		WithTraceIDKey(""),
		WithSpanIDKey(""),
	)
	slog.New(h).InfoContext(traceCtx(1), "hello")

	out := decodeJSON(t, buf.String())
	if _, ok := out["trace_id"]; ok {
		t.Fatalf("trace_id should be disabled: %v", out)
	}
	if _, ok := out["span_id"]; ok {
		t.Fatalf("span_id should be disabled: %v", out)
	}
}

func TestTraceHandlerSampledOnly(t *testing.T) {
	var buf bytes.Buffer
	h := NewTraceHandler(slog.NewJSONHandler(&buf, nil), WithSampledOnly())
	slog.New(h).InfoContext(traceCtx(0), "unsampled")
	if strings.Contains(buf.String(), "trace_id") {
		t.Fatalf("unsampled trace should be omitted: %s", buf.String())
	}

	buf.Reset()
	slog.New(h).InfoContext(traceCtx(1), "sampled")
	if !strings.Contains(buf.String(), testTraceID) {
		t.Fatalf("sampled trace missing: %s", buf.String())
	}
}

func TestTraceHandlerExtractorOrderAndFallback(t *testing.T) {
	var buf bytes.Buffer
	first := testTraceContext(1)
	first.TraceID = "11111111111111111111111111111111"
	first.SpanID = "1111111111111111"
	second := testTraceContext(1)
	second.TraceID = "22222222222222222222222222222222"
	second.SpanID = "2222222222222222"
	invalidCalls := 0

	h := NewTraceHandler(slog.NewJSONHandler(&buf, nil),
		WithTraceContextExtractor(func(context.Context) (trace.TraceContext, bool) {
			invalidCalls++
			return trace.TraceContext{}, false
		}),
		WithTraceContextExtractor(func(context.Context) (trace.TraceContext, bool) {
			return first, true
		}),
		WithTraceContextExtractor(func(context.Context) (trace.TraceContext, bool) {
			return second, true
		}),
	)
	slog.New(h).InfoContext(context.Background(), "msg")
	if invalidCalls != 1 {
		t.Fatalf("invalid extractor calls = %d, want 1", invalidCalls)
	}
	out := decodeJSON(t, buf.String())
	if out["trace_id"] != first.TraceID || out["span_id"] != first.SpanID {
		t.Fatalf("expected first valid extractor, got %v", out)
	}

	buf.Reset()
	ctx := trace.ContextWithSpanContext(context.Background(), testTraceContext(1))
	h2 := NewTraceHandler(slog.NewJSONHandler(&buf, nil),
		WithTraceContextExtractor(func(context.Context) (trace.TraceContext, bool) {
			return trace.TraceContext{TraceID: "bad"}, false
		}),
	)
	slog.New(h2).InfoContext(ctx, "msg")
	out = decodeJSON(t, buf.String())
	if out["trace_id"] != testTraceID {
		t.Fatalf("expected core fallback, got %v", out)
	}
}

func TestTraceHandlerNoDedupe(t *testing.T) {
	var buf bytes.Buffer
	h := NewTraceHandler(slog.NewJSONHandler(&buf, nil))
	slog.New(h).With("trace_id", "existing").InfoContext(traceCtx(1), "msg")
	if got := strings.Count(buf.String(), `"trace_id"`); got != 2 {
		t.Fatalf("trace_id count = %d, want 2 (no dedupe): %s", got, buf.String())
	}
}

func TestTraceHandlerGroupsAndAttrs(t *testing.T) {
	var buf bytes.Buffer
	h := NewTraceHandler(slog.NewJSONHandler(&buf, nil))
	logger := slog.New(h).With("service", "api").WithGroup("req").With("route", "/x")
	logger.InfoContext(traceCtx(1), "msg", "n", 1)

	out := decodeJSON(t, buf.String())
	req, ok := out["req"].(map[string]any)
	if !ok {
		t.Fatalf("missing req group: %v", out)
	}
	if req["trace_id"] != testTraceID {
		t.Fatalf("trace_id not in group: %v", req)
	}
	if req["route"] != "/x" || req["n"] != float64(1) {
		t.Fatalf("group attrs = %v", req)
	}
	if out["service"] != "api" {
		t.Fatalf("top-level attr = %v", out)
	}
}

func TestTraceHandlerManyAttrs(t *testing.T) {
	var buf bytes.Buffer
	h := NewTraceHandler(slog.NewJSONHandler(&buf, nil))
	logger := slog.New(h)
	attrs := make([]any, 0, 12)
	for i := range 6 {
		attrs = append(attrs, fmt.Sprintf("k%d", i), i)
	}
	logger.InfoContext(traceCtx(1), "msg", attrs...)

	out := decodeJSON(t, buf.String())
	if out["trace_id"] != testTraceID {
		t.Fatalf("trace_id missing: %v", out)
	}
	for i := range 6 {
		if out[fmt.Sprintf("k%d", i)] != float64(i) {
			t.Fatalf("attr k%d = %v, want %d", i, out[fmt.Sprintf("k%d", i)], i)
		}
	}
}

func TestTraceHandlerNilPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	NewTraceHandler(nil)
}

func TestTraceHandlerTypedNilPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	var h *slog.JSONHandler
	NewTraceHandler(h)
}

type mutatingHandler struct {
	seen     *int
	returned int
	err      error
	enabled  bool
}

func (h *mutatingHandler) Enabled(context.Context, slog.Level) bool { return h.enabled }

func (h *mutatingHandler) Handle(_ context.Context, record slog.Record) error {
	*h.seen = record.NumAttrs()
	record.AddAttrs(slog.String("mutated", "yes"))
	if h.returned != 0 {
		*h.seen = h.returned
	}
	return h.err
}

func (h *mutatingHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *mutatingHandler) WithGroup(string) slog.Handler      { return h }

func TestFanoutHandlerClonePerChild(t *testing.T) {
	firstSeen, secondSeen := 0, 0
	errOne := errors.New("first failed")
	errTwo := errors.New("second failed")
	h := NewFanoutHandler(
		&mutatingHandler{seen: &firstSeen, err: errOne, enabled: true},
		&mutatingHandler{seen: &secondSeen, err: errTwo, enabled: true},
	)
	slog.New(h).Info("msg", "a", 1, "b", 2)
	if firstSeen != 2 || secondSeen != 2 {
		t.Fatalf("seen attrs = %d, %d; want 2, 2", firstSeen, secondSeen)
	}

	err := h.Handle(context.Background(), slog.NewRecord(time.Time{}, slog.LevelInfo, "msg", 0))
	if !errors.Is(err, errOne) || !errors.Is(err, errTwo) {
		t.Fatalf("joined error = %v", err)
	}
}

func TestFanoutHandlerEnabledAndSkip(t *testing.T) {
	seen := 0
	disabled := &mutatingHandler{seen: &seen, enabled: false}
	enabled := &mutatingHandler{seen: &seen, enabled: true}
	h := NewFanoutHandler(disabled, enabled)
	if !h.Enabled(context.Background(), slog.LevelInfo) {
		t.Fatal("Enabled should be true when any child is enabled")
	}

	allDisabled := NewFanoutHandler(disabled)
	if allDisabled.Enabled(context.Background(), slog.LevelInfo) {
		t.Fatal("Enabled should be false when all children are disabled")
	}
	if err := allDisabled.Handle(context.Background(), slog.NewRecord(time.Time{}, slog.LevelInfo, "msg", 0)); err != nil {
		t.Fatalf("Handle error = %v", err)
	}
	if seen != 0 {
		t.Fatalf("disabled child handled record")
	}
}

func TestFanoutHandlerNilPanics(t *testing.T) {
	for name, fn := range map[string]func(){
		"empty": func() { NewFanoutHandler() },
		"nil":   func() { NewFanoutHandler(nil) },
		"typed": func() { var h *slog.JSONHandler; NewFanoutHandler(nil, h) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("expected panic")
				}
			}()
			fn()
		})
	}
}

func TestFanoutHandlerWithAttrsAndGroup(t *testing.T) {
	var one, two bytes.Buffer
	h := NewFanoutHandler(
		slog.NewJSONHandler(&one, nil),
		slog.NewJSONHandler(&two, nil),
	)
	slog.New(h).WithGroup("g").With("x", 1).Info("msg")
	for _, raw := range []string{one.String(), two.String()} {
		out := decodeJSON(t, raw)
		g := out["g"].(map[string]any)
		if g["x"] != float64(1) {
			t.Fatalf("group attr missing in %v", out)
		}
	}
}

type valueHandler struct{}

func (valueHandler) Enabled(context.Context, slog.Level) bool  { return true }
func (valueHandler) Handle(context.Context, slog.Record) error { return nil }
func (valueHandler) WithAttrs([]slog.Attr) slog.Handler        { return valueHandler{} }
func (valueHandler) WithGroup(string) slog.Handler             { return valueHandler{} }

func TestTraceHandlerExtractorNilAndUnsampled(t *testing.T) {
	var buf bytes.Buffer
	h := NewTraceHandler(slog.NewJSONHandler(&buf, nil),
		WithTraceContextExtractor(nil),
	)
	slog.New(h).InfoContext(traceCtx(1), "nil extractor")
	if out := decodeJSON(t, buf.String()); out["trace_id"] != testTraceID {
		t.Fatalf("nil extractor should fall through to core: %v", out)
	}

	buf.Reset()
	h = NewTraceHandler(slog.NewJSONHandler(&buf, nil),
		WithSampledOnly(),
		WithTraceContextExtractor(func(context.Context) (trace.TraceContext, bool) {
			return testTraceContext(0), true
		}),
	)
	slog.New(h).InfoContext(context.Background(), "unsampled extractor")
	if strings.Contains(buf.String(), "trace_id") {
		t.Fatalf("unsampled extractor trace should be omitted: %s", buf.String())
	}
}

func TestTraceHandlerNoTraceContext(t *testing.T) {
	var buf bytes.Buffer
	h := NewTraceHandler(slog.NewJSONHandler(&buf, nil))
	slog.New(h).InfoContext(context.Background(), "no trace")
	if strings.Contains(buf.String(), "trace_id") {
		t.Fatalf("unexpected trace_id without trace context: %s", buf.String())
	}
}

func TestFanoutValueHandlerAccepted(t *testing.T) {
	if isNilHandler(valueHandler{}) {
		t.Fatal("value handler must not be treated as nil")
	}
	h := NewFanoutHandler(valueHandler{})
	if err := h.Handle(context.Background(), slog.Record{Time: time.Now(), Message: "msg"}); err != nil {
		t.Fatalf("Handle: %v", err)
	}
}
