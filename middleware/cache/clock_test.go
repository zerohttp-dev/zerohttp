package cache

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestCache_ConfigNowControlsFreshness(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	calls := 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = fmt.Fprintf(w, "call %d", calls)
	})
	middleware := New(Config{Now: func() time.Time { return now }})

	serve := func() *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		middleware(handler).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/fresh", nil))
		return recorder
	}

	zhtest.AssertWith(t, serve()).Status(http.StatusOK).Body("call 1")
	zhtest.AssertEqual(t, 1, calls)

	now = now.Add(30 * time.Second)
	zhtest.AssertWith(t, serve()).Status(http.StatusOK).Body("call 1")
	zhtest.AssertEqual(t, 1, calls)

	now = now.Add(31 * time.Second)
	zhtest.AssertWith(t, serve()).Status(http.StatusOK).Body("call 2")
	zhtest.AssertEqual(t, 2, calls)
}

func TestCache_ConfigNowControlsStaleIfError(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	calls := 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if calls > 1 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("origin failed"))
			return
		}
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=10, stale-if-error=60")
		w.Header().Set(httpx.HeaderETag, `"v1"`)
		_, _ = w.Write([]byte("call 1"))
	})
	middleware := New(Config{Now: func() time.Time { return now }})

	serve := func() *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		middleware(handler).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/sie", nil))
		return recorder
	}

	zhtest.AssertWith(t, serve()).Status(http.StatusOK).Body("call 1")

	now = now.Add(20 * time.Second)
	response := serve()
	zhtest.AssertWith(t, response).Status(http.StatusOK).Body("call 1")
	zhtest.AssertContains(t, response.Header().Get(httpx.HeaderCacheStatus), "stale-if-error")
	zhtest.AssertEqual(t, 2, calls)
}

func TestCache_ConfigNowControlsStaleWindow(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	calls := 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=0, stale-while-revalidate=10")
		w.Header().Set(httpx.HeaderETag, `"v1"`)
		_, _ = fmt.Fprintf(w, "call %d", calls)
	})
	middleware := New(Config{Now: func() time.Time { return now }})

	serve := func() *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		middleware(handler).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/window", nil))
		return recorder
	}

	zhtest.AssertWith(t, serve()).Status(http.StatusOK).Body("call 1")

	now = now.Add(20 * time.Second)
	zhtest.AssertWith(t, serve()).Status(http.StatusOK).Body("call 2")
	zhtest.AssertEqual(t, 2, calls)
}
