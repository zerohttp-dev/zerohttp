package metrics_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/internal/metricstest"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	zrecover "go.zerohttp.dev/zerohttp/v2/middleware/recover"
	"go.zerohttp.dev/zerohttp/v2/middleware/timeout"
)

type externalObserver struct {
	mu  sync.Mutex
	obs []metrics.RequestObservation
}

func (o *externalObserver) ObserveRequest(_ context.Context, obs metrics.RequestObservation) {
	o.mu.Lock()
	o.obs = append(o.obs, obs)
	o.mu.Unlock()
}

func (o *externalObserver) last(t *testing.T) metrics.RequestObservation {
	t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.obs) == 0 {
		t.Fatal("no observations")
	}
	return o.obs[len(o.obs)-1]
}

func TestObserverRequestSnapshotWithTimeout(t *testing.T) {
	obs := &externalObserver{}
	mw := metrics.NewMiddleware(metrics.Config{Observer: obs})
	timeoutMW := timeout.New(timeout.Config{Duration: 20 * time.Millisecond})

	stop := make(chan struct{})
	handlerDone := make(chan struct{})
	handler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		defer close(handlerDone)
		for {
			select {
			case <-stop:
				return
			default:
				r.URL.Path = "/mutated"
				r.URL.RawQuery = "changed=1"
				runtime.Gosched()
			}
		}
	})

	req := httptest.NewRequest(http.MethodGet, "/original", nil)
	req.Header.Set("X-Original", "yes")
	mw(timeoutMW(handler)).ServeHTTP(httptest.NewRecorder(), req)

	got := obs.last(t).Request
	if got == nil {
		t.Fatal("no request snapshot")
	}
	close(stop)
	<-handlerDone
	if got.URL.Path != "/original" || got.URL.RawQuery != "" || got.Header.Get("X-Original") != "yes" {
		t.Fatalf("snapshot mutated: path=%q query=%q headers=%v", got.URL.Path, got.URL.RawQuery, got.Header)
	}
}

func TestObserverPanicBetweenMetricsAndRecover(t *testing.T) {
	obs := &externalObserver{}
	mw := metrics.NewMiddleware(metrics.Config{Observer: obs})
	panicMW := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			panic("between panic")
		})
	}
	final := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	chain := mw(panicMW(zrecover.New()(final)))

	var propagated any
	func() {
		defer func() { propagated = recover() }()
		chain.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
	}()
	if propagated != "between panic" {
		t.Fatalf("propagated panic = %v", propagated)
	}
	got := obs.last(t)
	if !got.Panicked || got.PanicValue != "between panic" || got.StatusCode != http.StatusInternalServerError {
		t.Fatalf("observation = %+v", got)
	}
}

type ctxKey struct{}

func TestMetricsMiddlewareContextPropagation(t *testing.T) {
	reg := metricstest.NewRegistry()
	mw := metrics.NewMiddleware(metrics.Config{Registry: reg})
	req := httptest.NewRequest(http.MethodPost, "/orders", http.NoBody)
	req = req.WithContext(context.WithValue(req.Context(), ctxKey{}, "present"))
	mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("ok"))
	})).ServeHTTP(httptest.NewRecorder(), req)

	check := func(name string, contexts []context.Context) {
		t.Helper()
		if len(contexts) == 0 {
			t.Fatalf("%s recorded no contexts", name)
		}
		for _, ctx := range contexts {
			if ctx == nil || ctx.Value(ctxKey{}) != "present" {
				t.Fatalf("%s context = %v, want request context", name, ctx)
			}
		}
	}
	check("counter", reg.Counters.Contexts())
	check("gauge", reg.Gauges.Contexts())
	check("histogram", reg.Histograms.Contexts())
}
