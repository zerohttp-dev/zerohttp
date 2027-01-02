package mwutil

import (
	"context"
	"net/http"
)

// backgroundRefreshKey marks a request created by a cache background refresh.
type backgroundRefreshKey struct{}

// WithBackgroundRefresh marks ctx as belonging to a background cache refresh.
// The cache middleware uses it so downstream middleware can distinguish a
// refresh from a client request.
func WithBackgroundRefresh(ctx context.Context) context.Context {
	return context.WithValue(ctx, backgroundRefreshKey{}, true)
}

// IsBackgroundRefresh reports whether ctx belongs to a background cache
// refresh.
func IsBackgroundRefresh(ctx context.Context) bool {
	marked, _ := ctx.Value(backgroundRefreshKey{}).(bool)
	return marked
}

type cacheRevalidationKey struct{}

// WithCacheRevalidation marks ctx as a cache middleware conditional request to
// the origin.
func WithCacheRevalidation(ctx context.Context) context.Context {
	return context.WithValue(ctx, cacheRevalidationKey{}, true)
}

// IsCacheRevalidation reports whether ctx belongs to a cache revalidation
// request.
func IsCacheRevalidation(ctx context.Context) bool {
	marked, _ := ctx.Value(cacheRevalidationKey{}).(bool)
	return marked
}

type compressionEncodingKey struct{}

// WithCompressionEncoding records the content coding selected by compression
// middleware for ctx. An empty encoding means identity.
func WithCompressionEncoding(ctx context.Context, encoding string) context.Context {
	return context.WithValue(ctx, compressionEncodingKey{}, encoding)
}

// CompressionEncoding returns the content coding selected by compression
// middleware, or "" for identity or when compression is absent.
func CompressionEncoding(ctx context.Context) string {
	encoding, _ := ctx.Value(compressionEncodingKey{}).(string)
	return encoding
}

// CompressionInfo describes the coding selected by compression middleware and
// whether a response with the given headers will actually be encoded.
type CompressionInfo struct {
	Encoding  string
	CanEncode func(http.Header) bool
}

type compressionInfoKey struct{}

// WithCompressionInfo records compression selection and eligibility for ctx.
func WithCompressionInfo(ctx context.Context, info CompressionInfo) context.Context {
	return context.WithValue(ctx, compressionInfoKey{}, info)
}

// CompressionInfoFromContext returns compression selection and eligibility.
func CompressionInfoFromContext(ctx context.Context) (CompressionInfo, bool) {
	info, ok := ctx.Value(compressionInfoKey{}).(CompressionInfo)
	return info, ok
}
