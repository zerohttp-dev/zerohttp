package metrics

import (
	"context"
	"net/http"
	"reflect"
)

// ContextCounter is an optional interface implemented by Counter handles that
// can record with a context, for example to attach OpenTelemetry exemplars.
type ContextCounter interface {
	Counter
	IncContext(ctx context.Context)
	AddContext(ctx context.Context, val float64)
}

// ContextGauge is an optional interface implemented by Gauge handles that can
// record with a context.
type ContextGauge interface {
	Gauge
	IncContext(ctx context.Context)
	DecContext(ctx context.Context)
	SetContext(ctx context.Context, val float64)
	AddContext(ctx context.Context, val float64)
	SubContext(ctx context.Context, val float64)
}

// ContextHistogram is an optional interface implemented by Histogram handles
// that can record with a context.
type ContextHistogram interface {
	Histogram
	ObserveContext(ctx context.Context, val float64)
}

// ContextGatherer is an optional interface implemented by registries that need
// a context for collection or can report collection errors.
type ContextGatherer interface {
	GatherContext(ctx context.Context) ([]MetricFamily, error)
}

// RegistryMiddleware returns middleware that stores reg in each request
// context so handlers and middleware can retrieve it with GetRegistry. A nil
// registry returns a pass-through middleware.
func RegistryMiddleware(reg Registry) func(http.Handler) http.Handler {
	if isNilInterface(reg) {
		return func(next http.Handler) http.Handler { return next }
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(WithRegistry(r.Context(), reg)))
		})
	}
}

func normalizeContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// CounterInc increments c, using the context-aware method when available.
func CounterInc(ctx context.Context, c Counter) {
	if c == nil {
		return
	}
	if cc, ok := c.(ContextCounter); ok {
		cc.IncContext(normalizeContext(ctx))
		return
	}
	c.Inc()
}

// CounterAdd adds val to c, using the context-aware method when available.
func CounterAdd(ctx context.Context, c Counter, val float64) {
	if c == nil {
		return
	}
	if cc, ok := c.(ContextCounter); ok {
		cc.AddContext(normalizeContext(ctx), val)
		return
	}
	c.Add(val)
}

// GaugeInc increments g, using the context-aware method when available.
func GaugeInc(ctx context.Context, g Gauge) {
	if g == nil {
		return
	}
	if cg, ok := g.(ContextGauge); ok {
		cg.IncContext(normalizeContext(ctx))
		return
	}
	g.Inc()
}

// GaugeDec decrements g, using the context-aware method when available.
func GaugeDec(ctx context.Context, g Gauge) {
	if g == nil {
		return
	}
	if cg, ok := g.(ContextGauge); ok {
		cg.DecContext(normalizeContext(ctx))
		return
	}
	g.Dec()
}

// GaugeSet sets g to val, using the context-aware method when available.
func GaugeSet(ctx context.Context, g Gauge, val float64) {
	if g == nil {
		return
	}
	if cg, ok := g.(ContextGauge); ok {
		cg.SetContext(normalizeContext(ctx), val)
		return
	}
	g.Set(val)
}

// GaugeAdd adds val to g, using the context-aware method when available.
func GaugeAdd(ctx context.Context, g Gauge, val float64) {
	if g == nil {
		return
	}
	if cg, ok := g.(ContextGauge); ok {
		cg.AddContext(normalizeContext(ctx), val)
		return
	}
	g.Add(val)
}

// GaugeSub subtracts val from g, using the context-aware method when available.
func GaugeSub(ctx context.Context, g Gauge, val float64) {
	if g == nil {
		return
	}
	if cg, ok := g.(ContextGauge); ok {
		cg.SubContext(normalizeContext(ctx), val)
		return
	}
	g.Sub(val)
}

// HistogramObserve records val in h, using the context-aware method when
// available.
func HistogramObserve(ctx context.Context, h Histogram, val float64) {
	if h == nil {
		return
	}
	if ch, ok := h.(ContextHistogram); ok {
		ch.ObserveContext(normalizeContext(ctx), val)
		return
	}
	h.Observe(val)
}

// BindContext returns a view of reg whose handles record with ctx.
//
// A nil ctx is treated as context.Background(). A nil reg returns the no-op
// registry. Handles that implement the Context* interfaces use them; others
// fall back to their plain methods. Bound handles preserve the context through
// WithLabelValues. Binding an already bound registry rebinds to ctx. If the
// underlying registry implements ContextGatherer, the bound registry forwards
// it.
func BindContext(ctx context.Context, reg Registry) Registry {
	ctx = normalizeContext(ctx)
	if isNilInterface(reg) {
		return nopRegistry{}
	}
	if bound, ok := reg.(*boundRegistry); ok {
		reg = bound.reg
	}
	return &boundRegistry{ctx: ctx, reg: reg}
}

func isNilInterface(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return rv.IsNil()
	default:
		return false
	}
}

type boundRegistry struct {
	ctx context.Context
	reg Registry
}

var (
	_ Registry        = (*boundRegistry)(nil)
	_ ContextGatherer = (*boundRegistry)(nil)
)

func (b *boundRegistry) Counter(name string, labels ...string) Counter {
	return bindCounter(b.ctx, b.reg.Counter(name, labels...))
}

func (b *boundRegistry) Gauge(name string, labels ...string) Gauge {
	return bindGauge(b.ctx, b.reg.Gauge(name, labels...))
}

func (b *boundRegistry) Histogram(name string, buckets []float64, labels ...string) Histogram {
	return bindHistogram(b.ctx, b.reg.Histogram(name, buckets, labels...))
}

func (b *boundRegistry) RegisterCounter(name, help string, labels ...string) (Counter, error) {
	c, err := b.reg.RegisterCounter(name, help, labels...)
	return bindCounter(b.ctx, c), err
}

func (b *boundRegistry) RegisterGauge(name, help string, labels ...string) (Gauge, error) {
	g, err := b.reg.RegisterGauge(name, help, labels...)
	return bindGauge(b.ctx, g), err
}

func (b *boundRegistry) RegisterHistogram(name, help string, buckets []float64, labels ...string) (Histogram, error) {
	h, err := b.reg.RegisterHistogram(name, help, buckets, labels...)
	return bindHistogram(b.ctx, h), err
}

func (b *boundRegistry) RegisterCollector(collector Collector) {
	b.reg.RegisterCollector(collector)
}

func (b *boundRegistry) UnregisterCollector(collector Collector) {
	b.reg.UnregisterCollector(collector)
}

func (b *boundRegistry) Gather() []MetricFamily {
	return b.reg.Gather()
}

func (b *boundRegistry) GatherContext(ctx context.Context) ([]MetricFamily, error) {
	if gatherer, ok := b.reg.(ContextGatherer); ok {
		return gatherer.GatherContext(ctx)
	}
	return b.reg.Gather(), nil
}

func bindCounter(ctx context.Context, c Counter) Counter {
	if c == nil {
		return nil
	}
	return &boundCounter{ctx: ctx, counter: c}
}

func bindGauge(ctx context.Context, g Gauge) Gauge {
	if g == nil {
		return nil
	}
	return &boundGauge{ctx: ctx, gauge: g}
}

func bindHistogram(ctx context.Context, h Histogram) Histogram {
	if h == nil {
		return nil
	}
	return &boundHistogram{ctx: ctx, histogram: h}
}

type boundCounter struct {
	ctx     context.Context
	counter Counter
}

var _ ContextCounter = (*boundCounter)(nil)

func (c *boundCounter) Inc() {
	CounterInc(c.ctx, c.counter)
}

func (c *boundCounter) Add(val float64) {
	CounterAdd(c.ctx, c.counter, val)
}

func (c *boundCounter) WithLabelValues(values ...string) Counter {
	return &boundCounter{ctx: c.ctx, counter: c.counter.WithLabelValues(values...)}
}

func (c *boundCounter) IncContext(ctx context.Context) {
	CounterInc(ctx, c.counter)
}

func (c *boundCounter) AddContext(ctx context.Context, val float64) {
	CounterAdd(ctx, c.counter, val)
}

type boundGauge struct {
	ctx   context.Context
	gauge Gauge
}

var _ ContextGauge = (*boundGauge)(nil)

func (g *boundGauge) Inc() {
	GaugeInc(g.ctx, g.gauge)
}

func (g *boundGauge) Dec() {
	GaugeDec(g.ctx, g.gauge)
}

func (g *boundGauge) Set(val float64) {
	GaugeSet(g.ctx, g.gauge, val)
}

func (g *boundGauge) Add(val float64) {
	GaugeAdd(g.ctx, g.gauge, val)
}

func (g *boundGauge) Sub(val float64) {
	GaugeSub(g.ctx, g.gauge, val)
}

func (g *boundGauge) WithLabelValues(values ...string) Gauge {
	return &boundGauge{ctx: g.ctx, gauge: g.gauge.WithLabelValues(values...)}
}

func (g *boundGauge) IncContext(ctx context.Context) {
	GaugeInc(ctx, g.gauge)
}

func (g *boundGauge) DecContext(ctx context.Context) {
	GaugeDec(ctx, g.gauge)
}

func (g *boundGauge) SetContext(ctx context.Context, val float64) {
	GaugeSet(ctx, g.gauge, val)
}

func (g *boundGauge) AddContext(ctx context.Context, val float64) {
	GaugeAdd(ctx, g.gauge, val)
}

func (g *boundGauge) SubContext(ctx context.Context, val float64) {
	GaugeSub(ctx, g.gauge, val)
}

type boundHistogram struct {
	ctx       context.Context
	histogram Histogram
}

var _ ContextHistogram = (*boundHistogram)(nil)

func (h *boundHistogram) Observe(val float64) {
	HistogramObserve(h.ctx, h.histogram, val)
}

func (h *boundHistogram) WithLabelValues(values ...string) Histogram {
	return &boundHistogram{ctx: h.ctx, histogram: h.histogram.WithLabelValues(values...)}
}

func (h *boundHistogram) ObserveContext(ctx context.Context, val float64) {
	HistogramObserve(ctx, h.histogram, val)
}
