package metrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

type ctxKey string

type captureCounter struct {
	mu      sync.Mutex
	incs    int
	adds    []float64
	ctxs    []context.Context
	labels  []string
	plainOp bool
}

func (c *captureCounter) Inc() {
	c.mu.Lock()
	c.plainOp = true
	c.mu.Unlock()
}

func (c *captureCounter) Add(float64) {
	c.mu.Lock()
	c.plainOp = true
	c.mu.Unlock()
}

func (c *captureCounter) WithLabelValues(values ...string) Counter {
	c.mu.Lock()
	c.labels = append([]string(nil), values...)
	c.mu.Unlock()
	return c
}

func (c *captureCounter) IncContext(ctx context.Context) {
	c.mu.Lock()
	c.incs++
	c.ctxs = append(c.ctxs, ctx)
	c.mu.Unlock()
}

func (c *captureCounter) AddContext(ctx context.Context, val float64) {
	c.mu.Lock()
	c.adds = append(c.adds, val)
	c.ctxs = append(c.ctxs, ctx)
	c.mu.Unlock()
}

type captureGauge struct {
	mu     sync.Mutex
	ctxs   []context.Context
	values []float64
	ops    []string
	plain  bool
}

func (g *captureGauge) Inc()                            { g.plain = true }
func (g *captureGauge) Dec()                            { g.plain = true }
func (g *captureGauge) Set(float64)                     { g.plain = true }
func (g *captureGauge) Add(float64)                     { g.plain = true }
func (g *captureGauge) Sub(float64)                     { g.plain = true }
func (g *captureGauge) WithLabelValues(...string) Gauge { return g }
func (g *captureGauge) record(ctx context.Context, op string, val float64) {
	g.mu.Lock()
	g.ctxs = append(g.ctxs, ctx)
	g.ops = append(g.ops, op)
	g.values = append(g.values, val)
	g.mu.Unlock()
}
func (g *captureGauge) IncContext(ctx context.Context)              { g.record(ctx, "inc", 0) }
func (g *captureGauge) DecContext(ctx context.Context)              { g.record(ctx, "dec", 0) }
func (g *captureGauge) SetContext(ctx context.Context, val float64) { g.record(ctx, "set", val) }
func (g *captureGauge) AddContext(ctx context.Context, val float64) { g.record(ctx, "add", val) }
func (g *captureGauge) SubContext(ctx context.Context, val float64) { g.record(ctx, "sub", val) }

type captureHistogram struct {
	mu     sync.Mutex
	ctxs   []context.Context
	values []float64
	plain  bool
}

func (h *captureHistogram) Observe(float64)                     { h.plain = true }
func (h *captureHistogram) WithLabelValues(...string) Histogram { return h }
func (h *captureHistogram) ObserveContext(ctx context.Context, val float64) {
	h.mu.Lock()
	h.ctxs = append(h.ctxs, ctx)
	h.values = append(h.values, val)
	h.mu.Unlock()
}

type plainCounter struct{ incs, adds int }

func (p *plainCounter) Inc()                              { p.incs++ }
func (p *plainCounter) Add(v float64)                     { p.adds++ }
func (p *plainCounter) WithLabelValues(...string) Counter { return p }

type plainGauge struct{ ops int }

func (p *plainGauge) Inc()                            { p.ops++ }
func (p *plainGauge) Dec()                            { p.ops++ }
func (p *plainGauge) Set(float64)                     { p.ops++ }
func (p *plainGauge) Add(float64)                     { p.ops++ }
func (p *plainGauge) Sub(float64)                     { p.ops++ }
func (p *plainGauge) WithLabelValues(...string) Gauge { return p }

type plainHistogram struct{ obs int }

func (p *plainHistogram) Observe(float64)                     { p.obs++ }
func (p *plainHistogram) WithLabelValues(...string) Histogram { return p }

func TestContextHelpersPreferContextMethods(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxKey("k"), "v")
	c := &captureCounter{}
	CounterInc(ctx, c)
	CounterAdd(ctx, c, 2.5)
	if c.plainOp || c.incs != 1 || len(c.adds) != 1 || c.adds[0] != 2.5 {
		t.Fatalf("counter calls = %+v", c)
	}
	for _, got := range c.ctxs {
		if got.Value(ctxKey("k")) != "v" {
			t.Fatal("counter context not propagated")
		}
	}

	g := &captureGauge{}
	GaugeInc(ctx, g)
	GaugeDec(ctx, g)
	GaugeSet(ctx, g, 3)
	GaugeAdd(ctx, g, 4)
	GaugeSub(ctx, g, 1)
	if g.plain || len(g.ops) != 5 || g.ops[0] != "inc" || g.ops[1] != "dec" || g.ops[2] != "set" || g.ops[3] != "add" || g.ops[4] != "sub" {
		t.Fatalf("gauge calls = %+v", g)
	}
	for _, got := range g.ctxs {
		if got.Value(ctxKey("k")) != "v" {
			t.Fatal("gauge context not propagated")
		}
	}

	h := &captureHistogram{}
	HistogramObserve(ctx, h, 1.5)
	if h.plain || len(h.values) != 1 || h.values[0] != 1.5 || h.ctxs[0].Value(ctxKey("k")) != "v" {
		t.Fatalf("histogram calls = %+v", h)
	}
}

func TestContextHelpersFallbackAndNil(t *testing.T) {
	c := &plainCounter{}
	CounterInc(context.Background(), c)
	CounterAdd(context.Background(), c, 3)
	if c.incs != 1 || c.adds != 1 {
		t.Fatalf("plain counter = %+v", c)
	}
	var nilCounter Counter
	CounterInc(context.Background(), nilCounter)
	CounterAdd(context.Background(), nilCounter, 1)

	g := &plainGauge{}
	var nilCtx context.Context
	GaugeInc(nilCtx, g) // plain path ignores nil ctx
	GaugeDec(nilCtx, g)
	GaugeSet(nilCtx, g, 1)
	GaugeAdd(nilCtx, g, 1)
	GaugeSub(nilCtx, g, 1)
	if g.ops != 5 {
		t.Fatalf("plain gauge ops = %d", g.ops)
	}
	h := &plainHistogram{}
	HistogramObserve(nilCtx, h, 1)
	if h.obs != 1 {
		t.Fatalf("plain histogram obs = %d", h.obs)
	}
}

func TestContextHelpersNilContextNormalized(t *testing.T) {
	c := &captureCounter{}
	var nilCtx context.Context
	CounterInc(nilCtx, c)
	if len(c.ctxs) != 1 || c.ctxs[0] == nil {
		t.Fatalf("nil ctx not normalized: %+v", c.ctxs)
	}
}

type fakeRegistry struct {
	counter    Counter
	gauge      Gauge
	histogram  Histogram
	families   []MetricFamily
	gatherCtx  context.Context
	gathered   bool
	collectors []Collector
}

func (f *fakeRegistry) Counter(string, ...string) Counter                { return f.counter }
func (f *fakeRegistry) Gauge(string, ...string) Gauge                    { return f.gauge }
func (f *fakeRegistry) Histogram(string, []float64, ...string) Histogram { return f.histogram }
func (f *fakeRegistry) RegisterCounter(string, string, ...string) (Counter, error) {
	return f.counter, nil
}

func (f *fakeRegistry) RegisterGauge(string, string, ...string) (Gauge, error) {
	return f.gauge, nil
}

func (f *fakeRegistry) RegisterHistogram(string, string, []float64, ...string) (Histogram, error) {
	return f.histogram, nil
}

func (f *fakeRegistry) RegisterCollector(c Collector) {
	f.collectors = append(f.collectors, c)
}

func (f *fakeRegistry) UnregisterCollector(c Collector) {
	for i, got := range f.collectors {
		if sameCollector(got, c) {
			f.collectors = append(f.collectors[:i], f.collectors[i+1:]...)
			return
		}
	}
}
func (f *fakeRegistry) Gather() []MetricFamily { return f.families }

type gatherCtxRegistry struct {
	*fakeRegistry
	err error
}

func (g *gatherCtxRegistry) GatherContext(ctx context.Context) ([]MetricFamily, error) {
	g.gatherCtx = ctx
	g.gathered = true
	return g.families, g.err
}

func TestRegistryMiddleware(t *testing.T) {
	reg := &fakeRegistry{}
	var got Registry
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = GetRegistry(r.Context())
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("ok"))
	})

	rec := httptest.NewRecorder()
	RegistryMiddleware(reg)(next).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if got != reg {
		t.Fatalf("GetRegistry = %v, want %v", got, reg)
	}
	if rec.Code != http.StatusCreated || rec.Body.String() != "ok" {
		t.Fatalf("response = %d %q", rec.Code, rec.Body.String())
	}
}

func TestRegistryMiddlewareNilPassThrough(t *testing.T) {
	var typedNil *fakeRegistry
	for name, reg := range map[string]Registry{"nil": nil, "typed": typedNil} {
		t.Run(name, func(t *testing.T) {
			called := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				if GetRegistry(r.Context()) != nil {
					t.Fatal("nil registry stored in context")
				}
			})
			mw := RegistryMiddleware(reg)
			if mw == nil {
				t.Fatal("RegistryMiddleware returned nil")
			}
			mw(next).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
			if !called {
				t.Fatal("next handler not called")
			}
		})
	}
}

func TestBindContext(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxKey("bound"), "yes")
	c := &captureCounter{}
	g := &captureGauge{}
	h := &captureHistogram{}
	reg := &fakeRegistry{counter: c, gauge: g, histogram: h}

	bound := BindContext(ctx, reg)
	bound.Counter("c", "label").WithLabelValues("a").Inc()
	bound.Gauge("g").WithLabelValues("a").Set(5)
	bound.Histogram("h", nil).WithLabelValues("a").Observe(2)
	for _, got := range append(append(c.ctxs, g.ctxs...), h.ctxs...) {
		if got.Value(ctxKey("bound")) != "yes" {
			t.Fatal("bound context not propagated")
		}
	}
	if len(c.labels) != 1 || c.labels[0] != "a" {
		t.Fatalf("labels = %v", c.labels)
	}

	// Explicit context method on a bound handle takes precedence.
	ctx2 := context.WithValue(context.Background(), ctxKey("explicit"), "yes")
	bc := bound.Counter("c").(ContextCounter)
	bc.IncContext(ctx2)
	if c.ctxs[len(c.ctxs)-1].Value(ctxKey("explicit")) != "yes" {
		t.Fatal("explicit context did not take precedence")
	}

	// Rebinding uses the new context and keeps the underlying registry.
	ctx3 := context.WithValue(context.Background(), ctxKey("rebound"), "yes")
	rebound := BindContext(ctx3, bound)
	rebound.Counter("c").Inc()
	if c.ctxs[len(c.ctxs)-1].Value(ctxKey("rebound")) != "yes" {
		t.Fatal("rebound context not used")
	}

	// Nil context is normalized.
	c.ctxs = nil
	var nilCtx context.Context
	BindContext(nilCtx, reg).Counter("c").Inc()
	if len(c.ctxs) != 1 || c.ctxs[0] == nil {
		t.Fatalf("nil bound ctx not normalized: %+v", c.ctxs)
	}

	// Register methods wrap handles too.
	rc, err := bound.RegisterCounter("c", "help")
	if err != nil {
		t.Fatalf("RegisterCounter: %v", err)
	}
	rc.Inc()
	if c.ctxs[len(c.ctxs)-1].Value(ctxKey("bound")) != "yes" {
		t.Fatal("registered handle lost bound context")
	}

	// Collectors pass through.
	collector := &collecting{}
	bound.RegisterCollector(collector)
	bound.UnregisterCollector(collector)
	if len(reg.collectors) != 0 {
		t.Fatalf("collector not unregistered")
	}
}

type collecting struct{ calls int }

func (c *collecting) Collect() { c.calls++ }

func TestBindContextGatherContextForwarding(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxKey("g"), "yes")
	inner := &gatherCtxRegistry{fakeRegistry: &fakeRegistry{families: []MetricFamily{{Name: "f"}}}}
	bound := BindContext(context.Background(), inner)
	families, err := bound.(ContextGatherer).GatherContext(ctx)
	if err != nil || len(families) != 1 || families[0].Name != "f" {
		t.Fatalf("families=%v err=%v", families, err)
	}
	if !inner.gathered || inner.gatherCtx.Value(ctxKey("g")) != "yes" {
		t.Fatal("GatherContext was not forwarded with ctx")
	}

	plain := &fakeRegistry{families: []MetricFamily{{Name: "plain"}}}
	got, err := BindContext(ctx, plain).(ContextGatherer).GatherContext(ctx)
	if err != nil || len(got) != 1 || got[0].Name != "plain" {
		t.Fatalf("plain gather = %v, %v", got, err)
	}
	if got := BindContext(ctx, plain).Gather(); len(got) != 1 || got[0].Name != "plain" {
		t.Fatalf("Gather passthrough = %v", got)
	}
}

func TestBindContextNilRegistry(t *testing.T) {
	var typedNil *fakeRegistry
	for name, reg := range map[string]Registry{"nil": nil, "typed": typedNil} {
		t.Run(name, func(t *testing.T) {
			bound := BindContext(context.Background(), reg)
			bound.Counter("c").Inc()
			bound.Gauge("g").Inc()
			bound.Histogram("h", nil).Observe(1)
			_, _ = bound.RegisterCounter("c", "")
			bound.RegisterCollector(&collecting{})
			bound.UnregisterCollector(&collecting{})
			if got := bound.Gather(); got != nil {
				t.Fatalf("Gather = %v", got)
			}
			if gatherer, ok := bound.(ContextGatherer); ok {
				if got, err := gatherer.GatherContext(context.Background()); err != nil || got != nil {
					t.Fatalf("GatherContext = %v, %v", got, err)
				}
			}
		})
	}
}

func TestMetricsHandlerForwardsContextToGatherer(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxKey("scrape"), "yes")
	inner := &gatherCtxRegistry{fakeRegistry: &fakeRegistry{families: []MetricFamily{{
		Name: "requests_total", Help: "Total requests", Type: CounterType,
		Metrics: []Metric{{Counter: 1}},
	}}}}
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	Handler(inner).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !inner.gathered || inner.gatherCtx.Value(ctxKey("scrape")) != "yes" {
		t.Fatal("scrape context not forwarded")
	}
}

func TestGaugeHistogramNilHandles(t *testing.T) {
	var g Gauge
	GaugeInc(context.Background(), g)
	GaugeDec(context.Background(), g)
	GaugeSet(context.Background(), g, 1)
	GaugeAdd(context.Background(), g, 1)
	GaugeSub(context.Background(), g, 1)

	var h Histogram
	HistogramObserve(context.Background(), h, 1)

	if bindCounter(context.Background(), nil) != nil {
		t.Fatal("bindCounter(nil) should be nil")
	}
	if bindGauge(context.Background(), nil) != nil {
		t.Fatal("bindGauge(nil) should be nil")
	}
	if bindHistogram(context.Background(), nil) != nil {
		t.Fatal("bindHistogram(nil) should be nil")
	}
}

func TestBindContextAllHandleMethods(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxKey("bound"), "yes")
	explicit := context.WithValue(context.Background(), ctxKey("explicit"), "yes")
	c := &captureCounter{}
	g := &captureGauge{}
	h := &captureHistogram{}
	reg := &fakeRegistry{counter: c, gauge: g, histogram: h}
	bound := BindContext(ctx, reg)

	bc := bound.Counter("c").(ContextCounter)
	bc.Add(2)
	bc.AddContext(explicit, 3)
	bc.WithLabelValues("lbl").Inc()

	bg := bound.Gauge("g").(ContextGauge)
	bg.Inc()
	bg.Dec()
	bg.Set(1)
	bg.Add(2)
	bg.Sub(1)
	bg.WithLabelValues("lbl").Set(4)
	bg.IncContext(explicit)
	bg.DecContext(explicit)
	bg.SetContext(explicit, 5)
	bg.AddContext(explicit, 6)
	bg.SubContext(explicit, 7)

	bh := bound.Histogram("h", nil).(ContextHistogram)
	bh.Observe(1)
	bh.WithLabelValues("lbl").Observe(2)
	bh.ObserveContext(explicit, 3)

	rg, err := bound.RegisterGauge("g", "help")
	if err != nil {
		t.Fatalf("RegisterGauge: %v", err)
	}
	rg.Set(8)
	rh, err := bound.RegisterHistogram("h", "help", []float64{1})
	if err != nil {
		t.Fatalf("RegisterHistogram: %v", err)
	}
	rh.Observe(9)

	if len(c.adds) != 2 {
		t.Fatalf("counter adds = %v", c.adds)
	}
	if len(g.ops) != 12 {
		t.Fatalf("gauge ops = %v", g.ops)
	}
	if len(h.values) != 4 {
		t.Fatalf("histogram values = %v", h.values)
	}
	for _, got := range append(append(c.ctxs, g.ctxs...), h.ctxs...) {
		if got == nil || (got.Value(ctxKey("bound")) != "yes" && got.Value(ctxKey("explicit")) != "yes") {
			t.Fatalf("bound context not propagated: %v", got)
		}
	}
}
