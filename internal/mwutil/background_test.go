package mwutil

import (
	"context"
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestRequestMarkers(t *testing.T) {
	ctx := context.Background()
	zhtest.AssertFalse(t, IsBackgroundRefresh(ctx))
	zhtest.AssertFalse(t, IsCacheRevalidation(ctx))
	zhtest.AssertTrue(t, CompressionEncoding(ctx) == "")
	zhtest.AssertFalse(t, CompressionActive(ctx))
	_, ok := CompressionInfoFromContext(ctx)
	zhtest.AssertFalse(t, ok)

	ctx = WithBackgroundRefresh(ctx)
	zhtest.AssertTrue(t, IsBackgroundRefresh(ctx))
	zhtest.AssertFalse(t, IsCacheRevalidation(ctx))

	ctx = WithCacheRevalidation(ctx)
	zhtest.AssertTrue(t, IsCacheRevalidation(ctx))

	ctx = WithCompressionEncoding(ctx, "gzip")
	zhtest.AssertEqual(t, "gzip", CompressionEncoding(ctx))
	ctx = WithCompressionEncoding(ctx, "")
	zhtest.AssertEqual(t, "", CompressionEncoding(ctx))

	ctx = WithCompressionActive(ctx)
	zhtest.AssertTrue(t, CompressionActive(ctx))

	canEncode := func(h http.Header) bool { return h.Get("Content-Type") == "text/plain" }
	info := CompressionInfo{Encoding: "br", CanEncode: canEncode}
	ctx = WithCompressionInfo(ctx, info)
	got, ok := CompressionInfoFromContext(ctx)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "br", got.Encoding)
	zhtest.AssertTrue(t, got.CanEncode(http.Header{"Content-Type": []string{"text/plain"}}))
	zhtest.AssertFalse(t, got.CanEncode(http.Header{"Content-Type": []string{"image/png"}}))
}
