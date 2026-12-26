package metrics_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/metrics"
	zrecover "go.zerohttp.dev/zerohttp/v2/middleware/recover"
)

type recoverRecordingObserver struct {
	mu  sync.Mutex
	obs []metrics.RequestObservation
}

func (o *recoverRecordingObserver) ObserveRequest(_ context.Context, obs metrics.RequestObservation) {
	o.mu.Lock()
	o.obs = append(o.obs, obs)
	o.mu.Unlock()
}

func (o *recoverRecordingObserver) last(t *testing.T) metrics.RequestObservation {
	t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.obs) == 0 {
		t.Fatal("no observations")
	}
	return o.obs[len(o.obs)-1]
}

func TestObserverMiddlewarePanicWithRecover(t *testing.T) {
	obs := &recoverRecordingObserver{}
	mw := metrics.NewMiddleware(metrics.Config{Observer: obs})
	chain := mw(zrecover.New()(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	})))
	rec := httptest.NewRecorder()
	chain.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	got := obs.last(t)
	if !got.Panicked || got.PanicValue != "boom" || got.StatusCode != http.StatusInternalServerError {
		t.Fatalf("observation = %+v", got)
	}
}

func TestObserverMiddlewarePanicAfterCommitWithRecover(t *testing.T) {
	obs := &recoverRecordingObserver{}
	mw := metrics.NewMiddleware(metrics.Config{Observer: obs})
	chain := mw(zrecover.New()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("partial"))
		panic("late boom")
	})))
	rec := httptest.NewRecorder()
	func() {
		defer func() {
			rvr := recover()
			err, ok := rvr.(error)
			if !ok || !errors.Is(err, http.ErrAbortHandler) {
				t.Fatalf("propagated panic = %v, want ErrAbortHandler", rvr)
			}
		}()
		chain.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	}()
	got := obs.last(t)
	if !got.Panicked || got.PanicValue != "late boom" {
		t.Fatalf("observation = %+v", got)
	}
	if got.StatusCode != http.StatusOK || got.ResponseSize != int64(len("partial")) {
		t.Fatalf("committed status/size = %d/%d", got.StatusCode, got.ResponseSize)
	}
}
