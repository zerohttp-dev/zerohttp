package cache

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestCache_UnsafeMethodInvalidates(t *testing.T) {
	for _, method := range []string{
		http.MethodPost,
		http.MethodPut,
		http.MethodPatch,
		http.MethodDelete,
		// Methods outside the common four are unsafe too and must invalidate.
		"PROPFIND",
		"REPORT",
	} {
		t.Run(method, func(t *testing.T) {
			var getCalls atomic.Int32
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					getCalls.Add(1)
					w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
					_, _ = w.Write([]byte("body"))
					return
				}
				w.WriteHeader(http.StatusNoContent)
			})

			h := New(Config{DefaultTTL: time.Minute})(handler)

			req := httptest.NewRequest(http.MethodGet, "/invalidate", nil)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assertCacheStatus(t, w.Header(), "fwd=miss")

			w = httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assertCacheStatus(t, w.Header(), "hit")
			zhtest.AssertEqual(t, int32(1), getCalls.Load())

			unsafeReq := httptest.NewRequest(method, "/invalidate", nil)
			w = httptest.NewRecorder()
			h.ServeHTTP(w, unsafeReq)
			zhtest.AssertEqual(t, http.StatusNoContent, w.Code)
			assertCacheStatus(t, w.Header(), "fwd=method")

			w = httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assertCacheStatus(t, w.Header(), "fwd=miss")
			zhtest.AssertEqual(t, int32(2), getCalls.Load())
		})
	}
}

func TestCache_SafeMethodsDoNotInvalidate(t *testing.T) {
	for _, method := range []string{http.MethodOptions, http.MethodTrace} {
		t.Run(method, func(t *testing.T) {
			var getCalls atomic.Int32
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					getCalls.Add(1)
					w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
					_, _ = w.Write([]byte("body"))
					return
				}
				w.WriteHeader(http.StatusNoContent)
			})

			h := New(Config{DefaultTTL: time.Minute})(handler)

			req := httptest.NewRequest(http.MethodGet, "/safe-method", nil)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assertCacheStatus(t, w.Header(), "fwd=miss")

			w = httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assertCacheStatus(t, w.Header(), "hit")

			w = httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(method, "/safe-method", nil))
			zhtest.AssertEqual(t, http.StatusNoContent, w.Code)
			assertCacheStatus(t, w.Header(), "fwd=method")

			w = httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assertCacheStatus(t, w.Header(), "hit")
			zhtest.AssertEqual(t, int32(1), getCalls.Load())
		})
	}
}

// TestCache_InvalidateUsesScheme verifies that invalidation targets only the
// scheme the unsafe request was received on, matching the scheme-scoped keys.
func TestCache_InvalidateUsesScheme(t *testing.T) {
	var getCalls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			getCalls.Add(1)
			w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
			_, _ = w.Write([]byte("body"))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	h := New(Config{DefaultTTL: time.Minute})(handler)

	req := httptest.NewRequest(http.MethodGet, "/scheme-invalidate", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=miss")

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "hit")

	// An unsafe request over HTTPS must not invalidate the HTTP entry.
	httpsPost := httptest.NewRequest(http.MethodPost, "/scheme-invalidate", nil)
	httpsPost.TLS = &tls.ConnectionState{}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httpsPost)
	zhtest.AssertEqual(t, http.StatusNoContent, w.Code)

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "hit")
	zhtest.AssertEqual(t, int32(1), getCalls.Load())

	// An absolute-form target claiming HTTPS over plaintext still invalidates
	// the HTTP entry, because the transport determines the namespace.
	spoofedPost := httptest.NewRequest(http.MethodPost, "/scheme-invalidate", nil)
	spoofedPost.URL.Scheme = "https"
	w = httptest.NewRecorder()
	h.ServeHTTP(w, spoofedPost)
	zhtest.AssertEqual(t, http.StatusNoContent, w.Code)

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=miss")
	zhtest.AssertEqual(t, int32(2), getCalls.Load())

	// The same unsafe request over HTTP invalidates it.
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/scheme-invalidate", nil))
	zhtest.AssertEqual(t, http.StatusNoContent, w.Code)

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=miss")
	zhtest.AssertEqual(t, int32(3), getCalls.Load())
}

func TestCache_FailedUnsafeMethodDoesNotInvalidate(t *testing.T) {
	var getCalls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			getCalls.Add(1)
			w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
			_, _ = w.Write([]byte("body"))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	})

	h := New(Config{DefaultTTL: time.Minute})(handler)

	req := httptest.NewRequest(http.MethodGet, "/invalidate-failed", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=miss")

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "hit")

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/invalidate-failed", nil))
	zhtest.AssertEqual(t, http.StatusInternalServerError, w.Code)

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "hit")
	zhtest.AssertEqual(t, int32(1), getCalls.Load())
}

func TestCache_BypassRequestHeaders(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte("body"))
	})

	h := New(Config{
		DefaultTTL:           time.Minute,
		CacheAuthenticated:   new(true),
		BypassRequestHeaders: []string{httpx.HeaderXAPIKey},
	})(handler)

	req := httptest.NewRequest(http.MethodGet, "/bypass-header", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=miss")

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "hit")
	zhtest.AssertEqual(t, int32(1), calls.Load())

	bypass := httptest.NewRequest(http.MethodGet, "/bypass-header", nil)
	bypass.Header.Set(httpx.HeaderXAPIKey, "secret")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, bypass)
	assertCacheStatus(t, w.Header(), "fwd=bypass")
	zhtest.AssertEqual(t, int32(2), calls.Load())

	// The bypassed request must not replace or invalidate the stored entry.
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "hit")
	zhtest.AssertEqual(t, int32(2), calls.Load())
}

func TestCache_RangeAndUpgradeBypass(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte("body"))
	})

	h := New(Config{DefaultTTL: time.Minute})(handler)

	req := httptest.NewRequest(http.MethodGet, "/bypass", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "fwd=miss")

	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assertCacheStatus(t, w.Header(), "hit")
	zhtest.AssertEqual(t, int32(1), calls.Load())

	for name, headers := range map[string]map[string]string{
		"range":   {httpx.HeaderRange: "bytes=0-3"},
		"upgrade": {httpx.HeaderUpgrade: "websocket"},
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/bypass", nil)
			for k, v := range headers {
				req.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			assertCacheStatus(t, w.Header(), "fwd=bypass")
		})
	}
	zhtest.AssertEqual(t, int32(3), calls.Load())
}
