// Package metricstest provides a context-recording metrics registry for tests.
package metricstest

import (
	"context"
	"slices"
	"sync"

	"go.zerohttp.dev/zerohttp/v2/metrics"
)

// Recorder collects the contexts passed to context-aware metric methods.
type Recorder struct {
	mu       sync.Mutex
	contexts []context.Context
	values   []float64
}

func (r *Recorder) record(ctx context.Context, val float64) {
	r.mu.Lock()
	r.contexts = append(r.contexts, ctx)
	r.values = append(r.values, val)
	r.mu.Unlock()
}

// Contexts returns a copy of the recorded contexts.
func (r *Recorder) Contexts() []context.Context {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.contexts)
}

// Registry is a metrics.Registry whose handles record the context passed to
// their context-aware methods.
type Registry struct {
	Counters   Recorder
	Gauges     Recorder
	Histograms Recorder
}

// NewRegistry returns a new Registry.
func NewRegistry() *Registry { return &Registry{} }

func (r *Registry) Counter(string, ...string) metrics.Counter {
	return &counter{r: &r.Counters}
}

func (r *Registry) Gauge(string, ...string) metrics.Gauge {
	return &gauge{r: &r.Gauges}
}

func (r *Registry) Histogram(string, []float64, ...string) metrics.Histogram {
	return &histogram{r: &r.Histograms}
}

func (r *Registry) RegisterCounter(string, string, ...string) (metrics.Counter, error) {
	return &counter{r: &r.Counters}, nil
}

func (r *Registry) RegisterGauge(string, string, ...string) (metrics.Gauge, error) {
	return &gauge{r: &r.Gauges}, nil
}

func (r *Registry) RegisterHistogram(string, string, []float64, ...string) (metrics.Histogram, error) {
	return &histogram{r: &r.Histograms}, nil
}
func (r *Registry) RegisterCollector(metrics.Collector)   {}
func (r *Registry) UnregisterCollector(metrics.Collector) {}
func (r *Registry) Gather() []metrics.MetricFamily        { return nil }

type counter struct{ r *Recorder }

func (c *counter) Inc()                                      { c.r.record(context.Background(), 1) }
func (c *counter) Add(v float64)                             { c.r.record(context.Background(), v) }
func (c *counter) WithLabelValues(...string) metrics.Counter { return c }
func (c *counter) IncContext(ctx context.Context)            { c.r.record(ctx, 1) }
func (c *counter) AddContext(ctx context.Context, v float64) { c.r.record(ctx, v) }

type gauge struct{ r *Recorder }

func (g *gauge) Inc()                                      { g.r.record(context.Background(), 1) }
func (g *gauge) Dec()                                      { g.r.record(context.Background(), -1) }
func (g *gauge) Set(v float64)                             { g.r.record(context.Background(), v) }
func (g *gauge) Add(v float64)                             { g.r.record(context.Background(), v) }
func (g *gauge) Sub(v float64)                             { g.r.record(context.Background(), -v) }
func (g *gauge) WithLabelValues(...string) metrics.Gauge   { return g }
func (g *gauge) IncContext(ctx context.Context)            { g.r.record(ctx, 1) }
func (g *gauge) DecContext(ctx context.Context)            { g.r.record(ctx, -1) }
func (g *gauge) SetContext(ctx context.Context, v float64) { g.r.record(ctx, v) }
func (g *gauge) AddContext(ctx context.Context, v float64) { g.r.record(ctx, v) }
func (g *gauge) SubContext(ctx context.Context, v float64) { g.r.record(ctx, -v) }

type histogram struct{ r *Recorder }

func (h *histogram) Observe(v float64)                             { h.r.record(context.Background(), v) }
func (h *histogram) WithLabelValues(...string) metrics.Histogram   { return h }
func (h *histogram) ObserveContext(ctx context.Context, v float64) { h.r.record(ctx, v) }
