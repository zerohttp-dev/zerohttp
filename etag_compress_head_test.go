package zerohttp

import (
	"net/http"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/middleware/cache"
	"go.zerohttp.dev/zerohttp/v2/middleware/compress"
	"go.zerohttp.dev/zerohttp/v2/middleware/etag"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestETagCompression_DynamicHEADSharesGETValidator(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	orders := []struct {
		name string
		mw   []MiddlewareFunc
	}{
		{name: "etag outer", mw: []MiddlewareFunc{etag.New(), compress.New()}},
		{name: "compress outer", mw: []MiddlewareFunc{compress.New(), etag.New()}},
	}
	for _, order := range orders {
		t.Run(order.name, func(t *testing.T) {
			router := NewRouter(order.mw...)
			router.GET("/data", handler)
			router.HEAD("/data", handler)

			for _, encoding := range []string{"identity", httpx.ContentEncodingGzip} {
				headers := map[string]string{httpx.HeaderAcceptEncoding: encoding}
				get := doAssetRequest(t, router, http.MethodGet, "/data", headers)
				zhtest.AssertEqual(t, http.StatusOK, get.Code)
				tag := get.Header().Get(httpx.HeaderETag)
				zhtest.AssertNotEmpty(t, tag)

				head := doAssetRequest(t, router, http.MethodHead, "/data", headers)
				zhtest.AssertEqual(t, http.StatusOK, head.Code)
				zhtest.AssertEqual(t, tag, head.Header().Get(httpx.HeaderETag))
				zhtest.AssertEqual(t, 0, head.Body.Len())

				conditionalHeaders := map[string]string{
					httpx.HeaderAcceptEncoding: encoding,
					httpx.HeaderIfNoneMatch:    tag,
				}
				conditional := doAssetRequest(t, router, http.MethodHead, "/data", conditionalHeaders)
				zhtest.AssertEqual(t, http.StatusNotModified, conditional.Code)
				zhtest.AssertEqual(t, tag, conditional.Header().Get(httpx.HeaderETag))
				zhtest.AssertEqual(t, 0, conditional.Body.Len())

				matched := doAssetRequest(t, router, http.MethodGet, "/data", conditionalHeaders)
				zhtest.AssertEqual(t, http.StatusNotModified, matched.Code)
			}

			// The encoded and identity validators stay distinct for an etag
			// outer chain.
			if order.name == "etag outer" {
				identity := doAssetRequest(t, router, http.MethodGet, "/data", map[string]string{
					httpx.HeaderAcceptEncoding: "identity",
				})
				gzipped := doAssetRequest(t, router, http.MethodGet, "/data", map[string]string{
					httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
				})
				zhtest.AssertNotEqual(t, identity.Header().Get(httpx.HeaderETag), gzipped.Header().Get(httpx.HeaderETag))
			}
		})
	}
}

func TestETagCompression_DynamicHEADNoBodySharesGETValidator(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		w.WriteHeader(http.StatusOK)
	})
	router := NewRouter(etag.New(), compress.New())
	router.GET("/empty", handler)
	router.HEAD("/empty", handler)

	headers := map[string]string{httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip}
	get := doAssetRequest(t, router, http.MethodGet, "/empty", headers)
	zhtest.AssertEqual(t, http.StatusOK, get.Code)
	tag := get.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, tag)
	zhtest.AssertTrue(t, strings.HasPrefix(tag, `"`))

	head := doAssetRequest(t, router, http.MethodHead, "/empty", headers)
	zhtest.AssertEqual(t, http.StatusOK, head.Code)
	zhtest.AssertEqual(t, tag, head.Header().Get(httpx.HeaderETag))
	zhtest.AssertEqual(t, httpx.ContentEncodingGzip, head.Header().Get(httpx.HeaderContentEncoding))
	zhtest.AssertEqual(t, 0, head.Body.Len())

	conditional := doAssetRequest(t, router, http.MethodHead, "/empty", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		httpx.HeaderIfNoneMatch:    tag,
	})
	zhtest.AssertEqual(t, http.StatusNotModified, conditional.Code)
	zhtest.AssertEqual(t, tag, conditional.Header().Get(httpx.HeaderETag))
	zhtest.AssertEqual(t, 0, conditional.Body.Len())
}

func TestETagCompression_DynamicHEADWithoutContentTypeMatchesGET(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	})
	router := NewRouter(etag.New(), compress.New())
	router.GET("/data", handler)
	router.HEAD("/data", handler)

	headers := map[string]string{httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip}
	get := doAssetRequest(t, router, http.MethodGet, "/data", headers)
	zhtest.AssertEqual(t, http.StatusOK, get.Code)
	tag := get.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, tag)
	zhtest.AssertEqual(t, "", get.Header().Get(httpx.HeaderContentEncoding))

	head := doAssetRequest(t, router, http.MethodHead, "/data", headers)
	zhtest.AssertEqual(t, http.StatusOK, head.Code)
	zhtest.AssertEqual(t, tag, head.Header().Get(httpx.HeaderETag))
	zhtest.AssertEqual(t, "", head.Header().Get(httpx.HeaderContentEncoding))
	zhtest.AssertEqual(t, 0, head.Body.Len())

	conditional := doAssetRequest(t, router, http.MethodHead, "/data", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
		httpx.HeaderIfNoneMatch:    tag,
	})
	zhtest.AssertEqual(t, http.StatusNotModified, conditional.Code)
	zhtest.AssertEqual(t, tag, conditional.Header().Get(httpx.HeaderETag))
	zhtest.AssertEqual(t, 0, conditional.Body.Len())
}

func TestETagCompression_DynamicHEADOverflowDropsBody(t *testing.T) {
	body := strings.Repeat("x", 4096)
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
		_, _ = w.Write([]byte(body))
	})
	router := NewRouter(
		etag.New(etag.Config{MaxBufferSize: new(int64(32))}),
		compress.New(),
	)
	router.GET("/large", handler)
	router.HEAD("/large", handler)

	head := doAssetRequest(t, router, http.MethodHead, "/large", map[string]string{
		httpx.HeaderAcceptEncoding: httpx.ContentEncodingGzip,
	})
	zhtest.AssertEqual(t, http.StatusOK, head.Code)
	zhtest.AssertEqual(t, 0, head.Body.Len())
	zhtest.AssertEqual(t, "", head.Header().Get(httpx.HeaderETag))
}

func TestCacheCompression_DynamicHEADEmptyValidatorSharesGET(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	router := NewRouter(
		etag.New(),
		compress.New(),
		cache.New(cache.Config{ETag: new(false)}),
	)
	router.GET("/data", handler)
	router.HEAD("/data", handler)

	for _, encoding := range []string{"identity", httpx.ContentEncodingGzip} {
		headers := map[string]string{httpx.HeaderAcceptEncoding: encoding}
		head := doAssetRequest(t, router, http.MethodHead, "/data", headers)
		zhtest.AssertEqual(t, http.StatusOK, head.Code)
		tag := head.Header().Get(httpx.HeaderETag)
		zhtest.AssertNotEmpty(t, tag)
		zhtest.AssertEqual(t, 0, head.Body.Len())

		get := doAssetRequest(t, router, http.MethodGet, "/data", headers)
		zhtest.AssertEqual(t, http.StatusOK, get.Code)
		zhtest.AssertEqual(t, tag, get.Header().Get(httpx.HeaderETag))

		conditional := doAssetRequest(t, router, http.MethodGet, "/data", map[string]string{
			httpx.HeaderAcceptEncoding: encoding,
			httpx.HeaderIfNoneMatch:    tag,
		})
		zhtest.AssertEqual(t, http.StatusNotModified, conditional.Code)
		zhtest.AssertEqual(t, 0, conditional.Body.Len())
	}
}
