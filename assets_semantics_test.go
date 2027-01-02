package zerohttp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func newTestAssets(t *testing.T, files map[string]string, cfg AssetConfig) *Assets {
	t.Helper()
	fsys := make(fstest.MapFS, len(files))
	for name, content := range files {
		fsys[name] = &fstest.MapFile{Data: []byte(content)}
	}
	assets, err := NewAssets(fsys, cfg)
	zhtest.AssertNoError(t, err)
	return assets
}

func registerAssets(t *testing.T, router Router, assets *Assets) {
	t.Helper()
	register, ok := router.(AssetRegisterer)
	zhtest.AssertTrue(t, ok)
	register.AssetsFS(assets)
}

func newAssetRouter(t *testing.T, assets *Assets) Router {
	t.Helper()
	router := NewRouter()
	router.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("assets-404:" + r.URL.Path))
	}))
	registerAssets(t, router, assets)
	return router
}

func doAssetRequest(t *testing.T, router Router, method, target string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestAssetsFS_FingerprintedAndLogicalPaths(t *testing.T) {
	assets := newTestAssets(t, map[string]string{
		"style.css":       "body{color:red}",
		"app.min.js":      "var app=1;",
		"images/logo.png": "PNGDATA",
		"dir/my file.css": "body{color:blue}",
	}, AssetConfig{Prefix: "/public/", HashLength: 10})
	router := newAssetRouter(t, assets)

	hashedStyle := assets.URL("style.css")
	rec := doAssetRequest(t, router, http.MethodGet, hashedStyle, nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusOK).
		Body("body{color:red}").
		Header("Cache-Control", assetImmutableCacheControl).
		HeaderContains("Content-Type", "text/css")
	etag := rec.Header().Get("ETag")
	zhtest.AssertNotEmpty(t, etag)

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusOK).
		Body("body{color:red}").
		Header("Cache-Control", assetRevalidateCacheControl).
		Header("ETag", etag).
		HeaderContains("Content-Type", "text/css")

	for _, logical := range []string{"app.min.js", "images/logo.png", "dir/my file.css"} {
		hashed := assets.URL(logical)
		unhashed := "/public/" + escapeAssetPath(logical)
		zhtest.AssertTrue(t, hashed != unhashed)

		rec = doAssetRequest(t, router, http.MethodGet, hashed, nil)
		zhtest.AssertWith(t, rec).
			Status(http.StatusOK).
			Header("Cache-Control", assetImmutableCacheControl)

		rec = doAssetRequest(t, router, http.MethodGet, unhashed, nil)
		zhtest.AssertWith(t, rec).
			Status(http.StatusOK).
			Header("Cache-Control", assetRevalidateCacheControl)
	}

	wrongHash := "/public/style-0000000000.css"
	zhtest.AssertTrue(t, wrongHash != hashedStyle)
	for _, target := range []string{wrongHash, "/public/missing.css", "/public/images/"} {
		rec = doAssetRequest(t, router, http.MethodGet, target, nil)
		zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
		zhtest.AssertEqual(t, "assets-404:"+target, rec.Body.String())
		zhtest.AssertEqual(t, "", rec.Header().Get("Cache-Control"))
	}
}

func TestAssetsFS_ConditionalRequestsHeadAndRange(t *testing.T) {
	assets := newTestAssets(t, map[string]string{
		"app.js": "0123456789",
	}, AssetConfig{Prefix: "/public/"})
	router := newAssetRouter(t, assets)
	hashed := assets.URL("app.js")

	rec := doAssetRequest(t, router, http.MethodGet, "/public/app.js", nil)
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("0123456789")
	etag := rec.Header().Get("ETag")
	zhtest.AssertNotEmpty(t, etag)

	rec = doAssetRequest(t, router, http.MethodGet, "/public/app.js", map[string]string{"If-None-Match": etag})
	zhtest.AssertWith(t, rec).
		Status(http.StatusNotModified).
		BodyEmpty().
		Header("Cache-Control", assetRevalidateCacheControl)

	rec = doAssetRequest(t, router, http.MethodGet, hashed, map[string]string{"If-None-Match": etag})
	zhtest.AssertWith(t, rec).
		Status(http.StatusNotModified).
		BodyEmpty().
		Header("Cache-Control", assetImmutableCacheControl)

	rec = doAssetRequest(t, router, http.MethodGet, hashed, map[string]string{"Range": "bytes=0-3"})
	zhtest.AssertWith(t, rec).
		Status(http.StatusPartialContent).
		Body("0123").
		Header("Content-Range", "bytes 0-3/10").
		Header("Cache-Control", assetImmutableCacheControl)

	rec = doAssetRequest(t, router, http.MethodGet, "/public/app.js", map[string]string{"Range": "bytes=0-3"})
	zhtest.AssertWith(t, rec).
		Status(http.StatusPartialContent).
		Body("0123").
		Header("Cache-Control", assetRevalidateCacheControl)

	rec = doAssetRequest(t, router, http.MethodGet, hashed, map[string]string{"Range": "bytes=100-200"})
	zhtest.AssertEqual(t, http.StatusRequestedRangeNotSatisfiable, rec.Code)
	zhtest.AssertEqual(t, assetImmutableCacheControl, rec.Header().Get("Cache-Control"))
	zhtest.AssertNotEmpty(t, rec.Header().Get("ETag"))

	rec = doAssetRequest(t, router, http.MethodGet, "/public/app.js", map[string]string{"Range": "bytes=100-200"})
	zhtest.AssertEqual(t, http.StatusRequestedRangeNotSatisfiable, rec.Code)
	zhtest.AssertEqual(t, assetRevalidateCacheControl, rec.Header().Get("Cache-Control"))
	zhtest.AssertNotEmpty(t, rec.Header().Get("ETag"))

	rec = doAssetRequest(t, router, http.MethodHead, hashed, nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusOK).
		BodyEmpty().
		Header("Content-Length", "10").
		Header("Cache-Control", assetImmutableCacheControl)

	rec = doAssetRequest(t, router, http.MethodHead, "/public/app.js", nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusOK).
		BodyEmpty().
		Header("Content-Length", "10").
		Header("Cache-Control", assetRevalidateCacheControl)

	rec = doAssetRequest(t, router, http.MethodPost, hashed, nil)
	zhtest.AssertEqual(t, http.StatusMethodNotAllowed, rec.Code)
}

func TestAssetsFS_IgnoresStaticCacheControlHook(t *testing.T) {
	cfg := DefaultConfig()
	cfg.StaticCacheControl = func(string, bool) string { return "public, max-age=60" }
	cfg.StaticContentTypes = map[string]string{".css": "text/css; charset=iso-8859-1"}

	assets := newTestAssets(t, map[string]string{
		"style.css": "body{}",
	}, AssetConfig{Prefix: "/public/"})
	router := newRouterWithConfig(nil, cfg)
	registerAssets(t, router, assets)

	rec := doAssetRequest(t, router, http.MethodGet, assets.URL("style.css"), nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusOK).
		Header("Cache-Control", assetImmutableCacheControl).
		Header("Content-Type", "text/css; charset=iso-8859-1")

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusOK).
		Header("Cache-Control", assetRevalidateCacheControl).
		Header("Content-Type", "text/css; charset=iso-8859-1")
}

func TestAssetsFS_DoesNotApplySPAFallback(t *testing.T) {
	router := NewRouter()
	router.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("spa-404:" + r.URL.Path))
	}))
	router.StaticFS(fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("spa index")},
	}, "", StaticConfig{Fallback: true})

	assets := newTestAssets(t, map[string]string{
		"style.css": "body{}",
	}, AssetConfig{Prefix: "/public/"})
	registerAssets(t, router, assets)

	rec := doAssetRequest(t, router, http.MethodGet, "/client/route", nil)
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("spa index")

	rec = doAssetRequest(t, router, http.MethodGet, assets.URL("style.css"), nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusOK).
		Body("body{}").
		Header("Cache-Control", assetImmutableCacheControl)

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style-0000000000.css", nil)
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
	zhtest.AssertEqual(t, "spa-404:/public/style-0000000000.css", rec.Body.String())

	rec = doAssetRequest(t, router, http.MethodGet, "/public/missing.css", nil)
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
	zhtest.AssertEqual(t, "spa-404:/public/missing.css", rec.Body.String())
}

func TestAssetsFS_DirectoryIndexRevalidates(t *testing.T) {
	assets := newTestAssets(t, map[string]string{
		"docs/index.html": "<h1>docs</h1>",
	}, AssetConfig{Prefix: "/public/"})
	router := newAssetRouter(t, assets)

	rec := doAssetRequest(t, router, http.MethodGet, "/public/docs/", nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusOK).
		Body("<h1>docs</h1>").
		Header("Cache-Control", assetRevalidateCacheControl)

	rec = doAssetRequest(t, router, http.MethodGet, "/public/docs", nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusMovedPermanently).
		Header("Location", "/public/docs/")

	rec = doAssetRequest(t, router, http.MethodGet, "/public/docs/index.html", nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusMovedPermanently).
		Header("Location", "/public/docs/")
}

func TestAssetsFS_RouteIntrospectionAndMiddleware(t *testing.T) {
	var middlewareCalls int
	mw := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			middlewareCalls++
			w.Header().Set("X-Test-Middleware", "applied")
			next.ServeHTTP(w, r)
		})
	}

	router := NewRouter(mw)
	assets := newTestAssets(t, map[string]string{
		"style.css": "body{}",
	}, AssetConfig{Prefix: "/public/"})
	registerAssets(t, router, assets)

	hashed := assets.URL("style.css")
	rec := doAssetRequest(t, router, http.MethodGet, hashed, nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusOK).
		Header("X-Test-Middleware", "applied")
	zhtest.AssertEqual(t, 1, middlewareCalls)

	handler, ok := router.RouteHandler(http.MethodGet, "/public/{path...}")
	zhtest.AssertTrue(t, ok)
	zhtest.AssertNotNil(t, handler)

	pattern, ok := router.RoutePattern(httptest.NewRequest(http.MethodGet, hashed, nil))
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "/public/{path...}", pattern)

	var found bool
	for _, route := range router.Routes() {
		if route.Method == http.MethodGet && route.Pattern == "/public/{path...}" && !route.Implicit {
			found = true
			zhtest.AssertEqual(t, 1, route.MiddlewareCount)
		}
	}
	zhtest.AssertTrue(t, found)
}

func TestAssetsFS_PanicsOnNilAssets(t *testing.T) {
	app := New()
	zhtest.AssertPanicContains(t, func() {
		app.AssetsFS(nil)
	}, "non-nil *Assets")
}

func TestAssetsFS_ServesUnhashedDotfileAndExtensionlessFiles(t *testing.T) {
	assets := newTestAssets(t, map[string]string{
		"README":    "no extension",
		".env":      "SECRET=1",
		"style.css": "body{}",
	}, AssetConfig{Prefix: "/public/"})
	router := newAssetRouter(t, assets)

	for name, want := range map[string]string{
		"/public/README": "no extension",
		"/public/.env":   "SECRET=1",
	} {
		rec := doAssetRequest(t, router, http.MethodGet, name, nil)
		zhtest.AssertWith(t, rec).
			Status(http.StatusOK).
			Body(want).
			Header("Cache-Control", assetRevalidateCacheControl)
	}

	// Skipped files are never fingerprinted, so hashed requests are not served.
	zhtest.AssertTrue(t, !strings.Contains(assets.URL("README"), "-"))
}

func TestAssetsFS_RejectsStaleFingerprint(t *testing.T) {
	content := "body{}"
	oldHash := "0000000000"
	if oldHash == assetHash(t, content, 10) {
		oldHash = "1111111111"
	}
	staleURL := "/public/style-" + oldHash + ".css"

	assets := newTestAssets(t, map[string]string{
		"style.css": content,
	}, AssetConfig{Prefix: "/public/", HashLength: 10})
	router := newAssetRouter(t, assets)

	rec := doAssetRequest(t, router, http.MethodGet, staleURL, nil)
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
	zhtest.AssertEqual(t, "assets-404:"+staleURL, rec.Body.String())

	// The current hash still serves the logical source.
	rec = doAssetRequest(t, router, http.MethodGet, assets.URL("style.css"), nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusOK).
		Body(content).
		Header("Cache-Control", assetImmutableCacheControl)
}

func TestAssetsFS_ChangedFileIsNotServedUnderOldHash(t *testing.T) {
	initial := "body{a:1}"
	updated := "body{b:2}"
	fsys := fstest.MapFS{
		"style.css": &fstest.MapFile{Data: []byte(initial)},
	}
	assets, err := NewAssets(fsys, AssetConfig{Prefix: "/public/", HashLength: 10})
	zhtest.AssertNoError(t, err)
	router := newAssetRouter(t, assets)
	oldURL := assets.URL("style.css")

	rec := doAssetRequest(t, router, http.MethodGet, oldURL, nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusOK).
		Body(initial).
		Header("Cache-Control", assetImmutableCacheControl)

	fsys["style.css"] = &fstest.MapFile{Data: []byte(updated)}

	rec = doAssetRequest(t, router, http.MethodGet, oldURL, nil)
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
	zhtest.AssertEqual(t, "assets-404:"+oldURL, rec.Body.String())

	newHashURL := "/public/style-" + assetHash(t, updated, 10) + ".css"
	zhtest.AssertTrue(t, newHashURL != oldURL)
	rec = doAssetRequest(t, router, http.MethodGet, newHashURL, nil)
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusOK).
		Body(updated).
		Header("Cache-Control", assetRevalidateCacheControl)
}

func TestAssetsFS_VerificationCacheInvalidatesOnModTimeChange(t *testing.T) {
	initial := "AAAA"
	updated := "BBBB"
	fsys := fstest.MapFS{
		"style.css": &fstest.MapFile{
			Data:    []byte(initial),
			ModTime: time.Unix(1700000000, 100),
		},
	}
	assets, err := NewAssets(fsys, AssetConfig{Prefix: "/public/", HashLength: 10})
	zhtest.AssertNoError(t, err)
	router := newAssetRouter(t, assets)
	oldURL := assets.URL("style.css")

	rec := doAssetRequest(t, router, http.MethodGet, oldURL, nil)
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body(initial)

	fsys["style.css"] = &fstest.MapFile{
		Data:    []byte(updated),
		ModTime: time.Unix(1700000000, 200),
	}

	rec = doAssetRequest(t, router, http.MethodGet, oldURL, nil)
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusOK).
		Body(updated).
		Header("Cache-Control", assetRevalidateCacheControl)
}

func TestAssetsFS_FingerprintShapedNameWithoutBaseStaysLogical(t *testing.T) {
	assets := newTestAssets(t, map[string]string{
		"jquery-1234567890.js": "library",
	}, AssetConfig{Prefix: "/public/", HashLength: 10})
	router := newAssetRouter(t, assets)

	rec := doAssetRequest(t, router, http.MethodGet, "/public/jquery-1234567890.js", nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusOK).
		Body("library").
		Header("Cache-Control", assetRevalidateCacheControl)
}

func TestAssetsFS_DirectoryListingRevalidates(t *testing.T) {
	cfg := DefaultConfig()
	cfg.StaticDirectoryListings = true

	assets := newTestAssets(t, map[string]string{
		"listing/child.txt": "child",
	}, AssetConfig{Prefix: "/public/"})
	router := newRouterWithConfig(nil, cfg)
	registerAssets(t, router, assets)

	rec := doAssetRequest(t, router, http.MethodGet, "/public/listing/", nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusOK).
		Header("Cache-Control", assetRevalidateCacheControl).
		BodyContains("child.txt")
}

func TestAssetsFS_IndexTrailingSlashRedirectsToDirectory(t *testing.T) {
	assets := newTestAssets(t, map[string]string{
		"index.html":      "root index",
		"docs/index.html": "docs index",
	}, AssetConfig{Prefix: "/public/"})
	router := newAssetRouter(t, assets)

	tests := []struct {
		target string
		want   string
	}{
		{"/public/index.html/", "/public/"},
		{"/public/docs/index.html/", "/public/docs/"},
	}
	for _, tc := range tests {
		rec := doAssetRequest(t, router, http.MethodGet, tc.target, nil)
		zhtest.AssertWith(t, rec).
			Status(http.StatusMovedPermanently).
			Header("Location", tc.want)
	}

	rec := doAssetRequest(t, router, http.MethodGet, "/public/", nil)
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("root index")
}

func TestAssetsFS_DirectoryRedirectEscapesLocation(t *testing.T) {
	assets := newTestAssets(t, map[string]string{
		"h#sh/index.html": "hash dir",
		"100%/index.html": "percent dir",
		"a b/index.html":  "space dir",
	}, AssetConfig{Prefix: "/public/"})
	router := newAssetRouter(t, assets)

	tests := []struct {
		target string
		loc    string
		body   string
	}{
		{"/public/h%23sh", "/public/h%23sh/", "hash dir"},
		{"/public/100%25", "/public/100%25/", "percent dir"},
		{"/public/a%20b", "/public/a%20b/", "space dir"},
	}
	for _, tc := range tests {
		rec := doAssetRequest(t, router, http.MethodGet, tc.target, nil)
		zhtest.AssertWith(t, rec).
			Status(http.StatusMovedPermanently).
			Header("Location", tc.loc)

		rec = doAssetRequest(t, router, http.MethodGet, tc.loc, nil)
		zhtest.AssertWith(t, rec).Status(http.StatusOK).Body(tc.body)
	}
}

func TestAssetsFS_ContentTypeCaseCollisionIsDeterministic(t *testing.T) {
	cfg := DefaultConfig()
	cfg.StaticContentTypes = map[string]string{
		".CSS": "text/css; charset=iso-8859-1",
		".css": "text/css; charset=utf-8",
	}

	assets := newTestAssets(t, map[string]string{
		"style.css": "body{}",
	}, AssetConfig{Prefix: "/public/"})
	router := newRouterWithConfig(nil, cfg)
	registerAssets(t, router, assets)

	for range 20 {
		rec := doAssetRequest(t, router, http.MethodGet, assets.URL("style.css"), nil)
		zhtest.AssertWith(t, rec).
			Status(http.StatusOK).
			Header("Content-Type", "text/css; charset=utf-8")

		rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
		zhtest.AssertWith(t, rec).
			Status(http.StatusOK).
			Header("Content-Type", "text/css; charset=utf-8")
	}
}

func TestAssetsFS_RootConflictPanics(t *testing.T) {
	assets := newTestAssets(t, map[string]string{
		"style.css": "body{}",
	}, AssetConfig{Prefix: "/"})
	router := NewRouter()
	router.StaticFS(fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("index")},
	}, "", StaticConfig{})
	routesBefore := len(router.Routes())

	zhtest.AssertPanicContains(t, func() {
		registerAssets(t, router, assets)
	}, "AssetsFS() conflicts with an existing GET / route")
	zhtest.AssertEqual(t, routesBefore, len(router.Routes()))
}

func TestAssetsFS_PanicsOnZeroValueAssets(t *testing.T) {
	router := NewRouter()
	register, ok := router.(AssetRegisterer)
	zhtest.AssertTrue(t, ok)

	var zero Assets
	zhtest.AssertPanicContains(t, func() {
		register.AssetsFS(&zero)
	}, "built by NewAssets")
}

func TestAssetsFS_SameSizeSameModTimeRewriteIsNotServedUnderOldHash(t *testing.T) {
	modTime := time.Unix(1700000000, 100)
	fsys := fstest.MapFS{
		"style.css": &fstest.MapFile{Data: []byte("AAAA"), ModTime: modTime},
	}
	assets, err := NewAssets(fsys, AssetConfig{Prefix: "/public/", HashLength: 10})
	zhtest.AssertNoError(t, err)
	router := newAssetRouter(t, assets)
	oldURL := assets.URL("style.css")

	rec := doAssetRequest(t, router, http.MethodGet, oldURL, nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusOK).
		Body("AAAA").
		Header("Cache-Control", assetImmutableCacheControl)

	fsys["style.css"] = &fstest.MapFile{Data: []byte("BBBB"), ModTime: modTime}

	rec = doAssetRequest(t, router, http.MethodGet, oldURL, nil)
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
	zhtest.AssertEqual(t, "assets-404:"+oldURL, rec.Body.String())

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusOK).
		Body("BBBB").
		Header("Cache-Control", assetRevalidateCacheControl)
}

func TestAssetsFS_ZeroModTimeETagChangesAfterSameSizeRewrite(t *testing.T) {
	fsys := fstest.MapFS{
		"style.css": &fstest.MapFile{Data: []byte("AAAA")},
	}
	assets, err := NewAssets(fsys, AssetConfig{Prefix: "/public/"})
	zhtest.AssertNoError(t, err)
	router := newAssetRouter(t, assets)

	rec := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("AAAA")
	etagBefore := rec.Header().Get("ETag")
	zhtest.AssertNotEmpty(t, etagBefore)

	fsys["style.css"] = &fstest.MapFile{Data: []byte("BBBB")}

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		"If-None-Match": etagBefore,
	})
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("BBBB")
	etagAfter := rec.Header().Get("ETag")
	zhtest.AssertNotEmpty(t, etagAfter)
	zhtest.AssertTrue(t, etagBefore != etagAfter)
}

func TestAssetsFS_HashedURLRejectsReplacedDirectory(t *testing.T) {
	fsys := fstest.MapFS{
		"style.css": &fstest.MapFile{Data: []byte("body{}")},
	}
	assets, err := NewAssets(fsys, AssetConfig{Prefix: "/public/", HashLength: 10})
	zhtest.AssertNoError(t, err)
	router := newAssetRouter(t, assets)
	oldURL := assets.URL("style.css")

	rec := doAssetRequest(t, router, http.MethodGet, oldURL, nil)
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("body{}")

	delete(fsys, "style.css")
	fsys["style.css/index.html"] = &fstest.MapFile{Data: []byte("<html>dir</html>")}

	rec = doAssetRequest(t, router, http.MethodGet, oldURL, nil)
	zhtest.AssertEqual(t, http.StatusNotFound, rec.Code)
	zhtest.AssertEqual(t, "assets-404:"+oldURL, rec.Body.String())
}

func TestAssetsFS_RootMountIntrospection(t *testing.T) {
	assets := newTestAssets(t, map[string]string{
		"style.css":  "body{}",
		"index.html": "root index",
	}, AssetConfig{Prefix: "/"})
	router := NewRouter()
	registerAssets(t, router, assets)

	hashURL := assets.URL("style.css")
	rec := doAssetRequest(t, router, http.MethodGet, hashURL, nil)
	zhtest.AssertWith(t, rec).
		Status(http.StatusOK).
		Body("body{}").
		Header("Cache-Control", assetImmutableCacheControl)

	rec = doAssetRequest(t, router, http.MethodGet, "/", nil)
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("root index")

	tests := []struct {
		target string
		want   string
	}{
		{"/", "/"},
		{hashURL, "/{path...}"},
	}
	for _, tc := range tests {
		pattern, ok := router.RoutePattern(httptest.NewRequest(http.MethodGet, tc.target, nil))
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, tc.want, pattern)

		pattern, ok = router.RoutePatternPath(http.MethodGet, tc.target)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, tc.want, pattern)
	}

	for _, pattern := range []string{"/", "/{path...}"} {
		handler, ok := router.RouteHandler(http.MethodGet, pattern)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertNotNil(t, handler)
	}

	var rootRoute, subtreeRoute bool
	for _, route := range router.Routes() {
		if route.Method != http.MethodGet || route.Implicit {
			continue
		}
		switch route.Pattern {
		case "/":
			rootRoute = true
		case "/{path...}":
			subtreeRoute = true
		}
	}
	zhtest.AssertTrue(t, rootRoute)
	zhtest.AssertTrue(t, subtreeRoute)
}
