package metrics

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestObserverRequestSnapshot(t *testing.T) {
	obs := &sessionObserver{}
	mw := NewMiddleware(Config{Observer: obs})
	req := httptest.NewRequest(http.MethodGet, "/original?x=1", nil)
	req.Header.Set("X-Original", "yes")

	rec := serve(mw, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Added", "1")
		r.Header.Del("X-Original")
		r.URL.Path = "/changed"
		w.WriteHeader(http.StatusCreated)
	}), req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d", rec.Code)
	}

	obs.mu.Lock()
	got := obs.ended[0]
	started := obs.startedReq
	obs.mu.Unlock()
	if started == nil || started == req {
		t.Fatal("StartRequest did not receive a request snapshot")
	}
	if started.URL.Path != "/original" || started.Header.Get("X-Original") != "yes" || started.Header.Get("X-Added") != "" {
		t.Fatalf("StartRequest snapshot mutated: %s %v", started.URL.Path, started.Header)
	}
	if got.Request == nil || got.Request == req {
		t.Fatal("observation did not receive a request snapshot")
	}
	if got.Request.URL.Path != "/original" || got.Request.URL.Query().Get("x") != "1" {
		t.Fatalf("snapshot URL = %s?%s", got.Request.URL.Path, got.Request.URL.RawQuery)
	}
	if got.Request.Header.Get("X-Original") != "yes" || got.Request.Header.Get("X-Added") != "" {
		t.Fatalf("snapshot headers mutated: %v", got.Request.Header)
	}
	if got.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d", got.StatusCode)
	}
}

func TestObserverCompletionIsolatesRoutePatternPanic(t *testing.T) {
	obs := &sessionObserver{}
	mw := NewMiddleware(Config{
		Observer: obs,
		RoutePattern: func(*http.Request) (string, bool) {
			panic("route panic")
		},
	})
	rec := serve(mw, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), httptest.NewRequest(http.MethodGet, "/ok", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	obs.mu.Lock()
	defer obs.mu.Unlock()
	if obs.starts != 1 || obs.ends != 1 {
		t.Fatalf("starts=%d ends=%d, want paired lifecycle", obs.starts, obs.ends)
	}
	if got := obs.ended[0]; got.StatusCode != http.StatusOK || got.RoutePattern != "" || got.Panicked {
		t.Fatalf("observation = %+v", got)
	}
}

func TestObserverCompletionPreservesHandlerPanic(t *testing.T) {
	obs := &sessionObserver{}
	mw := NewMiddleware(Config{
		Observer: obs,
		RoutePattern: func(*http.Request) (string, bool) {
			panic("route panic")
		},
	})
	var propagated any
	func() {
		defer func() { propagated = recover() }()
		serve(mw, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			panic("handler boom")
		}), httptest.NewRequest(http.MethodGet, "/ok", nil))
	}()
	if propagated != "handler boom" {
		t.Fatalf("propagated panic = %v, want handler boom", propagated)
	}
	obs.mu.Lock()
	defer obs.mu.Unlock()
	if obs.starts != 1 || obs.ends != 1 {
		t.Fatalf("starts=%d ends=%d, want paired lifecycle", obs.starts, obs.ends)
	}
	got := obs.ended[0]
	if !got.Panicked || got.PanicValue != "handler boom" || got.StatusCode != http.StatusInternalServerError {
		t.Fatalf("observation = %+v", got)
	}
}

type panicLabelsCounter struct{}

func (panicLabelsCounter) Inc()                              {}
func (panicLabelsCounter) Add(float64)                       {}
func (panicLabelsCounter) WithLabelValues(...string) Counter { panic("labels panic") }

func TestObserverCompletionIsolatesRegistryPanic(t *testing.T) {
	obs := &recordingObserver{}
	reg := &fakeRegistry{counter: panicLabelsCounter{}, gauge: &captureGauge{}, histogram: &captureHistogram{}}
	mw := NewMiddleware(Config{Registry: reg, Observer: obs})
	rec := serve(mw, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	}), httptest.NewRequest(http.MethodGet, "/x", nil))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d", rec.Code)
	}
	if obs.count() != 1 {
		t.Fatalf("observations = %d, want 1", obs.count())
	}
	if got := obs.last(t); got.StatusCode != http.StatusAccepted {
		t.Fatalf("observation = %+v", got)
	}
}

func TestObserverPanicWithoutRecover(t *testing.T) {
	obs := &recordingObserver{}
	mw := NewMiddleware(Config{Observer: obs})
	var propagated any
	func() {
		defer func() { propagated = recover() }()
		serve(mw, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			panic("boom")
		}), httptest.NewRequest(http.MethodGet, "/panic", nil))
	}()
	if propagated != "boom" {
		t.Fatalf("propagated panic = %v, want boom", propagated)
	}
	got := obs.last(t)
	if !got.Panicked || got.PanicValue != "boom" || got.StatusCode != http.StatusInternalServerError {
		t.Fatalf("observation = %+v", got)
	}
}

func TestObserverCommittedFlushPreservesStatus(t *testing.T) {
	obs := &recordingObserver{}
	mw := NewMiddleware(Config{Observer: obs})
	rec := serve(mw, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.(http.Flusher).Flush()
		w.WriteHeader(http.StatusInternalServerError)
	}), httptest.NewRequest(http.MethodGet, "/stream", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("recorder status = %d, want 200", rec.Code)
	}
	if got := obs.last(t); got.StatusCode != http.StatusOK {
		t.Fatalf("observed status = %d, want 200", got.StatusCode)
	}
}

type hijackResponseWriter struct {
	header http.Header
	status int
	peer   net.Conn
}

func (h *hijackResponseWriter) Header() http.Header         { return h.header }
func (h *hijackResponseWriter) WriteHeader(code int)        { h.status = code }
func (h *hijackResponseWriter) Write(p []byte) (int, error) { return len(p), nil }
func (h *hijackResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	client, peer := net.Pipe()
	h.peer = peer
	return client, bufio.NewReadWriter(bufio.NewReader(client), bufio.NewWriter(client)), nil
}

func TestObserverCommittedHijackPreservesStatus(t *testing.T) {
	obs := &recordingObserver{}
	mw := NewMiddleware(Config{Observer: obs})
	w := &hijackResponseWriter{header: make(http.Header)}
	mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Fatalf("Hijack: %v", err)
		}
		w.WriteHeader(http.StatusInternalServerError)
		_ = conn.Close()
	})).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ws", nil))
	if w.peer != nil {
		_ = w.peer.Close()
	}
	if w.status != 0 {
		t.Fatalf("underlying status = %d, want untouched", w.status)
	}
	if got := obs.last(t); got.StatusCode != http.StatusOK {
		t.Fatalf("observed status = %d, want 200", got.StatusCode)
	}
}

func TestObserverOnlyDoesNotAttachRegistry(t *testing.T) {
	obs := &recordingObserver{}
	mw := NewMiddleware(Config{Observer: obs})
	called := false
	serve(mw, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		if GetRegistry(r.Context()) != nil {
			t.Error("observer-only mode stored a registry in context")
		}
		w.WriteHeader(http.StatusNoContent)
	}), httptest.NewRequest(http.MethodGet, "/x", nil))
	if !called || obs.count() != 1 {
		t.Fatalf("called=%v observations=%d", called, obs.count())
	}
}

type noopResponseWriter struct{ header http.Header }

func (w *noopResponseWriter) Header() http.Header         { return w.header }
func (w *noopResponseWriter) WriteHeader(int)             {}
func (w *noopResponseWriter) Write(p []byte) (int, error) { return len(p), nil }

type noopObserver struct{}

func (noopObserver) ObserveRequest(context.Context, RequestObservation) {}

func TestObserverMiddlewareAllocations(t *testing.T) {
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := &noopResponseWriter{header: make(http.Header)}

	identity := NewMiddleware(Config{})(next)
	identityAllocs := testing.AllocsPerRun(100, func() {
		identity.ServeHTTP(w, req)
	})
	if identityAllocs != 0 {
		t.Fatalf("identity middleware allocations = %v, want 0", identityAllocs)
	}

	observed := NewMiddleware(Config{Observer: noopObserver{}})(next)
	observerAllocs := testing.AllocsPerRun(100, func() {
		observed.ServeHTTP(w, req)
	})
	if observerAllocs > 12 {
		t.Fatalf("observer middleware allocations = %v, want <= 12", observerAllocs)
	}
}
