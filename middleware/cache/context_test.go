package cache

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

type contextKey struct{}

func TestCacheBackgroundRefreshPreservesContextValues(t *testing.T) {
	seen := make(chan any, 1)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if IsBackgroundRefresh(r.Context()) {
			select {
			case seen <- r.Context().Value(contextKey{}):
			default:
			}
		}
		w.Header().Set(httpx.HeaderETag, `"v1"`)
		w.Header().Set(httpx.HeaderCacheControl, "max-age=0, stale-while-revalidate=60")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("body"))
	})
	h := New(Config{DefaultTTL: time.Minute})(handler)

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/bg-context", nil))
	req := httptest.NewRequest(http.MethodGet, "/bg-context", nil)
	req = req.WithContext(context.WithValue(req.Context(), contextKey{}, "preserved"))
	h.ServeHTTP(httptest.NewRecorder(), req)

	select {
	case got := <-seen:
		if got != "preserved" {
			t.Fatalf("background context value = %v, want preserved", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("background refresh did not run")
	}
}
