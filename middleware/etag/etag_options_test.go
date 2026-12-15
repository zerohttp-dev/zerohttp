package etag

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestETag_ExcludedPaths(t *testing.T) {
	handler := New(Config{ExcludedPaths: []string{"/skip"}})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))

	// Request to excluded path
	req1 := httptest.NewRequest(http.MethodGet, "/skip", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)

	zhtest.AssertEmpty(t, rec1.Header().Get(httpx.HeaderETag))

	// Request to non-excluded path
	req2 := httptest.NewRequest(http.MethodGet, "/other", nil)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertNotEmpty(t, rec2.Header().Get(httpx.HeaderETag))
}

func TestETag_ExcludedFunc(t *testing.T) {
	excludedFunc := func(r *http.Request) bool {
		return r.Header.Get("X-Skip-ETag") == "true"
	}

	handler := New(Config{ExcludedFunc: excludedFunc})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))

	// Request with skip header
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	req1.Header.Set("X-Skip-ETag", "true")
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)

	zhtest.AssertEmpty(t, rec1.Header().Get(httpx.HeaderETag))

	// Request without skip header
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertNotEmpty(t, rec2.Header().Get(httpx.HeaderETag))
}

func TestETag_ExcludedPaths_PrefixMatch(t *testing.T) {
	handler := New(Config{ExcludedPaths: []string{"/api/"}})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))

	// Request to path with matching prefix
	req := httptest.NewRequest(http.MethodGet, "/api/users", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_IncludedPaths(t *testing.T) {
	handler := New(Config{
		IncludedPaths: []string{"/api/", "/admin"},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))

	// Request to allowed path - should generate ETag
	req1 := httptest.NewRequest(http.MethodGet, "/api/users", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)

	zhtest.AssertNotEmpty(t, rec1.Header().Get(httpx.HeaderETag))

	// Request to non-allowed path - should skip ETag
	req2 := httptest.NewRequest(http.MethodGet, "/other", nil)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertEmpty(t, rec2.Header().Get(httpx.HeaderETag))
}

func TestETag_BothExcludedAndIncludedPathsPanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		_ = New(Config{
			ExcludedPaths: []string{"/health"},
			IncludedPaths: []string{"/api"},
		})
	})
}

func TestETag_SkipContentTypes(t *testing.T) {
	handler := New(Config{SkipContentTypes: map[string]struct{}{"application/pdf": {}}})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "application/pdf")
		_, _ = w.Write([]byte("pdf content"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_SkipStatusCodes(t *testing.T) {
	handler := New(Config{SkipStatusCodes: map[int]struct{}{http.StatusTeapot: {}}})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte("I'm a teapot"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_NilSkipStatusCodes(t *testing.T) {
	// nil SkipStatusCodes should use defaults
	cfg := Config{
		Algorithm:        FNV,
		Weak:             new(true),
		MaxBufferSize:    new(int64(1024 * 1024)),
		SkipStatusCodes:  nil, // nil
		SkipContentTypes: nil, // nil
	}

	// Manually create middleware with nil maps
	handler := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ew := newETagResponseWriter(w, cfg, r, nil)
			defer ew.release()
			next.ServeHTTP(ew, r)
			ew.finalize()
		})
	}(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("error"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	// Should still work without panic
	zhtest.AssertWith(t, rec).Status(http.StatusInternalServerError)
}

func TestETag_NilSkipContentTypes(t *testing.T) {
	// Test with nil SkipContentTypes
	cfg := Config{
		Algorithm:        FNV,
		Weak:             new(true),
		MaxBufferSize:    new(int64(1024)),
		SkipStatusCodes:  map[int]struct{}{},
		SkipContentTypes: nil, // nil
		ExcludedPaths:    []string{},
	}

	handler := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ew := newETagResponseWriter(w, cfg, r, nil)
			defer ew.release()
			next.ServeHTTP(ew, r)
			ew.finalize()
		})
	}(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
		_, _ = w.Write([]byte("test"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)

	// Should generate ETag even with nil SkipContentTypes
	zhtest.AssertNotEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_NilConfigMaps(t *testing.T) {
	// Test with nil maps to ensure no panic
	cfg := Config{
		Algorithm:       FNV,
		Weak:            new(true),
		MaxBufferSize:   new(int64(1024)),
		SkipStatusCodes: nil,
		ExcludedPaths:   []string{},
	}

	handler := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ew := newETagResponseWriter(w, cfg, r, nil)
			defer ew.release()
			next.ServeHTTP(ew, r)
			ew.finalize()
		})
	}(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("test"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}

func TestETag_MaxBufferSize(t *testing.T) {
	content := strings.Repeat("a", 100)

	// Small buffer that will be exceeded
	handler := New(Config{MaxBufferSize: new(int64(50))})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(content))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	// When buffer is exceeded, response should still be written but without ETag
	zhtest.AssertEqual(t, content, rec.Body.String())
	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_BufferExceedsMaxSize(t *testing.T) {
	// Small max buffer size
	handler := New(Config{MaxBufferSize: new(int64(10))})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Write in two parts - first within limit, second exceeds
		_, _ = w.Write([]byte("0123456789")) // 10 bytes - at limit
		_, _ = w.Write([]byte("more"))       // exceeds limit
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	// Should still get full content
	zhtest.AssertEqual(t, "0123456789more", rec.Body.String())
}

func TestETag_ChunkedTransferEncoding(t *testing.T) {
	// Chunked transfer encoding should skip ETag
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderTransferEncoding, httpx.TransferEncodingChunked)
		_, _ = w.Write([]byte("chunked data"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	// Should not generate ETag for chunked responses
	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))

	// Body should still be written
	zhtest.AssertEqual(t, "chunked data", rec.Body.String())
}

func TestETag_Metrics(t *testing.T) {
	reg := metrics.NewRegistry()
	mw := New()

	// Wrap with metrics middleware to provide registry in context
	metricsMw := metrics.NewMiddleware(metrics.Config{
		Registry:      reg,
		Enabled:       new(true),
		PathLabelFunc: func(p string) string { return p },
	})

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))
	wrapped := metricsMw(handler)

	// First request - should generate ETag and count as miss
	req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
	rr1 := httptest.NewRecorder()
	wrapped.ServeHTTP(rr1, req1)

	zhtest.AssertEqual(t, http.StatusOK, rr1.Code)

	etag := rr1.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, etag)

	// Second request with matching ETag - should be a hit
	req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
	req2.Header.Set(httpx.HeaderIfNoneMatch, etag)
	rr2 := httptest.NewRecorder()
	wrapped.ServeHTTP(rr2, req2)

	zhtest.AssertEqual(t, http.StatusNotModified, rr2.Code)

	// Check metrics
	families := reg.Gather()

	var reqCounter *metrics.MetricFamily
	var genCounter *metrics.MetricFamily
	for _, f := range families {
		switch f.Name {
		case "etag_requests_total":
			reqCounter = &f
		case "etag_generated_total":
			genCounter = &f
		}
	}

	zhtest.AssertNotNil(t, reqCounter)
	zhtest.AssertNotNil(t, genCounter)

	// Should have 1 hit and 1 miss
	hits, misses := 0, 0
	for _, m := range reqCounter.Metrics {
		switch m.Labels["result"] {
		case "hit":
			hits = int(m.Counter)
		case "miss":
			misses = int(m.Counter)
		}
	}
	zhtest.AssertEqual(t, 1, hits)
	zhtest.AssertEqual(t, 1, misses)

	// Should have 2 generated ETags (one per request)
	totalGen := 0
	for _, m := range genCounter.Metrics {
		totalGen = int(m.Counter)
	}
	zhtest.AssertEqual(t, 2, totalGen)
}

func TestETag_ServeHTTP_WithHijacker(t *testing.T) {
	// Test that Hijack is available on the response writer
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Try to access Hijacker interface
		if _, ok := w.(http.Hijacker); ok {
			// Hijacker is available but we can't test actual hijacking in httptest
			_, _ = w.Write([]byte("hijacker available"))
		} else {
			_, _ = w.Write([]byte("hijacker not available"))
		}
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	// The hijacker check runs but actual hijacking isn't possible in tests
	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}

func TestETag_ServeHTTP_WithPusher(t *testing.T) {
	// Test that Pusher is available on the response writer
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Try to access Pusher interface
		if _, ok := w.(http.Pusher); ok {
			_, _ = w.Write([]byte("pusher available"))
		} else {
			_, _ = w.Write([]byte("pusher not available"))
		}
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}
