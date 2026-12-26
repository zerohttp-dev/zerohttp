package metrics

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
)

type recordingObserver struct {
	mu   sync.Mutex
	obs  []RequestObservation
	ctxs []context.Context
}

func (o *recordingObserver) ObserveRequest(ctx context.Context, obs RequestObservation) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.obs = append(o.obs, obs)
	o.ctxs = append(o.ctxs, ctx)
}

func (o *recordingObserver) last(t *testing.T) RequestObservation {
	t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.obs) == 0 {
		t.Fatal("no observations recorded")
	}
	return o.obs[len(o.obs)-1]
}

func (o *recordingObserver) count() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.obs)
}

func serve(mw func(http.Handler) http.Handler, h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mw(h).ServeHTTP(rec, req)
	return rec
}

func TestObserverMiddlewareRecordsRequest(t *testing.T) {
	obs := &recordingObserver{}
	mw := NewMiddleware(Config{Observer: obs})
	req := httptest.NewRequest(http.MethodGet, "/users/42?x=1", nil)
	req.ContentLength = 7
	rec := serve(mw, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("ok"))
	}), req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d", rec.Code)
	}
	got := obs.last(t)
	if got.Request == nil || got.RoutePattern != "" {
		t.Fatalf("unexpected observation: %+v", got)
	}
	if got.StatusCode != http.StatusCreated || got.RequestSize != 7 || got.ResponseSize != 2 {
		t.Fatalf("sizes/status = %+v", got)
	}
	if got.Panicked {
		t.Fatal("unexpected panicked")
	}
	if got.StartTime.IsZero() || got.Duration <= 0 {
		t.Fatalf("timing = %v %v", got.StartTime, got.Duration)
	}
}

func TestObserverMiddlewareUnknownContentLength(t *testing.T) {
	obs := &recordingObserver{}
	mw := NewMiddleware(Config{Observer: obs})
	req := httptest.NewRequest(http.MethodPost, "/x", http.NoBody)
	req.ContentLength = -1
	serve(mw, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), req)
	if got := obs.last(t).RequestSize; got != -1 {
		t.Fatalf("RequestSize = %d, want -1", got)
	}
}

func TestObserverMiddlewareCustomLabelsAndRoutePattern(t *testing.T) {
	obs := &recordingObserver{}
	mw := NewMiddleware(Config{
		Observer: obs,
		RoutePattern: func(r *http.Request) (string, bool) {
			if r.URL.Path == "/users/42" {
				return "/users/{id}", true
			}
			return "", false
		},
		CustomLabels: func(*http.Request) map[string]string {
			return map[string]string{"tenant": "acme"}
		},
	})
	serve(mw, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
		httptest.NewRequest(http.MethodGet, "/users/42", nil))
	got := obs.last(t)
	if got.RoutePattern != "/users/{id}" {
		t.Fatalf("RoutePattern = %q", got.RoutePattern)
	}
	if got.CustomLabels["tenant"] != "acme" {
		t.Fatalf("CustomLabels = %v", got.CustomLabels)
	}

	serve(mw, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
		httptest.NewRequest(http.MethodGet, "/missing", nil))
	if got := obs.last(t).RoutePattern; got != "" {
		t.Fatalf("unmatched RoutePattern = %q, want empty", got)
	}
}

func TestObserverMiddlewareSkipsFilteredPaths(t *testing.T) {
	obs := &recordingObserver{}
	mw := NewMiddleware(Config{Observer: obs, ExcludedPaths: []string{"/health"}})
	serve(mw, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
		httptest.NewRequest(http.MethodGet, "/health", nil))
	if obs.count() != 0 {
		t.Fatalf("excluded path observed %d times", obs.count())
	}
	serve(mw, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
		httptest.NewRequest(http.MethodGet, "/ok", nil))
	if obs.count() != 1 {
		t.Fatalf("expected one observation, got %d", obs.count())
	}
}

type sessionObserver struct {
	recordingObserver
	mu         sync.Mutex
	starts     int
	ends       int
	ended      []RequestObservation
	startErr   bool
	endPanics  bool
	nilSess    bool
	startedReq *http.Request
	endCtx     context.Context
}

type testSession struct {
	o *sessionObserver
}

func (s *testSession) End(ctx context.Context, obs RequestObservation) {
	if s.o.endPanics {
		panic("end panic")
	}
	s.o.mu.Lock()
	s.o.ends++
	s.o.ended = append(s.o.ended, obs)
	s.o.endCtx = ctx
	s.o.mu.Unlock()
}

func (o *sessionObserver) StartRequest(ctx context.Context, r *http.Request) RequestSession {
	o.mu.Lock()
	o.starts++
	o.startedReq = r
	o.mu.Unlock()
	if o.startErr {
		panic("start panic")
	}
	if o.nilSess {
		return nil
	}
	return &testSession{o: o}
}

func TestObserverMiddlewareLifecycleSession(t *testing.T) {
	obs := &sessionObserver{}
	mw := NewMiddleware(Config{Observer: obs})
	serve(mw, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	}), httptest.NewRequest(http.MethodGet, "/x", nil))
	if obs.starts != 1 || obs.ends != 1 {
		t.Fatalf("starts=%d ends=%d", obs.starts, obs.ends)
	}
	if len(obs.obs) != 0 {
		t.Fatalf("ObserveRequest should not be called when session is returned")
	}
	obs.mu.Lock()
	got := obs.ended[0]
	obs.mu.Unlock()
	if got.StatusCode != http.StatusAccepted {
		t.Fatalf("End status = %d", got.StatusCode)
	}
}

func TestObserverMiddlewareLifecycleFallbacksAndPanicIsolation(t *testing.T) {
	t.Run("nil session falls back", func(t *testing.T) {
		obs := &sessionObserver{nilSess: true}
		mw := NewMiddleware(Config{Observer: obs})
		rec := serve(mw, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}), httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		if obs.starts != 1 || obs.ends != 0 || len(obs.obs) != 1 {
			t.Fatalf("starts=%d ends=%d obs=%d", obs.starts, obs.ends, len(obs.obs))
		}
	})
	t.Run("start panic", func(t *testing.T) {
		obs := &sessionObserver{startErr: true}
		mw := NewMiddleware(Config{Observer: obs})
		rec := serve(mw, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}), httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		if obs.starts != 1 || len(obs.ended) != 0 || len(obs.obs) != 1 {
			t.Fatalf("unexpected calls: starts=%d ended=%d obs=%d", obs.starts, len(obs.ended), len(obs.obs))
		}
	})
	t.Run("end panic isolated", func(t *testing.T) {
		obs := &sessionObserver{endPanics: true}
		mw := NewMiddleware(Config{Observer: obs})
		rec := serve(mw, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}), httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		if obs.starts != 1 {
			t.Fatalf("starts = %d", obs.starts)
		}
	})
	t.Run("observe panic isolated", func(t *testing.T) {
		mw := NewMiddleware(Config{Observer: panicObserver{}})
		rec := serve(mw, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}), httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
	})
}

type panicObserver struct{}

func (panicObserver) ObserveRequest(context.Context, RequestObservation) { panic("observe panic") }

func TestNewMiddlewareTypedNilObserverIsInactive(t *testing.T) {
	var nilObs *recordingObserver
	mw := NewMiddleware(Config{Observer: nilObs})
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	if reflect.ValueOf(mw(next)).Pointer() != reflect.ValueOf(next).Pointer() {
		t.Fatal("typed-nil observer should return the next handler unchanged")
	}
	serve(mw, next, httptest.NewRequest(http.MethodGet, "/", nil))
}

func TestNewMiddlewareNoRegistryOrObserverIsIdentity(t *testing.T) {
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	h := NewMiddleware(Config{})
	got := h(next)
	if got == nil {
		t.Fatal("nil handler")
	}
	if reflect.ValueOf(got).Pointer() != reflect.ValueOf(next).Pointer() {
		t.Fatal("inactive middleware should return the next handler unchanged")
	}
}

func TestMetricsHandlerContextGathererError(t *testing.T) {
	reg := &gatherErrRegistry{}
	rec := httptest.NewRecorder()
	Handler(reg).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}

type gatherErrRegistry struct{}

var errGather = errors.New("boom")

func (gatherErrRegistry) Counter(string, ...string) Counter                { return nopCounter{} }
func (gatherErrRegistry) Gauge(string, ...string) Gauge                    { return nopGauge{} }
func (gatherErrRegistry) Histogram(string, []float64, ...string) Histogram { return nopHistogram{} }
func (gatherErrRegistry) RegisterCounter(string, string, ...string) (Counter, error) {
	return nopCounter{}, nil
}

func (gatherErrRegistry) RegisterGauge(string, string, ...string) (Gauge, error) {
	return nopGauge{}, nil
}

func (gatherErrRegistry) RegisterHistogram(string, string, []float64, ...string) (Histogram, error) {
	return nopHistogram{}, nil
}
func (gatherErrRegistry) RegisterCollector(Collector)   {}
func (gatherErrRegistry) UnregisterCollector(Collector) {}
func (gatherErrRegistry) Gather() []MetricFamily        { return nil }
func (gatherErrRegistry) GatherContext(context.Context) ([]MetricFamily, error) {
	return nil, errGather
}
