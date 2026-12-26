package zerohttp

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	zlog "go.zerohttp.dev/zerohttp/v2/log"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/middleware/tracer"
	"go.zerohttp.dev/zerohttp/v2/trace"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

type typedNilRegistry struct{}

func (*typedNilRegistry) Counter(string, ...string) metrics.Counter { panic("typed-nil registry used") }

func (*typedNilRegistry) Gauge(string, ...string) metrics.Gauge { panic("typed-nil registry used") }

func (*typedNilRegistry) Histogram(string, []float64, ...string) metrics.Histogram {
	panic("typed-nil registry used")
}

func (*typedNilRegistry) RegisterCounter(string, string, ...string) (metrics.Counter, error) {
	panic("typed-nil registry used")
}

func (*typedNilRegistry) RegisterGauge(string, string, ...string) (metrics.Gauge, error) {
	panic("typed-nil registry used")
}

func (*typedNilRegistry) RegisterHistogram(string, string, []float64, ...string) (metrics.Histogram, error) {
	panic("typed-nil registry used")
}
func (*typedNilRegistry) RegisterCollector(metrics.Collector)   { panic("typed-nil registry used") }
func (*typedNilRegistry) UnregisterCollector(metrics.Collector) { panic("typed-nil registry used") }
func (*typedNilRegistry) Gather() []metrics.MetricFamily        { panic("typed-nil registry used") }

func TestServerTypedNilRegistryTreatedAsUnset(t *testing.T) {
	var typedNil *typedNilRegistry
	app := New(Config{Metrics: metrics.Config{
		Enabled:    new(true),
		Registry:   typedNil,
		ServerAddr: new(""),
	}})
	app.Metrics().Counter("custom_total").Inc()
	rec := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/metrics").Build())
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "custom_total") {
		t.Fatalf("/metrics status=%d body=%s", rec.Code, rec.Body.String())
	}

	obs := &testObserver{}
	observerApp := New(Config{Metrics: metrics.Config{
		Enabled:    new(true),
		Registry:   typedNil,
		Observer:   obs,
		ServerAddr: new(""),
	}})
	observerApp.GET("/metrics", http.HandlerFunc(okHandler))
	rec = zhtest.Serve(observerApp, zhtest.NewRequest(http.MethodGet, "/metrics").Build())
	if rec.Code != http.StatusOK {
		t.Fatalf("/metrics status = %d, want user route", rec.Code)
	}
	obs.mu.Lock()
	defer obs.mu.Unlock()
	if obs.n != 1 {
		t.Fatalf("observations = %d, want 1", obs.n)
	}
}

func TestServerObserverOnlyUserMetricsRouteObserved(t *testing.T) {
	obs := &testObserver{}
	app := New(Config{Metrics: metrics.Config{
		Enabled:    new(true),
		Observer:   obs,
		ServerAddr: new(""),
	}})
	app.GET("/metrics", http.HandlerFunc(okHandler))
	rec := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/metrics").Build())
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	obs.mu.Lock()
	defer obs.mu.Unlock()
	if obs.n != 1 {
		t.Fatalf("observations = %d, want user-owned /metrics observed", obs.n)
	}
}

func TestServerMetricsEnabledCombinations(t *testing.T) {
	disabled := false
	enabled := true
	cases := []struct {
		name    string
		enabled *bool
		wantObs int
	}{
		{name: "unset stays disabled", enabled: nil, wantObs: 0},
		{name: "explicit false disables", enabled: &disabled, wantObs: 0},
		{name: "true enables", enabled: &enabled, wantObs: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			obs := &testObserver{}
			app := New(Config{Metrics: metrics.Config{
				Enabled:    tc.enabled,
				Observer:   obs,
				ServerAddr: new(""),
			}})
			app.GET("/ping", http.HandlerFunc(okHandler))
			_ = zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/ping").Build())
			obs.mu.Lock()
			got := obs.n
			obs.mu.Unlock()
			if got != tc.wantObs {
				t.Fatalf("observations = %d, want %d", got, tc.wantObs)
			}
		})
	}
}

func TestServerLogsIncludeTraceFields(t *testing.T) {
	tc := trace.TraceContext{
		TraceID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		SpanID:  "bbbbbbbbbbbbbbbb",
		Flags:   1,
	}
	var buf bytes.Buffer
	logger := slog.New(zlog.NewTraceHandler(slog.NewJSONHandler(&buf, nil)))
	app := New(Config{
		Logger: logger,
		Tracer: tracer.Config{TracerField: providerTracer{tc: tc}},
	})
	app.GET("/trace-log", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		zlog.FromContext(r.Context()).InfoContext(r.Context(), "handler log")
		return Render.JSON(w, http.StatusOK, M{"ok": true})
	}))
	rec := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/trace-log").Build())
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	found := map[string]bool{}
	for line := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("decode log %q: %v", line, err)
		}
		msg, _ := entry["msg"].(string)
		if msg != "handler log" && msg != "Request completed" {
			continue
		}
		found[msg] = true
		if entry["trace_id"] != tc.TraceID || entry["span_id"] != tc.SpanID {
			t.Fatalf("%s trace fields = %v", msg, entry)
		}
	}
	if !found["handler log"] || !found["Request completed"] {
		t.Fatalf("logs missing: found=%v output=%s", found, buf.String())
	}
}

func TestServerObserverOnlyMetricsReturnsNoopRegistry(t *testing.T) {
	obs := &testObserver{}
	app := New(Config{Metrics: metrics.Config{
		Enabled:  new(true),
		Observer: obs,
	}})
	// SafeRegistry-backed access must not panic or expose a live registry.
	app.Metrics().Counter("example_total").Inc()
	app.Metrics().Gauge("example_gauge").Set(1)
	app.Metrics().Histogram("example_seconds", []float64{1}).Observe(0.5)
}

func requestMetricLabels(families []metrics.MetricFamily) map[string]bool {
	labels := make(map[string]bool)
	for _, f := range families {
		if f.Name != metrics.HTTPRequestsTotalName {
			continue
		}
		for _, m := range f.Metrics {
			labels[m.Labels["method"]+" "+m.Labels["status"]+" "+m.Labels["path"]] = true
		}
	}
	return labels
}

func TestRoutePatternLabelMatrix(t *testing.T) {
	app := New(Config{
		Tracer: tracer.Config{TracerField: &spanRecordingTracer{}},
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

	requests := [][2]string{
		{http.MethodGet, "/api/users"},
		{http.MethodGet, "/users/42"},
		{http.MethodHead, "/api/users"},
		{http.MethodOptions, "/api/users"},
		{http.MethodPut, "/users/42"},
		{http.MethodPut, "/api/users"},
		{http.MethodGet, "/missing"},
	}
	for _, req := range requests {
		_ = zhtest.Serve(app, zhtest.NewRequest(req[0], req[1]).Build())
	}

	got := requestMetricLabels(app.Metrics().Gather())
	want := []string{
		"GET 200 /api/users",
		"GET 200 /users/{id}",
		"HEAD 200 /api/users",
		"OPTIONS 204 /api/users",
		"PUT 405 /users/{id}",
		"PUT 405 /api/users",
		"GET 404 unmatched",
	}
	if len(got) != len(want) {
		t.Fatalf("metrics label matrix = %v, want %v", got, want)
	}
	for _, key := range want {
		if !got[key] {
			t.Errorf("metric labels missing %q; got %v", key, got)
		}
	}
}

func TestObserverOnlyMetricsRouteWithRegistryPresent(t *testing.T) {
	obs := &testObserver{}
	app := New(Config{
		Tracer: tracer.Config{TracerField: &spanRecordingTracer{}},
		Metrics: metrics.Config{
			Enabled:    new(true),
			Registry:   metrics.NewRegistry(),
			Observer:   obs,
			ServerAddr: new(""),
		},
	})
	app.GET("/api/users", http.HandlerFunc(okHandler))
	_ = zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/users").Build())
	_ = zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/metrics").Build())
	obs.mu.Lock()
	defer obs.mu.Unlock()
	if obs.n != 1 {
		t.Fatalf("observations = %d, want only /api/users (metrics endpoint excluded)", obs.n)
	}
}
