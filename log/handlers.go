package log

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"

	"go.zerohttp.dev/zerohttp/v2/trace"
)

// TraceContextExtractor extracts a trace context from ctx. It lets callers
// support span context sources that core cannot import, such as OpenTelemetry,
// without adding dependencies to core.
type TraceContextExtractor func(ctx context.Context) (trace.TraceContext, bool)

type traceHandlerConfig struct {
	traceIDKey    string
	spanIDKey     string
	traceFlagsKey string
	sampledOnly   bool
	extractors    []TraceContextExtractor
}

// TraceHandlerOption configures NewTraceHandler.
type TraceHandlerOption func(*traceHandlerConfig)

// WithTraceIDKey sets the attribute key for the trace ID. The default is
// "trace_id". An empty key disables the field.
func WithTraceIDKey(key string) TraceHandlerOption {
	return func(cfg *traceHandlerConfig) {
		cfg.traceIDKey = key
	}
}

// WithSpanIDKey sets the attribute key for the span ID. The default is
// "span_id". An empty key disables the field.
func WithSpanIDKey(key string) TraceHandlerOption {
	return func(cfg *traceHandlerConfig) {
		cfg.spanIDKey = key
	}
}

// WithTraceFlagsKey sets the attribute key for the W3C trace flags, formatted
// as two lowercase hex digits. The default is "" (disabled).
func WithTraceFlagsKey(key string) TraceHandlerOption {
	return func(cfg *traceHandlerConfig) {
		cfg.traceFlagsKey = key
	}
}

// WithSampledOnly injects trace fields only when the trace context is sampled.
func WithSampledOnly() TraceHandlerOption {
	return func(cfg *traceHandlerConfig) {
		cfg.sampledOnly = true
	}
}

// WithTraceContextExtractor adds an extractor checked before the core
// trace.SpanContextFromContext fallback. Extractors run in the order added.
func WithTraceContextExtractor(fn TraceContextExtractor) TraceHandlerOption {
	return func(cfg *traceHandlerConfig) {
		if fn != nil {
			cfg.extractors = append(cfg.extractors, fn)
		}
	}
}

// NewTraceHandler wraps next so records gain trace_id and span_id attributes
// when ctx carries a valid span context. It panics if next is nil.
//
// Extractors configured with WithTraceContextExtractor run in order; the first
// valid result wins. When none returns a valid context,
// trace.SpanContextFromContext(ctx) is used. Records with no valid span context
// pass through unchanged.
//
// Trace attributes are placed in the active slog group, matching slog
// handler semantics. WithAttrs and WithGroup are preserved.
func NewTraceHandler(next slog.Handler, opts ...TraceHandlerOption) slog.Handler {
	if isNilHandler(next) {
		panic("log: NewTraceHandler requires a non-nil handler")
	}
	cfg := traceHandlerConfig{
		traceIDKey: "trace_id",
		spanIDKey:  "span_id",
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	cfg.extractors = append([]TraceContextExtractor(nil), cfg.extractors...)
	return &traceHandler{next: next, cfg: cfg}
}

type traceHandler struct {
	next slog.Handler
	cfg  traceHandlerConfig
}

var _ slog.Handler = (*traceHandler)(nil)

func (h *traceHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *traceHandler) Handle(ctx context.Context, record slog.Record) error {
	tc, ok := lookupTraceContext(ctx, h.cfg)
	if !ok {
		return h.next.Handle(ctx, record)
	}
	attrs := make([]slog.Attr, 0, 3)
	if h.cfg.traceIDKey != "" {
		attrs = append(attrs, slog.String(h.cfg.traceIDKey, tc.TraceID))
	}
	if h.cfg.spanIDKey != "" {
		attrs = append(attrs, slog.String(h.cfg.spanIDKey, tc.SpanID))
	}
	if h.cfg.traceFlagsKey != "" {
		attrs = append(attrs, slog.String(h.cfg.traceFlagsKey, fmt.Sprintf("%02x", tc.Flags)))
	}
	if len(attrs) == 0 {
		return h.next.Handle(ctx, record)
	}
	// Copies of slog.Record share state. Clone before AddAttrs so fanout
	// branches and other handlers cannot observe or trip over shared capacity.
	record = record.Clone()
	record.AddAttrs(attrs...)
	return h.next.Handle(ctx, record)
}

func (h *traceHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &traceHandler{next: h.next.WithAttrs(attrs), cfg: h.cfg}
}

func (h *traceHandler) WithGroup(name string) slog.Handler {
	return &traceHandler{next: h.next.WithGroup(name), cfg: h.cfg}
}

func lookupTraceContext(ctx context.Context, cfg traceHandlerConfig) (trace.TraceContext, bool) {
	for _, extract := range cfg.extractors {
		if tc, ok := extract(ctx); ok && tc.Valid() {
			if cfg.sampledOnly && !tc.Sampled() {
				return trace.TraceContext{}, false
			}
			return tc, true
		}
	}
	tc, ok := trace.SpanContextFromContext(ctx)
	if !ok || !tc.Valid() {
		return trace.TraceContext{}, false
	}
	if cfg.sampledOnly && !tc.Sampled() {
		return trace.TraceContext{}, false
	}
	return tc, true
}

// NewFanoutHandler forwards records to every handler. It panics if no
// handlers are supplied or if any handler is nil.
//
// Enabled reports true when any child is enabled. Handle skips disabled
// children, passes each enabled child its own clone of the record, and joins
// the errors returned by the children. WithAttrs and WithGroup apply to every
// child.
func NewFanoutHandler(handlers ...slog.Handler) slog.Handler {
	if len(handlers) == 0 {
		panic("log: NewFanoutHandler requires at least one handler")
	}
	children := make([]slog.Handler, len(handlers))
	for i, h := range handlers {
		if isNilHandler(h) {
			panic("log: NewFanoutHandler requires non-nil handlers")
		}
		children[i] = h
	}
	return &fanoutHandler{handlers: children}
}

type fanoutHandler struct {
	handlers []slog.Handler
}

var _ slog.Handler = (*fanoutHandler)(nil)

func (h *fanoutHandler) Enabled(ctx context.Context, level slog.Level) bool {
	for _, child := range h.handlers {
		if child.Enabled(ctx, level) {
			return true
		}
	}
	return false
}

func (h *fanoutHandler) Handle(ctx context.Context, record slog.Record) error {
	var errs []error
	for _, child := range h.handlers {
		if !child.Enabled(ctx, record.Level) {
			continue
		}
		if err := child.Handle(ctx, record.Clone()); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (h *fanoutHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	children := make([]slog.Handler, len(h.handlers))
	for i, child := range h.handlers {
		children[i] = child.WithAttrs(attrs)
	}
	return &fanoutHandler{handlers: children}
}

func (h *fanoutHandler) WithGroup(name string) slog.Handler {
	children := make([]slog.Handler, len(h.handlers))
	for i, child := range h.handlers {
		children[i] = child.WithGroup(name)
	}
	return &fanoutHandler{handlers: children}
}

func isNilHandler(h slog.Handler) bool {
	if h == nil {
		return true
	}
	v := reflect.ValueOf(h)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}
