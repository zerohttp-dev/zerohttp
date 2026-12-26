package requestbodysize

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/internal/metricstest"
	"go.zerohttp.dev/zerohttp/v2/metrics"
)

type contextKey struct{}

func TestRequestBodySizeMetricsUseRequestContext(t *testing.T) {
	reg := metricstest.NewRegistry()
	req := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader("1234567890"))
	req.ContentLength = 10
	ctx := metrics.WithRegistry(req.Context(), reg)
	ctx = context.WithValue(ctx, contextKey{}, "present")
	req = req.WithContext(ctx)

	rec := httptest.NewRecorder()
	New(Config{MaxBytes: 4})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", rec.Code)
	}

	contexts := reg.Counters.Contexts()
	if len(contexts) == 0 {
		t.Fatal("rejection metric recorded no context")
	}
	for _, got := range contexts {
		if got == nil || got.Value(contextKey{}) != "present" {
			t.Fatalf("rejection metric context = %v, want request context", got)
		}
	}
}
