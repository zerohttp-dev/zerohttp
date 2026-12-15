package etag

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

type flusherRecorder struct {
	*httptest.ResponseRecorder
	flushed bool
}

func (f *flusherRecorder) Flush() {
	f.flushed = true
}

func TestETag_NoETagOnStreamingContent(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "text/event-stream")
		_, _ = w.Write([]byte("data: hello\n\n"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_Flush(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := &flusherRecorder{ResponseRecorder: httptest.NewRecorder()}
	handler.ServeHTTP(rec, req)

	zhtest.AssertTrue(t, rec.flushed)
}

// TestETag_FlushPreventsDoubleWrite verifies that calling Flush() during request
// handling doesn't cause the response body to be written twice when finalize()
// is called after next.ServeHTTP(). A flushed response is streaming, so it
// cannot carry an ETag for the complete representation.
func TestETag_FlushPreventsDoubleWrite(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		// After handler returns, middleware calls finalize() again.
		// This should not write the body a second time.
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	body := rec.Body.String()
	// If body is written twice, it would be "hello worldhello world"
	expected := "hello world"
	zhtest.AssertEqual(t, expected, body)

	// The flushed prefix is not the complete representation, so no ETag.
	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

// TestETag_FlushDoesNotHashPrefix verifies that a flush after a partial write
// does not commit an ETag describing only the prefix.
func TestETag_FlushDoesNotHashPrefix(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		_, _ = w.Write([]byte(" world"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, "hello world", rec.Body.String())
	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_FlushThenWrite(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("before"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		_, _ = w.Write([]byte(" after"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, "before after", rec.Body.String())
}

// TestETag_ConcurrentWriteAndFlush tests that concurrent Write operations
// don't cause a data race on the buffer field
func TestETag_ConcurrentWriteAndFlush(t *testing.T) {
	mw := New()

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var wg sync.WaitGroup

		// Simulate concurrent writes
		for range 10 {
			wg.Go(func() {
				_, _ = w.Write([]byte("data"))
				// Note: Flush is not safe for concurrent use in httptest.ResponseRecorder
				// so we only test concurrent writes here which is the actual issue
			})
		}

		wg.Wait()

		// Single flush after all writes complete
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
}
