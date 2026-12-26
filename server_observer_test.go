package zerohttp

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/middleware/tracer"
	"go.zerohttp.dev/zerohttp/v2/trace"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

type testObserver struct {
	mu  sync.Mutex
	n   int
	ctx context.Context
}

func (o *testObserver) ObserveRequest(ctx context.Context, _ metrics.RequestObservation) {
	o.mu.Lock()
	o.n++
	o.ctx = ctx
	o.mu.Unlock()
}

func TestCreateMetricsRegistryObserverOnly(t *testing.T) {
	enabled := true
	obs := &testObserver{}
	if reg := createMetricsRegistry(Config{Metrics: metrics.Config{Enabled: &enabled, Observer: obs}}); reg != nil {
		t.Fatalf("observer-only registry = %v, want nil", reg)
	}
	if reg := createMetricsRegistry(Config{Metrics: metrics.Config{Enabled: &enabled, Observer: obs, Registry: metrics.NewRegistry()}}); reg == nil {
		t.Fatal("explicit registry should be returned alongside observer")
	}
	if reg := createMetricsRegistry(Config{Metrics: metrics.Config{Enabled: &enabled}}); reg == nil {
		t.Fatal("default registry should be created when observer is nil")
	}

	var typedNil *testObserver
	if reg := createMetricsRegistry(Config{Metrics: metrics.Config{Enabled: &enabled, Observer: typedNil}}); reg == nil {
		t.Fatal("typed-nil observer should be treated as nil and create default registry")
	}

	disabled := false
	if reg := createMetricsRegistry(Config{Metrics: metrics.Config{Enabled: &disabled, Observer: obs}}); reg != nil {
		t.Fatalf("disabled observer registry = %v, want nil", reg)
	}
}

func TestServerObserverMiddlewareActive(t *testing.T) {
	enabled := true
	obs := &testObserver{}
	app := New(Config{
		Metrics: metrics.Config{Enabled: &enabled, Observer: obs, ServerAddr: new("")},
	})
	app.GET("/ping", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/ping").Build())
	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d", w.Code)
	}
	obs.mu.Lock()
	defer obs.mu.Unlock()
	if obs.n != 1 {
		t.Fatalf("observations = %d, want 1", obs.n)
	}
}

func TestServerObserverTypedNilStartsDefaultRegistry(t *testing.T) {
	var nilObs *testObserver
	app := New(Config{Metrics: metrics.Config{
		Enabled:    new(true),
		Observer:   nilObs,
		ServerAddr: new(""),
	}})
	app.Metrics().Counter("typed_nil_observer_total").Inc()
	rec := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/metrics").Build())
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "typed_nil_observer_total") {
		t.Fatalf("/metrics status=%d body=%s", rec.Code, rec.Body.String())
	}
}

type providerSpan struct {
	trace.Span
	tc trace.TraceContext
}

func (s providerSpan) SpanContext() trace.TraceContext { return s.tc }

type providerTracer struct {
	tc trace.TraceContext
}

func (t providerTracer) Start(ctx context.Context, name string, opts ...trace.SpanOption) (context.Context, trace.Span) {
	_, noopSpan := trace.NewNoopTracer().Start(ctx, name, opts...)
	s := providerSpan{tc: t.tc, Span: noopSpan}
	return trace.ContextWithSpan(ctx, s), s
}

func TestServerTracerOuterOfMetricsObserver(t *testing.T) {
	tc := trace.TraceContext{
		TraceID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		SpanID:  "bbbbbbbbbbbbbbbb",
		Flags:   1,
	}
	enabled := true
	obs := &testObserver{}
	app := New(Config{
		Tracer:  tracer.Config{TracerField: providerTracer{tc: tc}},
		Metrics: metrics.Config{Enabled: &enabled, Observer: obs, ServerAddr: new("")},
	})
	app.GET("/x", http.HandlerFunc(okHandler))
	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/x").Build())
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	obs.mu.Lock()
	ctx := obs.ctx
	obs.mu.Unlock()
	got, ok := trace.SpanContextFromContext(ctx)
	if !ok || got != tc {
		t.Fatalf("observer context span = %+v, %v; want %+v", got, ok, tc)
	}
}

type renameSpan struct {
	trace.Span
	tracer *renameTracer
	name   string
	status trace.Code
}

func (s *renameSpan) SetName(name string) { s.name = name }
func (s *renameSpan) SetStatus(code trace.Code, _ string) {
	s.status = code
}

type renameTracer struct {
	mu    sync.Mutex
	spans []*renameSpan
}

func (t *renameTracer) Start(ctx context.Context, name string, opts ...trace.SpanOption) (context.Context, trace.Span) {
	_, sp := trace.NewNoopTracer().Start(ctx, name, opts...)
	s := &renameSpan{Span: sp, tracer: t, name: name}
	t.mu.Lock()
	t.spans = append(t.spans, s)
	t.mu.Unlock()
	return trace.ContextWithSpan(ctx, s), s
}

func (t *renameTracer) names() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]string, len(t.spans))
	for i, s := range t.spans {
		out[i] = s.name
	}
	return out
}

func TestTracerAndMetricsSpanNames(t *testing.T) {
	tr := &renameTracer{}
	app := New(Config{
		Tracer: tracer.Config{TracerField: tr},
		Metrics: metrics.Config{
			Enabled:    new(true),
			ServerAddr: new(""),
		},
	})
	ok := HandlerFunc(func(w http.ResponseWriter, _ *http.Request) error {
		w.WriteHeader(http.StatusOK)
		return nil
	})
	app.GET("/api/users", ok)
	app.GET("/users/{id}", ok)

	do := func(method, path string) {
		_ = zhtest.Serve(app, zhtest.NewRequest(method, path).Build())
	}
	do(http.MethodGet, "/api/users")
	do(http.MethodGet, "/users/42")
	do(http.MethodHead, "/api/users")
	do(http.MethodOptions, "/api/users")
	do(http.MethodPut, "/users/42")
	do(http.MethodPut, "/api/users")
	do(http.MethodGet, "/missing")

	got := tr.names()
	want := []string{
		"GET /api/users",
		"GET /users/{id}",
		"HEAD /api/users",
		"OPTIONS /api/users",
		"PUT /users/{id}",
		"PUT /api/users",
		"GET unmatched",
	}
	if len(got) != len(want) {
		t.Fatalf("span names = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("span[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}
