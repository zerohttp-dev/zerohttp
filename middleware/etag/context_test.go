package etag

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/internal/metricstest"
	"go.zerohttp.dev/zerohttp/v2/metrics"
)

type contextKey struct{}

func TestETagMetricsUseRequestContext(t *testing.T) {
	reg := metricstest.NewRegistry()
	req := httptest.NewRequest(http.MethodGet, "/resource", nil)
	ctx := metrics.WithRegistry(req.Context(), reg)
	ctx = context.WithValue(ctx, contextKey{}, "present")
	req = req.WithContext(ctx)

	rec := httptest.NewRecorder()
	New()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("hello"))
	})).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}

	contexts := reg.Counters.Contexts()
	if len(contexts) == 0 {
		t.Fatal("etag metrics recorded no context")
	}
	for _, got := range contexts {
		if got == nil || got.Value(contextKey{}) != "present" {
			t.Fatalf("etag metric context = %v, want request context", got)
		}
	}
}
