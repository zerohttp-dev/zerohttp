package main

import (
	"net/http"
	"testing"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func newTestApp(t *testing.T) *zh.Server {
	t.Helper()
	dir := t.TempDir()
	if err := createSampleFiles(dir); err != nil {
		t.Fatal(err)
	}
	return newApp(dir)
}

func TestJSONETagAndNotModified(t *testing.T) {
	app := newTestApp(t)

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/static-data").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		HeaderExists("ETag")

	etag := w.Header().Get("ETag")
	if etag == "" {
		t.Fatal("empty ETag header")
	}

	req := zhtest.NewRequest(http.MethodGet, "/api/static-data").
		WithHeader("If-None-Match", etag).
		Build()
	w = zhtest.Serve(app, req)
	zhtest.AssertWith(t, w).
		Status(http.StatusNotModified).
		BodyEmpty()
}

func TestFileETagAndNotModified(t *testing.T) {
	app := newTestApp(t)

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/file/hello.txt").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		HeaderExists("ETag").
		BodyContains("Hello, World!")

	etag := w.Header().Get("ETag")
	req := zhtest.NewRequest(http.MethodGet, "/file/hello.txt").
		WithHeader("If-None-Match", etag).
		Build()
	w = zhtest.Serve(app, req)
	zhtest.AssertWith(t, w).Status(http.StatusNotModified)
}

func TestStaticDirServesFile(t *testing.T) {
	app := newTestApp(t)
	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/hello.txt").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains("Hello, World!")
}
