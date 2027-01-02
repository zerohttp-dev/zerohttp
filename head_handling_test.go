package zerohttp

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/middleware/compress"
	"go.zerohttp.dev/zerohttp/v2/middleware/etag"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestHEAD_PanicReturns500(t *testing.T) {
	app := New(Config{Logger: slog.New(slog.DiscardHandler)})
	app.GET("/panic", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		panic("boom")
	}))

	req := httptest.NewRequest(http.MethodHead, "/panic", nil)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, rec.Code)
}

func TestHEAD_BodyWritesAreNotBuffered(t *testing.T) {
	body := bytes.Repeat([]byte("x"), 1<<20)

	handler := HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		_, err := w.Write(body)
		return err
	})

	w := &countingResponseWriter{header: make(http.Header)}
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodHead, "/", nil))

	// The framework must not retain the body itself. Writes reach the
	// underlying writer, where net/http discards them for HEAD.
	zhtest.AssertEqual(t, len(body), w.written)
}

func TestHEAD_PreservesETag(t *testing.T) {
	app := New(Config{Logger: slog.New(slog.DiscardHandler)})
	app.Use(etag.New())
	app.GET("/data", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return Render.JSON(w, http.StatusOK, M{"ok": true})
	}))

	get := httptest.NewRecorder()
	app.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/data", nil))
	zhtest.AssertEqual(t, http.StatusOK, get.Code)
	getETag := get.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, getETag)

	head := httptest.NewRecorder()
	app.ServeHTTP(head, httptest.NewRequest(http.MethodHead, "/data", nil))
	zhtest.AssertEqual(t, http.StatusOK, head.Code)
	zhtest.AssertEqual(t, getETag, head.Header().Get(httpx.HeaderETag))
}

func TestHEAD_PreservesCompressionHeaders(t *testing.T) {
	app := New(Config{Logger: slog.New(slog.DiscardHandler)})
	app.Use(compress.New())
	app.GET("/data", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return Render.JSON(w, http.StatusOK, M{"ok": true})
	}))

	req := httptest.NewRequest(http.MethodHead, "/data", nil)
	req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, httpx.ContentEncodingGzip, rec.Header().Get(httpx.HeaderContentEncoding))
	zhtest.AssertContains(t, rec.Header().Get(httpx.HeaderVary), httpx.HeaderAcceptEncoding)
}

type countingResponseWriter struct {
	header  http.Header
	written int
}

func (w *countingResponseWriter) Header() http.Header {
	return w.header
}

func (w *countingResponseWriter) WriteHeader(int) {}

func (w *countingResponseWriter) Write(p []byte) (int, error) {
	w.written += len(p)
	return len(p), nil
}
