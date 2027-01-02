package zerohttp

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/middleware/cache"
	"go.zerohttp.dev/zerohttp/v2/middleware/compress"
	"go.zerohttp.dev/zerohttp/v2/middleware/etag"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func decompressStaticGzip(t *testing.T, data []byte) string {
	t.Helper()
	reader, err := gzip.NewReader(bytes.NewReader(data))
	zhtest.AssertNoError(t, err)
	defer func() { _ = reader.Close() }()
	out, err := io.ReadAll(reader)
	zhtest.AssertNoError(t, err)
	return string(out)
}

func staticETagCompressionFixture() (fstest.MapFS, string) {
	content := strings.Repeat("body{color:red}\n", 16)
	return fstest.MapFS{
		"style.css": &fstest.MapFile{Data: []byte(content), ModTime: time.Unix(1700000000, 0)},
	}, content
}

func TestStaticETagCompression_RecommendedOrder(t *testing.T) {
	fsys, content := staticETagCompressionFixture()
	router := NewRouter(etag.New(), compress.New())
	router.FilesFS("/public/", fsys, "")

	identity := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	zhtest.AssertEqual(t, http.StatusOK, identity.Code)
	zhtest.AssertEqual(t, content, identity.Body.String())
	zhtest.AssertEqual(t, "", identity.Header().Get(httpx.HeaderContentEncoding))
	zhtest.AssertContains(t, identity.Header().Get(httpx.HeaderContentType), "text/css")
	zhtest.AssertContains(t, identity.Header().Get(httpx.HeaderVary), httpx.HeaderAcceptEncoding)
	identityTag := identity.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, identityTag)
	zhtest.AssertTrue(t, strings.HasPrefix(identityTag, `"`))

	gzipped := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
	})
	zhtest.AssertEqual(t, http.StatusOK, gzipped.Code)
	zhtest.AssertEqual(t, httpx.ContentEncodingGzip, gzipped.Header().Get(httpx.HeaderContentEncoding))
	zhtest.AssertEqual(t, content, decompressStaticGzip(t, gzipped.Body.Bytes()))
	zhtest.AssertContains(t, gzipped.Header().Get(httpx.HeaderVary), httpx.HeaderAcceptEncoding)
	gzipTag := gzipped.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, gzipTag)
	zhtest.AssertNotEqual(t, identityTag, gzipTag)
	zhtest.AssertTrue(t, strings.HasPrefix(gzipTag, `W/"`))

	// Matching gzip validator returns 304 with Vary.
	rec := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		httpx.HeaderIfNoneMatch:    gzipTag,
	})
	zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)
	zhtest.AssertEqual(t, 0, rec.Body.Len())
	zhtest.AssertEqual(t, gzipTag, rec.Header().Get(httpx.HeaderETag))
	zhtest.AssertContains(t, rec.Header().Get(httpx.HeaderVary), httpx.HeaderAcceptEncoding)
	zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderContentEncoding))

	// Identity validator does not match the gzip representation.
	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		httpx.HeaderIfNoneMatch:    identityTag,
	})
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, httpx.ContentEncodingGzip, rec.Header().Get(httpx.HeaderContentEncoding))
	zhtest.AssertEqual(t, content, decompressStaticGzip(t, rec.Body.Bytes()))
	zhtest.AssertEqual(t, gzipTag, rec.Header().Get(httpx.HeaderETag))

	// Gzip validator does not match the identity representation.
	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderIfNoneMatch: gzipTag,
	})
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderContentEncoding))
	zhtest.AssertEqual(t, content, rec.Body.String())
	zhtest.AssertEqual(t, identityTag, rec.Header().Get(httpx.HeaderETag))

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderIfNoneMatch: identityTag,
	})
	zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)
	zhtest.AssertEqual(t, 0, rec.Body.Len())
	zhtest.AssertEqual(t, identityTag, rec.Header().Get(httpx.HeaderETag))
	zhtest.AssertContains(t, rec.Header().Get(httpx.HeaderVary), httpx.HeaderAcceptEncoding)

	head := doAssetRequest(t, router, http.MethodHead, "/public/style.css", nil)
	zhtest.AssertEqual(t, http.StatusOK, head.Code)
	zhtest.AssertEqual(t, 0, head.Body.Len())
	zhtest.AssertEqual(t, identityTag, head.Header().Get(httpx.HeaderETag))

	headConditional := doAssetRequest(t, router, http.MethodHead, "/public/style.css", map[string]string{
		httpx.HeaderIfNoneMatch: identityTag,
	})
	zhtest.AssertEqual(t, http.StatusNotModified, headConditional.Code)
	zhtest.AssertEqual(t, 0, headConditional.Body.Len())
	zhtest.AssertEqual(t, identityTag, headConditional.Header().Get(httpx.HeaderETag))

	headGzip := doAssetRequest(t, router, http.MethodHead, "/public/style.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
	})
	zhtest.AssertEqual(t, http.StatusOK, headGzip.Code)
	zhtest.AssertEqual(t, 0, headGzip.Body.Len())
	zhtest.AssertContains(t, headGzip.Header().Get(httpx.HeaderVary), httpx.HeaderAcceptEncoding)
	zhtest.AssertEqual(t, gzipTag, headGzip.Header().Get(httpx.HeaderETag))

	headGzipConditional := doAssetRequest(t, router, http.MethodHead, "/public/style.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		httpx.HeaderIfNoneMatch:    gzipTag,
	})
	zhtest.AssertEqual(t, http.StatusNotModified, headGzipConditional.Code)
	zhtest.AssertEqual(t, 0, headGzipConditional.Body.Len())
	zhtest.AssertEqual(t, gzipTag, headGzipConditional.Header().Get(httpx.HeaderETag))

	// Range responses stay identity, uncompressed, and keep range metadata.
	ranged := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		httpx.HeaderRange:          "bytes=0-9",
	})
	zhtest.AssertEqual(t, http.StatusPartialContent, ranged.Code)
	zhtest.AssertEqual(t, content[:10], ranged.Body.String())
	zhtest.AssertEqual(t, "", ranged.Header().Get(httpx.HeaderContentEncoding))
	zhtest.AssertEqual(t, "bytes 0-9/"+strconv.Itoa(len(content)), ranged.Header().Get(httpx.HeaderContentRange))
	rangeTag := ranged.Header().Get(httpx.HeaderETag)
	zhtest.AssertEqual(t, identityTag, rangeTag)

	// If-Range with the identity validator serves the requested range.
	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		httpx.HeaderRange:          "bytes=10-19",
		httpx.HeaderIfRange:        rangeTag,
	})
	zhtest.AssertEqual(t, http.StatusPartialContent, rec.Code)
	zhtest.AssertEqual(t, content[10:20], rec.Body.String())
	zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderContentEncoding))
	zhtest.AssertEqual(t, identityTag, rec.Header().Get(httpx.HeaderETag))

	// The gzip validator does not authorize an identity range.
	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		httpx.HeaderRange:          "bytes=10-19",
		httpx.HeaderIfRange:        gzipTag,
	})
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, content, rec.Body.String())
	zhtest.AssertEqual(t, identityTag, rec.Header().Get(httpx.HeaderETag))
}

func TestStaticWithoutETagMiddleware(t *testing.T) {
	fsys, content := staticETagCompressionFixture()
	router := NewRouter()
	router.FilesFS("/public/", fsys, "")

	full := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	zhtest.AssertEqual(t, http.StatusOK, full.Code)
	zhtest.AssertEqual(t, content, full.Body.String())
	tag := full.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, tag)
	zhtest.AssertTrue(t, strings.HasPrefix(tag, `"`))

	rec := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderIfNoneMatch: tag,
	})
	zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)
	zhtest.AssertEqual(t, 0, rec.Body.Len())

	head := doAssetRequest(t, router, http.MethodHead, "/public/style.css", nil)
	zhtest.AssertEqual(t, http.StatusOK, head.Code)
	zhtest.AssertEqual(t, 0, head.Body.Len())
	zhtest.AssertEqual(t, tag, head.Header().Get(httpx.HeaderETag))

	ranged := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderRange: "bytes=0-9",
	})
	zhtest.AssertEqual(t, http.StatusPartialContent, ranged.Code)
	zhtest.AssertEqual(t, content[:10], ranged.Body.String())
	zhtest.AssertEqual(t, tag, ranged.Header().Get(httpx.HeaderETag))

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderRange:   "bytes=10-19",
		httpx.HeaderIfRange: tag,
	})
	zhtest.AssertEqual(t, http.StatusPartialContent, rec.Code)
	zhtest.AssertEqual(t, content[10:20], rec.Body.String())

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderRange:   "bytes=10-19",
		httpx.HeaderIfRange: `"other"`,
	})
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, content, rec.Body.String())
}

func TestStaticCompressionOnlyRangeStaysIdentity(t *testing.T) {
	fsys, content := staticETagCompressionFixture()
	router := NewRouter(compress.New())
	router.FilesFS("/public/", fsys, "")

	rec := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		httpx.HeaderRange:          "bytes=0-9",
	})
	zhtest.AssertEqual(t, http.StatusPartialContent, rec.Code)
	zhtest.AssertEqual(t, content[:10], rec.Body.String())
	zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderContentEncoding))
	zhtest.AssertEqual(t, "bytes 0-9/"+strconv.Itoa(len(content)), rec.Header().Get(httpx.HeaderContentRange))
}

func TestStaticETagCompression_DateConditionals(t *testing.T) {
	fsys, content := staticETagCompressionFixture()
	router := NewRouter(etag.New(), compress.New())
	router.FilesFS("/public/", fsys, "")

	modTime := time.Unix(1700000000, 0).UTC()
	staleTime := modTime.Add(-time.Hour).Format(http.TimeFormat)
	currentTime := modTime.Format(http.TimeFormat)
	futureTime := modTime.Add(time.Hour).Format(http.TimeFormat)

	rec := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderIfModifiedSince: currentTime,
	})
	zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)
	zhtest.AssertEqual(t, 0, rec.Body.Len())
	zhtest.AssertContains(t, rec.Header().Get(httpx.HeaderVary), httpx.HeaderAcceptEncoding)
	zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderContentType))

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderIfModifiedSince: staleTime,
	})
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, content, rec.Body.String())

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderIfModifiedSince: futureTime,
	})
	zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderIfNoneMatch:     `"stale"`,
		httpx.HeaderIfModifiedSince: futureTime,
	})
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, content, rec.Body.String())

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderIfUnmodifiedSince: staleTime,
	})
	zhtest.AssertEqual(t, http.StatusPreconditionFailed, rec.Code)
	zhtest.AssertEqual(t, 0, rec.Body.Len())

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderIfUnmodifiedSince: currentTime,
	})
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, content, rec.Body.String())

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderIfMatch:           `"current"`,
		httpx.HeaderIfUnmodifiedSince: staleTime,
	})
	zhtest.AssertEqual(t, http.StatusPreconditionFailed, rec.Code)

	full := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	tag := full.Header().Get(httpx.HeaderETag)
	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderIfMatch:           tag,
		httpx.HeaderIfUnmodifiedSince: staleTime,
	})
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, content, rec.Body.String())
}

func TestStaticETagMiddleware_FallbackToFileValidator(t *testing.T) {
	fsys, content := staticETagCompressionFixture()
	emptyFS := fstest.MapFS{
		"empty.css": &fstest.MapFile{Data: nil, ModTime: time.Unix(1700000000, 0)},
	}

	standalone := NewRouter()
	standalone.FilesFS("/public/", fsys, "")
	fileTag := doAssetRequest(t, standalone, http.MethodGet, "/public/style.css", nil).Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, fileTag)

	emptyStandalone := NewRouter()
	emptyStandalone.FilesFS("/public/", emptyFS, "")
	emptyTag := doAssetRequest(t, emptyStandalone, http.MethodGet, "/public/empty.css", nil).Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, emptyTag)

	modTime := time.Unix(1700000000, 0).UTC().Format(http.TimeFormat)

	tests := []struct {
		name   string
		router Router
		target string
		body   string
		tag    string
	}{
		{
			name: "skip content type",
			router: func() Router {
				r := NewRouter(etag.New(etag.Config{SkipContentTypes: map[string]struct{}{"text/css": {}}}))
				r.FilesFS("/public/", fsys, "")
				return r
			}(),
			target: "/public/style.css",
			body:   content,
			tag:    fileTag,
		},
		{
			name: "max buffer size",
			router: func() Router {
				r := NewRouter(etag.New(etag.Config{MaxBufferSize: new(int64(16))}))
				r.FilesFS("/public/", fsys, "")
				return r
			}(),
			target: "/public/style.css",
			body:   content,
			tag:    fileTag,
		},
		{
			name: "skip status code",
			router: func() Router {
				r := NewRouter(etag.New(etag.Config{SkipStatusCodes: map[int]struct{}{http.StatusOK: {}}}))
				r.FilesFS("/public/", fsys, "")
				return r
			}(),
			target: "/public/style.css",
			body:   content,
			tag:    fileTag,
		},
		{
			name: "empty file",
			router: func() Router {
				r := NewRouter(etag.New())
				r.FilesFS("/public/", emptyFS, "")
				return r
			}(),
			target: "/public/empty.css",
			body:   "",
			tag:    emptyTag,
		},
		{
			name: "no-store",
			router: func() Router {
				r := newRouterWithConfig(slog.Default(), Config{
					StaticCacheControl: func(string, bool) string { return httpx.CacheControlNoStore },
				}, etag.New())
				r.FilesFS("/public/", fsys, "")
				return r
			}(),
			target: "/public/style.css",
			body:   content,
			tag:    fileTag,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			full := doAssetRequest(t, tt.router, http.MethodGet, tt.target, nil)
			zhtest.AssertEqual(t, http.StatusOK, full.Code)
			zhtest.AssertEqual(t, tt.body, full.Body.String())
			zhtest.AssertEqual(t, tt.tag, full.Header().Get(httpx.HeaderETag))

			rec := doAssetRequest(t, tt.router, http.MethodGet, tt.target, map[string]string{
				httpx.HeaderIfNoneMatch: tt.tag,
			})
			zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)
			zhtest.AssertEqual(t, 0, rec.Body.Len())

			rec = doAssetRequest(t, tt.router, http.MethodGet, tt.target, map[string]string{
				httpx.HeaderIfModifiedSince: modTime,
			})
			zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)

			rec = doAssetRequest(t, tt.router, http.MethodGet, tt.target, map[string]string{
				httpx.HeaderIfModifiedSince: time.Unix(1699990000, 0).UTC().Format(http.TimeFormat),
			})
			zhtest.AssertEqual(t, http.StatusOK, rec.Code)
			zhtest.AssertEqual(t, tt.body, rec.Body.String())
		})
	}
}

func TestStaticETagCompression_FallbackPreservesFileValidator(t *testing.T) {
	fsys, content := staticETagCompressionFixture()

	standalone := NewRouter()
	standalone.FilesFS("/public/", fsys, "")
	fileTag := doAssetRequest(t, standalone, http.MethodGet, "/public/style.css", nil).Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, fileTag)

	router := NewRouter(
		etag.New(etag.Config{SkipContentTypes: map[string]struct{}{"text/css": {}}}),
		compress.New(),
	)
	router.FilesFS("/public/", fsys, "")

	weakTag := "W/" + fileTag
	identity := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	zhtest.AssertEqual(t, http.StatusOK, identity.Code)
	zhtest.AssertEqual(t, content, identity.Body.String())
	zhtest.AssertEqual(t, weakTag, identity.Header().Get(httpx.HeaderETag))

	rec := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
	})
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, httpx.ContentEncodingGzip, rec.Header().Get(httpx.HeaderContentEncoding))
	zhtest.AssertEqual(t, content, decompressStaticGzip(t, rec.Body.Bytes()))
	gzipTag := rec.Header().Get(httpx.HeaderETag)
	zhtest.AssertTrue(t, strings.HasPrefix(gzipTag, `W/"`))
	zhtest.AssertNotEqual(t, weakTag, gzipTag)

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		httpx.HeaderIfNoneMatch:    gzipTag,
	})
	zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		httpx.HeaderIfNoneMatch:    weakTag,
	})
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestStaticETagCompression_OuterCompressionKeepsVaryOn304(t *testing.T) {
	fsys, content := staticETagCompressionFixture()
	router := NewRouter(compress.New(), etag.New())
	router.FilesFS("/public/", fsys, "")

	full := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	zhtest.AssertEqual(t, http.StatusOK, full.Code)
	zhtest.AssertEqual(t, content, full.Body.String())
	tag := full.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, tag)

	rec := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderIfNoneMatch: tag,
	})
	zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)
	zhtest.AssertEqual(t, 0, rec.Body.Len())
	zhtest.AssertContains(t, rec.Header().Get(httpx.HeaderVary), httpx.HeaderAcceptEncoding)
	zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderContentType))
}

func TestStaticCompressionOnly_304KeepsVary(t *testing.T) {
	fsys, _ := staticETagCompressionFixture()
	router := NewRouter(compress.New())
	router.FilesFS("/public/", fsys, "")

	full := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	tag := full.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, tag)

	rec := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderIfNoneMatch: tag,
	})
	zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)
	zhtest.AssertEqual(t, 0, rec.Body.Len())
	zhtest.AssertContains(t, rec.Header().Get(httpx.HeaderVary), httpx.HeaderAcceptEncoding)
	zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderContentType))
}

func TestStaticETagCompression_Fallback304KeepsVary(t *testing.T) {
	fsys, _ := staticETagCompressionFixture()
	tests := []struct {
		name string
		mw   []MiddlewareFunc
	}{
		{
			name: "etag outer",
			mw:   []MiddlewareFunc{etag.New(etag.Config{MaxBufferSize: new(int64(16))}), compress.New()},
		},
		{
			name: "compress outer",
			mw:   []MiddlewareFunc{compress.New(), etag.New(etag.Config{MaxBufferSize: new(int64(16))})},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := NewRouter(tt.mw...)
			router.FilesFS("/public/", fsys, "")

			full := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
			tag := full.Header().Get(httpx.HeaderETag)
			zhtest.AssertNotEmpty(t, tag)

			rec := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
				httpx.HeaderIfNoneMatch: tag,
			})
			zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)
			zhtest.AssertContains(t, rec.Header().Get(httpx.HeaderVary), httpx.HeaderAcceptEncoding)
			zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderContentType))
		})
	}
}

func TestStaticPrecomputedValidator(t *testing.T) {
	fsys, content := staticETagCompressionFixture()
	precomputedTag := `"precomputed-v1"`

	validator := etag.Config{
		Validator: func(*http.Request) (string, bool) { return precomputedTag, true },
	}
	router := NewRouter(etag.New(validator), compress.New())
	router.FilesFS("/public/", fsys, "")

	full := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	zhtest.AssertEqual(t, http.StatusOK, full.Code)
	zhtest.AssertEqual(t, precomputedTag, full.Header().Get(httpx.HeaderETag))

	rec := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderIfNoneMatch: precomputedTag,
	})
	zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)
	zhtest.AssertEqual(t, precomputedTag, rec.Header().Get(httpx.HeaderETag))

	ranged := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderRange: "bytes=0-9",
	})
	zhtest.AssertEqual(t, http.StatusPartialContent, ranged.Code)
	zhtest.AssertEqual(t, content[:10], ranged.Body.String())
	zhtest.AssertEqual(t, precomputedTag, ranged.Header().Get(httpx.HeaderETag))

	gzipped := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
	})
	zhtest.AssertEqual(t, http.StatusOK, gzipped.Code)
	zhtest.AssertEqual(t, httpx.ContentEncodingGzip, gzipped.Header().Get(httpx.HeaderContentEncoding))
	zhtest.AssertEqual(t, content, decompressStaticGzip(t, gzipped.Body.Bytes()))
	zhtest.AssertEqual(t, precomputedTag, gzipped.Header().Get(httpx.HeaderETag))

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderIfModifiedSince: time.Unix(1700000000, 0).UTC().Format(http.TimeFormat),
	})
	zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)

	// A precomputed 304 answered before the handler relies on Config.Vary for
	// representation-selecting request headers.
	varyRouter := NewRouter(etag.New(etag.Config{
		Validator: func(*http.Request) (string, bool) { return precomputedTag, true },
		Vary:      []string{httpx.HeaderAcceptEncoding},
	}), compress.New())
	varyRouter.FilesFS("/public/", fsys, "")
	rec = doAssetRequest(t, varyRouter, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		httpx.HeaderIfNoneMatch:    precomputedTag,
	})
	zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)
	zhtest.AssertEqual(t, precomputedTag, rec.Header().Get(httpx.HeaderETag))
	zhtest.AssertContains(t, rec.Header().Get(httpx.HeaderVary), httpx.HeaderAcceptEncoding)
}

func TestETagCompression_RangeStaysIdentity(t *testing.T) {
	router := NewRouter(etag.New(), compress.New())
	router.GET("/data", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "text/plain")
		_, _ = w.Write([]byte("0123456789"))
	}))

	rec := doAssetRequest(t, router, http.MethodGet, "/data", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		httpx.HeaderRange:          "bytes=0-4",
	})
	zhtest.AssertEqual(t, http.StatusPartialContent, rec.Code)
	zhtest.AssertEqual(t, "01234", rec.Body.String())
	zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderContentEncoding))
	zhtest.AssertEqual(t, "bytes 0-4/10", rec.Header().Get(httpx.HeaderContentRange))
	zhtest.AssertNotEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETagCompression_HandlerETagPreservedWhenOuterSkips(t *testing.T) {
	tests := []struct {
		name string
		cfg  etag.Config
	}{
		{
			name: "max buffer size",
			cfg:  etag.Config{MaxBufferSize: new(int64(4))},
		},
		{
			name: "skip content type",
			cfg:  etag.Config{SkipContentTypes: map[string]struct{}{"text/css": {}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := NewRouter(etag.New(tt.cfg), compress.New())
			router.GET("/data", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(httpx.HeaderContentType, "text/css")
				w.Header().Set(httpx.HeaderETag, `"handler"`)
				_, _ = w.Write([]byte(strings.Repeat("body{}\n", 16)))
			}))

			rec := doAssetRequest(t, router, http.MethodGet, "/data", map[string]string{
				httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
			})
			zhtest.AssertEqual(t, http.StatusOK, rec.Code)
			zhtest.AssertEqual(t, `"handler"`, rec.Header().Get(httpx.HeaderETag))
		})
	}
}

func TestStaticETagCompression_WeakValidators(t *testing.T) {
	fsys, content := staticETagCompressionFixture()
	router := NewRouter(etag.New(etag.Config{Weak: new(true)}), compress.New())
	router.FilesFS("/public/", fsys, "")

	full := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	tag := full.Header().Get(httpx.HeaderETag)
	zhtest.AssertTrue(t, strings.HasPrefix(tag, `W/"`))

	head := doAssetRequest(t, router, http.MethodHead, "/public/style.css", nil)
	zhtest.AssertEqual(t, tag, head.Header().Get(httpx.HeaderETag))

	ranged := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderRange: "bytes=0-9",
	})
	zhtest.AssertEqual(t, http.StatusPartialContent, ranged.Code)
	zhtest.AssertEqual(t, content[:10], ranged.Body.String())
	zhtest.AssertEqual(t, tag, ranged.Header().Get(httpx.HeaderETag))

	rec := doAssetRequest(t, router, http.MethodHead, "/public/style.css", map[string]string{
		httpx.HeaderIfNoneMatch: tag,
	})
	zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)
}

func TestETag_RangeDoesNotSliceEncodedResponse(t *testing.T) {
	var encoded bytes.Buffer
	zw := gzip.NewWriter(&encoded)
	_, err := zw.Write([]byte("0123456789"))
	zhtest.AssertNoError(t, err)
	zhtest.AssertNoError(t, zw.Close())
	encodedBytes := encoded.Bytes()

	handler := etag.New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "text/plain")
		w.Header().Set(httpx.HeaderContentEncoding, httpx.ContentEncodingGzip)
		_, _ = w.Write(encodedBytes)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderRange, "bytes=0-4")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, httpx.ContentEncodingGzip, rec.Header().Get(httpx.HeaderContentEncoding))
	zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderContentRange))
	zhtest.AssertEqual(t, string(encodedBytes), rec.Body.String())
}

func TestStaticETagCompression_NearMaxBufferKeepsValidator(t *testing.T) {
	content := strings.Repeat("0123456789abcdef", 64) // 1024 bytes
	fsys := fstest.MapFS{
		"data.txt": &fstest.MapFile{Data: []byte(content), ModTime: time.Unix(1700000000, 0)},
	}
	router := NewRouter(etag.New(etag.Config{MaxBufferSize: new(int64(1024))}), compress.New())
	router.FilesFS("/public/", fsys, "")

	identity := doAssetRequest(t, router, http.MethodGet, "/public/data.txt", nil)
	zhtest.AssertEqual(t, http.StatusOK, identity.Code)
	zhtest.AssertEqual(t, content, identity.Body.String())
	identityTag := identity.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, identityTag)
	zhtest.AssertTrue(t, strings.HasPrefix(identityTag, `"`))

	gzipped := doAssetRequest(t, router, http.MethodGet, "/public/data.txt", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
	})
	zhtest.AssertEqual(t, http.StatusOK, gzipped.Code)
	zhtest.AssertEqual(t, httpx.ContentEncodingGzip, gzipped.Header().Get(httpx.HeaderContentEncoding))
	zhtest.AssertEqual(t, content, decompressStaticGzip(t, gzipped.Body.Bytes()))
	gzipTag := gzipped.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, gzipTag)
	zhtest.AssertNotEqual(t, identityTag, gzipTag)

	rec := doAssetRequest(t, router, http.MethodGet, "/public/data.txt", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		httpx.HeaderIfNoneMatch:    gzipTag,
	})
	zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)
	zhtest.AssertEqual(t, gzipTag, rec.Header().Get(httpx.HeaderETag))
}

func TestStaticETagCompression_CacheInner(t *testing.T) {
	fsys, content := staticETagCompressionFixture()
	router := NewRouter(etag.New(), compress.New(), cache.New())
	router.FilesFS("/public/", fsys, "")

	standalone := NewRouter()
	standalone.FilesFS("/public/", fsys, "")
	fileTag := doAssetRequest(t, standalone, http.MethodGet, "/public/style.css", nil).Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, fileTag)

	for range 2 {
		identity := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
		zhtest.AssertEqual(t, http.StatusOK, identity.Code)
		zhtest.AssertEqual(t, content, identity.Body.String())
		zhtest.AssertEqual(t, fileTag, identity.Header().Get(httpx.HeaderETag))

		gzipped := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
			httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		})
		zhtest.AssertEqual(t, http.StatusOK, gzipped.Code)
		zhtest.AssertEqual(t, httpx.ContentEncodingGzip, gzipped.Header().Get(httpx.HeaderContentEncoding))
		zhtest.AssertEqual(t, content, decompressStaticGzip(t, gzipped.Body.Bytes()))
		gzipTag := gzipped.Header().Get(httpx.HeaderETag)
		zhtest.AssertNotEmpty(t, gzipTag)
		zhtest.AssertNotEqual(t, fileTag, gzipTag)

		// Cross-coding validators must not produce a 304.
		rec := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
			httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
			httpx.HeaderIfNoneMatch:    fileTag,
		})
		zhtest.AssertEqual(t, http.StatusOK, rec.Code)
		zhtest.AssertEqual(t, content, decompressStaticGzip(t, rec.Body.Bytes()))
		zhtest.AssertEqual(t, gzipTag, rec.Header().Get(httpx.HeaderETag))

		rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
			httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
			httpx.HeaderIfNoneMatch:    gzipTag,
		})
		zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)
		zhtest.AssertEqual(t, gzipTag, rec.Header().Get(httpx.HeaderETag))
		zhtest.AssertContains(t, strings.Join(rec.Header().Values(httpx.HeaderVary), ","), httpx.HeaderAcceptEncoding)

		ranged := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
			httpx.HeaderRange: "bytes=0-9",
		})
		zhtest.AssertEqual(t, http.StatusPartialContent, ranged.Code)
		zhtest.AssertEqual(t, content[:10], ranged.Body.String())
		zhtest.AssertEqual(t, fileTag, ranged.Header().Get(httpx.HeaderETag))
	}
}

func TestStaticCache_InternalValidatorMarkerNotExposed(t *testing.T) {
	fsys, content := staticETagCompressionFixture()
	router := NewRouter(
		etag.New(etag.Config{
			ExcludedFunc: func(r *http.Request) bool { return r.Header.Get("X-Skip-Etag") != "" },
		}),
		cache.New(),
	)
	router.FilesFS("/public/", fsys, "")

	first := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	zhtest.AssertEqual(t, http.StatusOK, first.Code)
	zhtest.AssertEqual(t, content, first.Body.String())
	zhtest.AssertEqual(t, "", first.Header().Get("X-Zerohttp-Static-Validator"))

	second := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		"X-Skip-Etag": "1",
	})
	zhtest.AssertEqual(t, http.StatusOK, second.Code)
	zhtest.AssertEqual(t, content, second.Body.String())
	zhtest.AssertEqual(t, "", second.Header().Get("X-Zerohttp-Static-Validator"))
}

func TestStaticPreconditionFailed_StaysBodylessWithCompression(t *testing.T) {
	fsys, _ := staticETagCompressionFixture()
	tests := []struct {
		name   string
		mw     []MiddlewareFunc
		header map[string]string
	}{
		{
			name: "standalone",
			mw:   []MiddlewareFunc{compress.New()},
		},
		{
			name: "fallback",
			mw: []MiddlewareFunc{
				etag.New(etag.Config{MaxBufferSize: new(int64(16))}),
				compress.New(),
			},
		},
		{
			name: "range",
			mw:   []MiddlewareFunc{compress.New()},
			header: map[string]string{
				httpx.HeaderRange: "bytes=0-9",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := NewRouter(tt.mw...)
			router.FilesFS("/public/", fsys, "")

			headers := map[string]string{
				httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
				httpx.HeaderIfMatch:        `"stale"`,
			}
			for k, v := range tt.header {
				headers[k] = v
			}
			rec := doAssetRequest(t, router, http.MethodGet, "/public/style.css", headers)
			zhtest.AssertEqual(t, http.StatusPreconditionFailed, rec.Code)
			zhtest.AssertEqual(t, 0, rec.Body.Len())
			zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderContentEncoding))
		})
	}

	t.Run("precomputed date", func(t *testing.T) {
		router := NewRouter(
			etag.New(etag.Config{
				Validator: func(*http.Request) (string, bool) { return `"pre"`, true },
			}),
			compress.New(),
		)
		router.FilesFS("/public/", fsys, "")
		rec := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
			httpx.HeaderAcceptEncoding:    httpx.ContentEncodingGzip,
			httpx.HeaderIfUnmodifiedSince: time.Unix(1699990000, 0).UTC().Format(http.TimeFormat),
		})
		zhtest.AssertEqual(t, http.StatusPreconditionFailed, rec.Code)
		zhtest.AssertEqual(t, 0, rec.Body.Len())
		zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderContentEncoding))
	})
}

func TestStaticETagPrecomputed_DatePrecedence(t *testing.T) {
	fsys, _ := staticETagCompressionFixture()
	precomputedTag := `"precomputed-v1"`
	router := NewRouter(etag.New(etag.Config{
		Validator: func(*http.Request) (string, bool) { return precomputedTag, true },
	}))
	router.FilesFS("/public/", fsys, "")

	modTime := time.Unix(1700000000, 0).UTC()
	rec := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderIfNoneMatch:       precomputedTag,
		httpx.HeaderIfUnmodifiedSince: modTime.Add(-time.Hour).Format(http.TimeFormat),
	})
	zhtest.AssertEqual(t, http.StatusPreconditionFailed, rec.Code)

	rec = doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderIfNoneMatch:       precomputedTag,
		httpx.HeaderIfUnmodifiedSince: modTime.Format(http.TimeFormat),
	})
	zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)
}

func TestStaticContentType_ExplicitEmptySuppressesDetection(t *testing.T) {
	fsys, _ := staticETagCompressionFixture()
	tests := []struct {
		name string
		mw   MiddlewareFunc
	}{
		{
			name: "nil slice",
			mw: func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header()["Content-Type"] = nil
					next.ServeHTTP(w, r)
				})
			},
		},
		{
			name: "empty value",
			mw: func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set(httpx.HeaderContentType, "")
					next.ServeHTTP(w, r)
				})
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := NewRouter(tt.mw)
			router.FilesFS("/public/", fsys, "")

			rec := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
			zhtest.AssertEqual(t, http.StatusOK, rec.Code)
			zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderContentType))
		})
	}
}

type readCountingFS struct {
	fs.FS
	bytes *atomic.Int64
}

func (f readCountingFS) Open(name string) (fs.File, error) {
	file, err := f.FS.Open(name)
	if err != nil {
		return nil, err
	}
	return readCountingFile{File: file, bytes: f.bytes, seeker: file.(io.Seeker)}, nil
}

type readCountingFile struct {
	fs.File
	bytes  *atomic.Int64
	seeker io.Seeker
}

func (f readCountingFile) Read(p []byte) (int, error) {
	n, err := f.File.Read(p)
	f.bytes.Add(int64(n))
	return n, err
}

func (f readCountingFile) Seek(offset int64, whence int) (int64, error) {
	return f.seeker.Seek(offset, whence)
}

func TestStaticETagPrecondition_StopsBodyRead(t *testing.T) {
	content := strings.Repeat("body{color:red}\n", 64*1024)
	reads := &atomic.Int64{}
	fsys := readCountingFS{
		FS: fstest.MapFS{
			"large.css": &fstest.MapFile{Data: []byte(content), ModTime: time.Unix(1700000000, 0)},
		},
		bytes: reads,
	}
	router := NewRouter(etag.New(), compress.New())
	router.FilesFS("/public/", fsys, "")

	full := doAssetRequest(t, router, http.MethodGet, "/public/large.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
	})
	tag := full.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, tag)

	reads.Store(0)
	rec := doAssetRequest(t, router, http.MethodGet, "/public/large.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		httpx.HeaderIfNoneMatch:    tag,
	})
	zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)
	zhtest.AssertTrue(t, reads.Load() < int64(len(content)))

	reads.Store(0)
	rec = doAssetRequest(t, router, http.MethodGet, "/public/large.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		httpx.HeaderIfMatch:        `"stale"`,
	})
	zhtest.AssertEqual(t, http.StatusPreconditionFailed, rec.Code)
	zhtest.AssertTrue(t, reads.Load() < int64(len(content)))
}

func TestStaticCache_RevalidationConditions(t *testing.T) {
	fsys, content := staticETagCompressionFixture()
	now := time.Unix(1700000000, 0)
	reads := &atomic.Int64{}
	counting := readCountingFS{FS: fsys, bytes: reads}
	router := newRouterWithConfig(slog.Default(), Config{
		StaticCacheControl: func(string, bool) string { return "public, max-age=1" },
	}, etag.New(), compress.New(), cache.New(cache.Config{
		Now: func() time.Time { return now },
	}))
	router.FilesFS("/public/", counting, "")

	first := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	zhtest.AssertEqual(t, http.StatusOK, first.Code)
	zhtest.AssertEqual(t, content, first.Body.String())
	tag := first.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, tag)

	now = now.Add(2 * time.Second)
	reads.Store(0)
	revalidated := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	zhtest.AssertEqual(t, http.StatusOK, revalidated.Code)
	zhtest.AssertEqual(t, content, revalidated.Body.String())
	zhtest.AssertEqual(t, int64(0), reads.Load())

	now = now.Add(2 * time.Second)
	matched := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderIfMatch: tag,
	})
	zhtest.AssertEqual(t, http.StatusOK, matched.Code)
	zhtest.AssertEqual(t, content, matched.Body.String())

	// Duplicate date conditionals are ignored on cache hits.
	req := httptest.NewRequest(http.MethodGet, "/public/style.css", nil)
	modTime := time.Unix(1700000000, 0).UTC().Format(http.TimeFormat)
	req.Header.Add(httpx.HeaderIfModifiedSince, modTime)
	req.Header.Add(httpx.HeaderIfModifiedSince, modTime)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
}

func TestStaticETagPrecomputed_CacheHit(t *testing.T) {
	fsys, content := staticETagCompressionFixture()
	precomputedTag := `"precomputed-v1"`
	validator := func(r *http.Request) (string, bool) {
		if r.Header.Get("X-Precomputed") != "" {
			return precomputedTag, true
		}
		return precomputedTag, false
	}
	router := NewRouter(etag.New(etag.Config{Validator: validator}), cache.New())
	router.FilesFS("/public/", fsys, "")

	first := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	zhtest.AssertEqual(t, http.StatusOK, first.Code)
	zhtest.AssertEqual(t, content, first.Body.String())

	hit := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		"X-Precomputed": "1",
	})
	zhtest.AssertEqual(t, http.StatusOK, hit.Code)
	zhtest.AssertEqual(t, precomputedTag, hit.Header().Get(httpx.HeaderETag))
	zhtest.AssertEqual(t, content, hit.Body.String())

	matched := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		"X-Precomputed":     "1",
		httpx.HeaderIfMatch: precomputedTag,
	})
	zhtest.AssertEqual(t, http.StatusOK, matched.Code)
	zhtest.AssertEqual(t, precomputedTag, matched.Header().Get(httpx.HeaderETag))

	modTime := time.Unix(1700000000, 0).UTC()
	stale := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		"X-Precomputed":               "1",
		httpx.HeaderIfUnmodifiedSince: modTime.Add(-time.Hour).Format(http.TimeFormat),
	})
	zhtest.AssertEqual(t, http.StatusPreconditionFailed, stale.Code)

	notModified := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		"X-Precomputed":               "1",
		httpx.HeaderIfNoneMatch:       precomputedTag,
		httpx.HeaderIfUnmodifiedSince: modTime.Format(http.TimeFormat),
	})
	zhtest.AssertEqual(t, http.StatusNotModified, notModified.Code)
	zhtest.AssertEqual(t, precomputedTag, notModified.Header().Get(httpx.HeaderETag))
}

func TestStaticETagCompression_WeakEncodedValidators(t *testing.T) {
	fsys, content := staticETagCompressionFixture()

	t.Run("compression only", func(t *testing.T) {
		router := NewRouter(compress.New())
		router.FilesFS("/public/", fsys, "")

		identity := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
		identityTag := identity.Header().Get(httpx.HeaderETag)
		zhtest.AssertTrue(t, strings.HasPrefix(identityTag, `W/"`))

		gzipped := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
			httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		})
		gzipTag := gzipped.Header().Get(httpx.HeaderETag)
		zhtest.AssertTrue(t, strings.HasPrefix(gzipTag, `W/"`))
		zhtest.AssertNotEqual(t, identityTag, gzipTag)
		zhtest.AssertEqual(t, content, decompressStaticGzip(t, gzipped.Body.Bytes()))

		conditional := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
			httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
			httpx.HeaderIfNoneMatch:    gzipTag,
		})
		zhtest.AssertEqual(t, http.StatusNotModified, conditional.Code)

		ranged := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
			httpx.HeaderRange: "bytes=0-9",
		})
		zhtest.AssertEqual(t, http.StatusPartialContent, ranged.Code)
		zhtest.AssertTrue(t, strings.HasPrefix(ranged.Header().Get(httpx.HeaderETag), `"`))
	})

	t.Run("compression outer", func(t *testing.T) {
		router := NewRouter(compress.New(), etag.New())
		router.FilesFS("/public/", fsys, "")

		identity := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
		gzipped := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
			httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		})
		zhtest.AssertEqual(t, http.StatusOK, gzipped.Code)
		zhtest.AssertEqual(t, httpx.ContentEncodingGzip, gzipped.Header().Get(httpx.HeaderContentEncoding))
		zhtest.AssertEqual(t, content, decompressStaticGzip(t, gzipped.Body.Bytes()))
		zhtest.AssertTrue(t, strings.HasPrefix(gzipped.Header().Get(httpx.HeaderETag), `W/"`))
		zhtest.AssertEqual(t, identity.Header().Get(httpx.HeaderETag), gzipped.Header().Get(httpx.HeaderETag))
	})

	t.Run("cache hit bypassing etag", func(t *testing.T) {
		router := NewRouter(
			etag.New(etag.Config{
				ExcludedFunc: func(r *http.Request) bool { return r.Header.Get("X-Skip-Etag") != "" },
			}),
			compress.New(),
			cache.New(),
		)
		router.FilesFS("/public/", fsys, "")

		headers := map[string]string{httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip}
		miss := doAssetRequest(t, router, http.MethodGet, "/public/style.css", headers)
		zhtest.AssertEqual(t, http.StatusOK, miss.Code)

		bypass := map[string]string{
			httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
			"X-Skip-Etag":              "1",
		}
		hit := doAssetRequest(t, router, http.MethodGet, "/public/style.css", bypass)
		zhtest.AssertEqual(t, http.StatusOK, hit.Code)
		zhtest.AssertEqual(t, httpx.ContentEncodingGzip, hit.Header().Get(httpx.HeaderContentEncoding))
		zhtest.AssertEqual(t, content, decompressStaticGzip(t, hit.Body.Bytes()))
		zhtest.AssertTrue(t, strings.HasPrefix(hit.Header().Get(httpx.HeaderETag), `W/"`))
	})
}

func TestStaticCache_RealValidatorHeaderPreserved(t *testing.T) {
	router := NewRouter(etag.New(), cache.New())
	router.GET("/plain", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Zerohttp-Static-Validator", `"real"`)
		w.Header().Set(httpx.HeaderETag, `"real-tag"`)
		w.Header().Set(httpx.HeaderContentType, "text/plain")
		_, _ = w.Write([]byte("hello"))
	}))

	for range 2 {
		rec := doAssetRequest(t, router, http.MethodGet, "/plain", nil)
		zhtest.AssertEqual(t, http.StatusOK, rec.Code)
		zhtest.AssertEqual(t, "hello", rec.Body.String())
		zhtest.AssertEqual(t, `"real"`, rec.Header().Get("X-Zerohttp-Static-Validator"))
		zhtest.AssertEqual(t, `"real-tag"`, rec.Header().Get(httpx.HeaderETag))
	}
}

func TestStaticDateConditionals_DuplicatesIgnored(t *testing.T) {
	fsys, content := staticETagCompressionFixture()
	modTime := time.Unix(1700000000, 0).UTC().Format(http.TimeFormat)

	t.Run("fallback", func(t *testing.T) {
		router := NewRouter(etag.New(etag.Config{MaxBufferSize: new(int64(16))}))
		router.FilesFS("/public/", fsys, "")
		req := httptest.NewRequest(http.MethodGet, "/public/style.css", nil)
		req.Header.Add(httpx.HeaderIfModifiedSince, modTime)
		req.Header.Add(httpx.HeaderIfModifiedSince, modTime)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		zhtest.AssertEqual(t, http.StatusOK, rec.Code)
		zhtest.AssertEqual(t, content, rec.Body.String())
	})

	t.Run("range", func(t *testing.T) {
		router := NewRouter(etag.New())
		router.FilesFS("/public/", fsys, "")
		req := httptest.NewRequest(http.MethodGet, "/public/style.css", nil)
		req.Header.Set(httpx.HeaderRange, "bytes=0-9")
		req.Header.Add(httpx.HeaderIfModifiedSince, modTime)
		req.Header.Add(httpx.HeaderIfModifiedSince, modTime)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		zhtest.AssertEqual(t, http.StatusPartialContent, rec.Code)
		zhtest.AssertEqual(t, content[:10], rec.Body.String())
	})

	t.Run("precomputed", func(t *testing.T) {
		precomputedTag := `"precomputed-v1"`
		router := NewRouter(etag.New(etag.Config{
			Validator: func(*http.Request) (string, bool) { return precomputedTag, true },
		}))
		router.FilesFS("/public/", fsys, "")
		req := httptest.NewRequest(http.MethodGet, "/public/style.css", nil)
		req.Header.Set(httpx.HeaderIfNoneMatch, precomputedTag)
		req.Header.Add(httpx.HeaderIfUnmodifiedSince, "garbage")
		req.Header.Add(httpx.HeaderIfUnmodifiedSince, "garbage")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)
	})
}

func TestStaticETagCompression_RangeStaysStrongWithOuterCompression(t *testing.T) {
	fsys, content := staticETagCompressionFixture()
	router := NewRouter(compress.New(), etag.New())
	router.FilesFS("/public/", fsys, "")

	rec := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderRange: "bytes=0-9",
	})
	zhtest.AssertEqual(t, http.StatusPartialContent, rec.Code)
	zhtest.AssertEqual(t, content[:10], rec.Body.String())
	tag := rec.Header().Get(httpx.HeaderETag)
	zhtest.AssertTrue(t, strings.HasPrefix(tag, `"`))
}

func TestETagCompression_GenericRangeStaysStrongWithOuterCompression(t *testing.T) {
	router := NewRouter(compress.New(), etag.New())
	router.GET("/data", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "text/plain")
		_, _ = w.Write([]byte("0123456789"))
	}))

	rec := doAssetRequest(t, router, http.MethodGet, "/data", map[string]string{
		httpx.HeaderRange: "bytes=0-4",
	})
	zhtest.AssertEqual(t, http.StatusPartialContent, rec.Code)
	zhtest.AssertEqual(t, "01234", rec.Body.String())
	tag := rec.Header().Get(httpx.HeaderETag)
	zhtest.AssertTrue(t, strings.HasPrefix(tag, `"`))
}

func TestStaticETagPrecomputed_OuterCompressionWeakensTag(t *testing.T) {
	fsys, content := staticETagCompressionFixture()
	precomputedTag := `"precomputed-v1"`
	router := NewRouter(compress.New(), etag.New(etag.Config{
		Validator: func(*http.Request) (string, bool) { return precomputedTag, true },
	}))
	router.FilesFS("/public/", fsys, "")

	identity := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	zhtest.AssertEqual(t, "W/"+precomputedTag, identity.Header().Get(httpx.HeaderETag))

	gzipped := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
	})
	zhtest.AssertEqual(t, http.StatusOK, gzipped.Code)
	zhtest.AssertEqual(t, "W/"+precomputedTag, gzipped.Header().Get(httpx.HeaderETag))
	zhtest.AssertEqual(t, content, decompressStaticGzip(t, gzipped.Body.Bytes()))
}

func TestStaticCache_BypassETagOuterCompressionOrder(t *testing.T) {
	fsys, content := staticETagCompressionFixture()
	router := NewRouter(
		etag.New(etag.Config{
			ExcludedFunc: func(r *http.Request) bool { return r.Header.Get("X-Skip-Etag") != "" },
		}),
		cache.New(),
		compress.New(),
	)
	router.FilesFS("/public/", fsys, "")

	first := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
	})
	zhtest.AssertEqual(t, http.StatusOK, first.Code)
	zhtest.AssertEqual(t, httpx.ContentEncodingGzip, first.Header().Get(httpx.HeaderContentEncoding))
	zhtest.AssertEqual(t, content, decompressStaticGzip(t, first.Body.Bytes()))
	tag := first.Header().Get(httpx.HeaderETag)
	zhtest.AssertTrue(t, strings.HasPrefix(tag, `W/"`))

	bypass := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		"X-Skip-Etag":              "1",
	})
	zhtest.AssertEqual(t, http.StatusOK, bypass.Code)
	zhtest.AssertEqual(t, httpx.ContentEncodingGzip, bypass.Header().Get(httpx.HeaderContentEncoding))
	zhtest.AssertEqual(t, tag, bypass.Header().Get(httpx.HeaderETag))
	zhtest.AssertEqual(t, content, decompressStaticGzip(t, bypass.Body.Bytes()))
}

func TestStaticCache_BypassETagConditionDoesNotMatchIdentity(t *testing.T) {
	fsys, content := staticETagCompressionFixture()
	router := NewRouter(
		etag.New(etag.Config{
			ExcludedFunc: func(r *http.Request) bool { return r.Header.Get("X-Skip-Etag") != "" },
		}),
		cache.New(),
		compress.New(),
	)
	router.FilesFS("/public/", fsys, "")

	identity := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
	identityTag := identity.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, identityTag)

	bypass := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		httpx.HeaderIfNoneMatch:    identityTag,
		"X-Skip-Etag":              "1",
	})
	zhtest.AssertEqual(t, http.StatusOK, bypass.Code)
	zhtest.AssertEqual(t, httpx.ContentEncodingGzip, bypass.Header().Get(httpx.HeaderContentEncoding))
	zhtest.AssertEqual(t, content, decompressStaticGzip(t, bypass.Body.Bytes()))
}

func TestCacheCompression_DynamicEncodedValidator(t *testing.T) {
	router := NewRouter(etag.New(), compress.New(), cache.New())
	router.GET("/data", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "text/plain")
		_, _ = w.Write([]byte("hello world"))
	}))

	for range 2 {
		identity := doAssetRequest(t, router, http.MethodGet, "/data", nil)
		zhtest.AssertEqual(t, http.StatusOK, identity.Code)
		identityTag := identity.Header().Get(httpx.HeaderETag)
		zhtest.AssertNotEmpty(t, identityTag)

		gzipped := doAssetRequest(t, router, http.MethodGet, "/data", map[string]string{
			httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		})
		zhtest.AssertEqual(t, http.StatusOK, gzipped.Code)
		zhtest.AssertEqual(t, httpx.ContentEncodingGzip, gzipped.Header().Get(httpx.HeaderContentEncoding))
		zhtest.AssertEqual(t, "hello world", decompressStaticGzip(t, gzipped.Body.Bytes()))
		gzipTag := gzipped.Header().Get(httpx.HeaderETag)
		zhtest.AssertNotEmpty(t, gzipTag)
		zhtest.AssertNotEqual(t, identityTag, gzipTag)

		rec := doAssetRequest(t, router, http.MethodGet, "/data", map[string]string{
			httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
			httpx.HeaderIfNoneMatch:    gzipTag,
		})
		zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)
	}
}

func TestCacheGenerated304_StripsRepresentationHeaders(t *testing.T) {
	fsys, _ := staticETagCompressionFixture()

	t.Run("plain cache", func(t *testing.T) {
		router := NewRouter(
			etag.New(etag.Config{MaxBufferSize: new(int64(16))}),
			cache.New(),
		)
		router.FilesFS("/public/", fsys, "")

		full := doAssetRequest(t, router, http.MethodGet, "/public/style.css", nil)
		tag := full.Header().Get(httpx.HeaderETag)
		zhtest.AssertNotEmpty(t, tag)

		rec := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
			httpx.HeaderIfNoneMatch: tag,
		})
		zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)
		zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderContentType))
		zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderContentEncoding))
	})

	t.Run("cache outside compression", func(t *testing.T) {
		router := NewRouter(
			etag.New(etag.Config{
				ExcludedFunc: func(r *http.Request) bool { return r.Header.Get("X-Skip-Etag") != "" },
			}),
			cache.New(),
			compress.New(),
		)
		router.FilesFS("/public/", fsys, "")

		full := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
			httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		})
		tag := full.Header().Get(httpx.HeaderETag)
		zhtest.AssertNotEmpty(t, tag)

		rec := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
			httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
			httpx.HeaderIfNoneMatch:    tag,
			"X-Skip-Etag":              "1",
		})
		zhtest.AssertEqual(t, http.StatusNotModified, rec.Code)
		zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderContentType))
		zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderContentEncoding))
	})
}

func TestCacheCompression_DynamicCacheHitPreconditions(t *testing.T) {
	router := NewRouter(etag.New(), compress.New(), cache.New())
	router.GET("/data", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "text/plain")
		_, _ = w.Write([]byte("hello world"))
	}))

	identity := doAssetRequest(t, router, http.MethodGet, "/data", nil)
	identityTag := identity.Header().Get(httpx.HeaderETag)
	zhtest.AssertTrue(t, strings.HasPrefix(identityTag, `"`))

	matched := doAssetRequest(t, router, http.MethodGet, "/data", map[string]string{
		httpx.HeaderIfMatch: identityTag,
	})
	zhtest.AssertEqual(t, http.StatusOK, matched.Code)
	zhtest.AssertEqual(t, "hello world", matched.Body.String())

	gzipped := doAssetRequest(t, router, http.MethodGet, "/data", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
	})
	gzipTag := gzipped.Header().Get(httpx.HeaderETag)
	zhtest.AssertTrue(t, strings.HasPrefix(gzipTag, `W/"`))
	zhtest.AssertNotEqual(t, identityTag, gzipTag)

	notModified := doAssetRequest(t, router, http.MethodGet, "/data", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		httpx.HeaderIfNoneMatch:    gzipTag,
	})
	zhtest.AssertEqual(t, http.StatusNotModified, notModified.Code)
}

func TestCacheCompression_EmptyValidatorDefersToOuterETag(t *testing.T) {
	router := NewRouter(
		etag.New(),
		compress.New(),
		cache.New(cache.Config{ETag: new(false)}),
	)
	router.GET("/data", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "text/plain")
		_, _ = w.Write([]byte("hello world"))
	}))

	first := doAssetRequest(t, router, http.MethodGet, "/data", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
	})
	tag := first.Header().Get(httpx.HeaderETag)
	zhtest.AssertTrue(t, strings.HasPrefix(tag, `"`))

	matched := doAssetRequest(t, router, http.MethodGet, "/data", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		httpx.HeaderIfMatch:        tag,
	})
	zhtest.AssertEqual(t, http.StatusOK, matched.Code)
	zhtest.AssertEqual(t, "hello world", decompressStaticGzip(t, matched.Body.Bytes()))
}

func TestCacheCompression_HEADSharesGETValidator(t *testing.T) {
	orders := []struct {
		name string
		mw   []MiddlewareFunc
	}{
		{name: "etag compress cache", mw: []MiddlewareFunc{etag.New(), compress.New(), cache.New()}},
		{name: "compress etag cache", mw: []MiddlewareFunc{compress.New(), etag.New(), cache.New()}},
	}
	for _, order := range orders {
		t.Run(order.name, func(t *testing.T) {
			router := NewRouter(order.mw...)
			router.GET("/data", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(httpx.HeaderContentType, "text/plain")
				_, _ = w.Write([]byte("hello world"))
			}))

			get := doAssetRequest(t, router, http.MethodGet, "/data", map[string]string{
				httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
			})
			getTag := get.Header().Get(httpx.HeaderETag)
			zhtest.AssertNotEmpty(t, getTag)

			head := doAssetRequest(t, router, http.MethodHead, "/data", map[string]string{
				httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
			})
			zhtest.AssertEqual(t, getTag, head.Header().Get(httpx.HeaderETag))

			notModified := doAssetRequest(t, router, http.MethodHead, "/data", map[string]string{
				httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
				httpx.HeaderIfNoneMatch:    getTag,
			})
			zhtest.AssertEqual(t, http.StatusNotModified, notModified.Code)
		})
	}
}

func TestCacheCompression_IdentityKeepsBodyETag(t *testing.T) {
	router := NewRouter(compress.New(), cache.New())
	router.GET("/data", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "text/plain")
		_, _ = w.Write([]byte("hello world"))
	}))

	first := doAssetRequest(t, router, http.MethodGet, "/data", nil)
	zhtest.AssertNotEmpty(t, first.Header().Get(httpx.HeaderETag))

	second := doAssetRequest(t, router, http.MethodGet, "/data", map[string]string{
		httpx.HeaderIfNoneMatch: "*",
	})
	zhtest.AssertEqual(t, http.StatusNotModified, second.Code)
}

func TestStaticCompression_NonEncodedUsesWeakFileValidator(t *testing.T) {
	content := "fake png bytes longer than sixteen bytes"
	fsys := fstest.MapFS{
		"image.png": &fstest.MapFile{Data: []byte(content), ModTime: time.Unix(1700000000, 0)},
	}

	t.Run("compression only", func(t *testing.T) {
		router := NewRouter(compress.New())
		router.FilesFS("/public/", fsys, "")

		plain := doAssetRequest(t, router, http.MethodGet, "/public/image.png", nil)
		gzip := doAssetRequest(t, router, http.MethodGet, "/public/image.png", map[string]string{
			httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		})
		plainTag := plain.Header().Get(httpx.HeaderETag)
		zhtest.AssertTrue(t, strings.HasPrefix(plainTag, `W/"`))
		zhtest.AssertEqual(t, plainTag, gzip.Header().Get(httpx.HeaderETag))
		zhtest.AssertEqual(t, "", gzip.Header().Get(httpx.HeaderContentEncoding))
	})

	t.Run("fallback", func(t *testing.T) {
		router := NewRouter(etag.New(etag.Config{MaxBufferSize: new(int64(16))}), compress.New())
		router.FilesFS("/public/", fsys, "")

		plain := doAssetRequest(t, router, http.MethodGet, "/public/image.png", nil)
		gzip := doAssetRequest(t, router, http.MethodGet, "/public/image.png", map[string]string{
			httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		})
		plainTag := plain.Header().Get(httpx.HeaderETag)
		zhtest.AssertTrue(t, strings.HasPrefix(plainTag, `W/"`))
		zhtest.AssertEqual(t, plainTag, gzip.Header().Get(httpx.HeaderETag))
		zhtest.AssertEqual(t, "", gzip.Header().Get(httpx.HeaderContentEncoding))
	})
}

func TestStaticCache_BypassETagRevalidationUsesEmittedTag(t *testing.T) {
	fsys, content := staticETagCompressionFixture()
	for _, algorithm := range []etag.Algorithm{etag.FNV, etag.MD5} {
		t.Run(string(algorithm), func(t *testing.T) {
			router := NewRouter(
				etag.New(etag.Config{
					Algorithm:    algorithm,
					ExcludedFunc: func(r *http.Request) bool { return r.Header.Get("X-Skip-Etag") != "" },
				}),
				compress.New(),
				cache.New(),
			)
			router.FilesFS("/public/", fsys, "")

			active := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
				httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
			})
			activeTag := active.Header().Get(httpx.HeaderETag)
			zhtest.AssertTrue(t, strings.HasPrefix(activeTag, `W/"`))

			bypass := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
				httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
				"X-Skip-Etag":              "1",
			})
			bypassTag := bypass.Header().Get(httpx.HeaderETag)
			zhtest.AssertEqual(t, activeTag, bypassTag)

			revalidated := doAssetRequest(t, router, http.MethodGet, "/public/style.css", map[string]string{
				httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
				httpx.HeaderIfNoneMatch:    bypassTag,
				"X-Skip-Etag":              "1",
			})
			zhtest.AssertEqual(t, http.StatusNotModified, revalidated.Code)
			zhtest.AssertEqual(t, bypassTag, revalidated.Header().Get(httpx.HeaderETag))
			zhtest.AssertEqual(t, 0, revalidated.Body.Len())
			_ = content
		})
	}
}
