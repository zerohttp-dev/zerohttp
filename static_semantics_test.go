package zerohttp

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func writeStaticFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	zhtest.AssertNoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	zhtest.AssertNoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func staticTestRouter(t *testing.T, dir string, cfg StaticConfig) Router {
	t.Helper()
	router := NewRouter()
	router.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("custom-404"))
	}))
	router.StaticDir(dir, cfg)
	return router
}

func getStatic(t *testing.T, router Router, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func TestRouter_StaticIndexAndFallback(t *testing.T) {
	dir := t.TempDir()
	writeStaticFile(t, dir, "index.html", "root index")
	writeStaticFile(t, dir, "app.js", "app")
	writeStaticFile(t, dir, "docs/index.html", "docs index")
	writeStaticFile(t, dir, "api/index.html", "api index")
	writeStaticFile(t, dir, "api/data.txt", "api data")
	writeStaticFile(t, dir, "foo..bar.txt", "dots")
	zhtest.AssertNoError(t, os.MkdirAll(filepath.Join(dir, "empty"), 0o750))
	zhtest.AssertNoError(t, os.MkdirAll(filepath.Join(dir, "evil.com"), 0o750))

	tests := []struct {
		name       string
		cfg        StaticConfig
		target     string
		wantStatus int
		wantBody   string
		wantLoc    string
	}{
		{
			name: "root index without fallback", target: "/",
			wantStatus: http.StatusOK, wantBody: "root index",
		},
		{
			name: "root index with fallback", cfg: StaticConfig{Fallback: true}, target: "/",
			wantStatus: http.StatusOK, wantBody: "root index",
		},
		{
			name: "nested index without fallback", target: "/docs/",
			wantStatus: http.StatusOK, wantBody: "docs index",
		},
		{
			name: "nested index with fallback", cfg: StaticConfig{Fallback: true}, target: "/docs/",
			wantStatus: http.StatusOK, wantBody: "docs index",
		},
		{
			name: "nested directory redirect", target: "/docs",
			wantStatus: http.StatusMovedPermanently, wantLoc: "/docs/",
		},
		{
			name: "nested directory redirect with fallback", cfg: StaticConfig{Fallback: true}, target: "/docs",
			wantStatus: http.StatusMovedPermanently, wantLoc: "/docs/",
		},
		{
			name: "scheme-relative path is canonicalized by the mux", target: "//evil.com",
			wantStatus: http.StatusTemporaryRedirect, wantLoc: "/evil.com",
		},
		{
			name: "encoded scheme-relative directory redirect is rooted", target: "/%2fevil.com",
			wantStatus: http.StatusMovedPermanently, wantLoc: "/evil.com/",
		},
		{
			name: "backslash authority redirect is rooted", target: "/\\evil.com",
			wantStatus: http.StatusMovedPermanently, wantLoc: "/evil.com/",
		},
		{
			name: "fallback for client route", cfg: StaticConfig{Fallback: true}, target: "/client/route",
			wantStatus: http.StatusOK, wantBody: "root index",
		},
		{
			name: "missing without fallback", target: "/client/route",
			wantStatus: http.StatusNotFound, wantBody: "custom-404",
		},
		{
			name: "empty directory without fallback", target: "/empty/",
			wantStatus: http.StatusNotFound, wantBody: "custom-404",
		},
		{
			name: "empty directory with fallback", cfg: StaticConfig{Fallback: true}, target: "/empty/",
			wantStatus: http.StatusOK, wantBody: "root index",
		},
		{
			name: "legitimate dots in filename", target: "/foo..bar.txt",
			wantStatus: http.StatusOK, wantBody: "dots",
		},
		{
			name:   "existing file under API prefix",
			cfg:    StaticConfig{Fallback: true, APIPrefixes: []string{"/api/"}},
			target: "/api/data.txt", wantStatus: http.StatusOK, wantBody: "api data",
		},
		{
			name:   "directory index under API prefix",
			cfg:    StaticConfig{Fallback: true, APIPrefixes: []string{"/api/"}},
			target: "/api/", wantStatus: http.StatusOK, wantBody: "api index",
		},
		{
			name:   "missing path under API prefix",
			cfg:    StaticConfig{Fallback: true, APIPrefixes: []string{"/api/"}},
			target: "/api/missing", wantStatus: http.StatusNotFound, wantBody: "custom-404",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := staticTestRouter(t, dir, tt.cfg)
			rec := getStatic(t, router, tt.target)
			zhtest.AssertEqual(t, tt.wantStatus, rec.Code)
			if tt.wantBody != "" {
				zhtest.AssertEqual(t, tt.wantBody, rec.Body.String())
			}
			if tt.wantLoc != "" {
				zhtest.AssertEqual(t, tt.wantLoc, rec.Header().Get("Location"))
			}
		})
	}
}

func TestStaticRedirect_RejectsOffHostLocations(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/start", nil)

	for _, location := range []string{"//evil.com", "/\\evil.com", "https://evil.com"} {
		rec := httptest.NewRecorder()
		staticRedirect(rec, req, location)
		zhtest.AssertEqual(t, http.StatusMovedPermanently, rec.Code)
		zhtest.AssertEqual(t, "/", rec.Header().Get("Location"))
	}

	rec := httptest.NewRecorder()
	staticRedirect(rec, req, "/same-host/")
	zhtest.AssertEqual(t, "/same-host/", rec.Header().Get("Location"))
}

func TestRouter_FilesMissingUsesNotFound(t *testing.T) {
	router := NewRouter()
	router.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("files-404:" + r.URL.Path)) //nolint:gosec // asserts the path reachable in a 404 body
	}))
	router.FilesFS("/static/", testFilesFS, "testdata/files")
	router.FilesDir("/files/", "testdata/files")

	for _, target := range []string{
		"/static/missing.txt",
		"/files/missing.txt",
		"/static/listing/",
		"/files/listing/",
	} {
		rec := getStatic(t, router, target)
		zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
		zhtest.AssertEqual(t, "files-404:"+target, rec.Body.String())
	}
}

func TestRouter_StaticConfigPrefixesCloned(t *testing.T) {
	dir := t.TempDir()
	writeStaticFile(t, dir, "index.html", "root index")

	prefixes := []string{"/api/"}
	router := staticTestRouter(t, dir, StaticConfig{Fallback: true, APIPrefixes: prefixes})
	prefixes[0] = "/other/"

	rec := getStatic(t, router, "/api/missing")
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
	zhtest.AssertEqual(t, "custom-404", rec.Body.String())
}

func TestRouter_FilesIndexResolution(t *testing.T) {
	router := NewRouter()
	router.FilesFS("/static/", testFilesFS, "testdata/files")

	rec := getStatic(t, router, "/static/")
	zhtest.AssertWith(t, rec).Status(http.StatusOK).BodyContains("files index")

	rec = getStatic(t, router, "/static/docs/")
	zhtest.AssertWith(t, rec).Status(http.StatusOK).BodyContains("docs index")

	rec = getStatic(t, router, "/static/index.html")
	zhtest.AssertEqual(t, http.StatusMovedPermanently, rec.Code)
}

func TestRouter_StaticLegitimateDotsInFilesDir(t *testing.T) {
	dir := t.TempDir()
	writeStaticFile(t, dir, "foo..bar.txt", "dots")

	router := NewRouter()
	router.FilesDir("/files/", dir)

	rec := getStatic(t, router, "/files/foo..bar.txt")
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("dots")
}

func TestRouter_StaticDirectoryListingsIgnored(t *testing.T) {
	dir := t.TempDir()
	zhtest.AssertNoError(t, os.MkdirAll(filepath.Join(dir, "empty"), 0o750))
	writeStaticFile(t, dir, "empty/child.txt", "child")

	cfg := DefaultConfig()
	cfg.StaticDirectoryListings = true
	router := newRouterWithConfig(nil, cfg)
	router.StaticDir(dir, StaticConfig{})

	rec := getStatic(t, router, "/empty/")
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
	zhtest.AssertNotContains(t, rec.Body.String(), "child.txt")
}

// countingFS records how many times the handler opens the filesystem.
type countingFS struct {
	fsys  fs.FS
	opens atomic.Int64
}

func (f *countingFS) Open(name string) (fs.File, error) {
	f.opens.Add(1)
	return f.fsys.Open(name)
}

func TestRouter_StaticOpensFileOnce(t *testing.T) {
	filesystem := &countingFS{fsys: fstest.MapFS{
		"app.js": &fstest.MapFile{Data: []byte("console.log('app')")},
	}}

	router := NewRouter()
	router.StaticFS(filesystem, "", StaticConfig{})

	rec := getStatic(t, router, "/app.js")
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("console.log('app')")
	zhtest.AssertEqual(t, int64(1), filesystem.opens.Load())

	rec = getStatic(t, router, "/app.js")
	zhtest.AssertWith(t, rec).Status(http.StatusOK)
	zhtest.AssertEqual(t, int64(2), filesystem.opens.Load())
}

func TestStaticETagCache_SubSecondModTime(t *testing.T) {
	fsys := fstest.MapFS{
		"a.txt": &fstest.MapFile{Data: []byte("AAAA"), ModTime: time.Unix(1700000000, 100)},
		"b.txt": &fstest.MapFile{Data: []byte("BBBB"), ModTime: time.Unix(1700000000, 200)},
	}
	infoA, err := fs.Stat(fsys, "a.txt")
	zhtest.AssertNoError(t, err)
	infoB, err := fs.Stat(fsys, "b.txt")
	zhtest.AssertNoError(t, err)

	cache := newStaticETagCache()
	tagA := cache.get(infoA, nil)
	tagB := cache.get(infoB, nil)
	zhtest.AssertNotEmpty(t, tagA)
	zhtest.AssertNotEqual(t, tagA, tagB)
}

func TestRouter_StaticRangeNotSatisfiableKeepsHeaders(t *testing.T) {
	cfg := DefaultConfig()
	cfg.StaticCacheControl = func(string, bool) string { return "custom-cache" }
	router := newRouterWithConfig(nil, cfg)
	router.FilesFS("/static/", testFilesFS, "testdata/files")

	req := httptest.NewRequest(http.MethodGet, "/static/test.txt", nil)
	req.Header.Set("Range", "bytes=100000-100001")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusRequestedRangeNotSatisfiable, rec.Code)
	zhtest.AssertEqual(t, "custom-cache", rec.Header().Get("Cache-Control"))
	zhtest.AssertNotEmpty(t, rec.Header().Get("ETag"))
}

func TestRouter_FilesIndexTrailingSlashRedirectsToDirectory(t *testing.T) {
	router := NewRouter()
	router.FilesFS("/static/", testFilesFS, "testdata/files")

	rec := getStatic(t, router, "/static/index.html/")
	zhtest.AssertEqual(t, http.StatusMovedPermanently, rec.Code)
	zhtest.AssertEqual(t, "/static/", rec.Header().Get("Location"))
}

func TestStaticRedirect_EscapesLocationPath(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/public/h%23sh?x=1", nil)
	rec := httptest.NewRecorder()
	staticRedirect(rec, req, rootedPath(req.URL.Path)+"/")
	zhtest.AssertEqual(t, http.StatusMovedPermanently, rec.Code)
	zhtest.AssertEqual(t, "/public/h%23sh/?x=1", rec.Header().Get("Location"))

	tests := []struct {
		target string
		want   string
	}{
		{"/public/100%/", "/public/100%25/"},
		{"/public/a b/", "/public/a%20b/"},
		{"/public/h#sh/", "/public/h%23sh/"},
	}
	for _, tc := range tests {
		rec := httptest.NewRecorder()
		staticRedirect(rec, httptest.NewRequest(http.MethodGet, "/", nil), tc.target)
		zhtest.AssertEqual(t, tc.want, rec.Header().Get("Location"))
	}
}
