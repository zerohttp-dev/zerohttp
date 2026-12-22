package fixture

import (
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/cache"
)

func (s *State) registerCache(app *zh.Server) {
	// Cache. All cache routes share a resettable store so /tests/meta/reset
	// gives every case a clean slate.
	cacheMW := func(cfg cache.Config) zh.MiddlewareFunc {
		cfg.Store = s.store
		cfg.Now = s.clock.Now
		return s.middleware("cache", cache.New(cfg))
	}
	app.POST("/tests/clock/advance", http.HandlerFunc(s.clockAdvance))
	app.GET("/tests/cache/hit", http.HandlerFunc(s.cacheHit), cacheMW(cache.Config{}))
	app.GET("/tests/cache/no-store", http.HandlerFunc(s.cacheNoStore), cacheMW(cache.Config{}))
	app.GET("/tests/cache/invalid-max-age", http.HandlerFunc(s.cacheInvalidMaxAge), cacheMW(cache.Config{}))
	app.GET("/tests/cache/cookie", http.HandlerFunc(s.cacheCookie), cacheMW(cache.Config{CacheSetCookie: new(true)}))
	app.GET("/tests/cache/vary", http.HandlerFunc(s.cacheVary), cacheMW(cache.Config{}))
	app.GET("/tests/cache/variant-limit", http.HandlerFunc(s.cacheVary), s.middleware("cache", cache.New(cache.Config{
		Store:             s.variantStore,
		Now:               s.clock.Now,
		MaxVariantsPerKey: new(1),
	})))
	app.GET("/tests/cache/conditional", http.HandlerFunc(s.cacheConditional), cacheMW(cache.Config{}))
	invalidateMW := cacheMW(cache.Config{})
	app.GET("/tests/cache/invalidate", http.HandlerFunc(s.cacheInvalidateGet), invalidateMW)
	app.POST("/tests/cache/invalidate", http.HandlerFunc(s.cacheInvalidatePost), invalidateMW)
	app.GET("/tests/cache/private", http.HandlerFunc(s.cachePrivate), cacheMW(cache.Config{}))
	app.GET("/tests/cache/vary-star", http.HandlerFunc(s.cacheVaryStar), cacheMW(cache.Config{}))
	app.GET("/tests/cache/cookie-default", http.HandlerFunc(s.cacheCookieDefault), cacheMW(cache.Config{}))
	headMW := cacheMW(cache.Config{})
	app.GET("/tests/cache/head", http.HandlerFunc(s.cacheHead), headMW)
	app.HEAD("/tests/cache/head", http.HandlerFunc(s.cacheHead), headMW)
	app.GET("/tests/cache/only-if-cached", http.HandlerFunc(s.cacheOnlyIfCached), cacheMW(cache.Config{}))
	app.GET("/tests/cache/request-bypass", http.HandlerFunc(s.cacheRequestBypass), cacheMW(cache.Config{}))
	invalidateStatusMW := cacheMW(cache.Config{})
	app.GET("/tests/cache/invalidate-status", http.HandlerFunc(s.cacheInvalidateStatusGet), invalidateStatusMW)
	app.POST("/tests/cache/invalidate-status", http.HandlerFunc(s.cacheInvalidateStatusPost), invalidateStatusMW)
	app.GET("/tests/cache/private-allowed", http.HandlerFunc(s.cachePrivateAllowed), cacheMW(cache.Config{CachePrivate: new(true)}))
	app.GET("/tests/cache/auth", http.HandlerFunc(s.cacheAuth), cacheMW(cache.Config{}))
	app.GET("/tests/cache/auth-allowed", http.HandlerFunc(s.cacheAuthAllowed), cacheMW(cache.Config{CacheAuthenticated: new(true)}))
	app.GET("/tests/cache/modified-since", http.HandlerFunc(s.cacheModifiedSince), cacheMW(cache.Config{}))
	app.GET("/tests/cache/bypass-header", http.HandlerFunc(s.cacheBypassHeader), cacheMW(cache.Config{
		BypassRequestHeaders: []string{"X-API-Key"},
	}))
	app.GET("/tests/cache/status-404", http.HandlerFunc(s.cacheStatus404), cacheMW(cache.Config{}))
	app.GET("/tests/cache/max-body", http.HandlerFunc(s.cacheMaxBody), cacheMW(cache.Config{
		MaxBodySize: new(int64(16)),
	}))
	app.GET("/tests/cache/excluded", http.HandlerFunc(s.cacheExcluded), cacheMW(cache.Config{
		ExcludedPaths: []string{"/tests/cache/excluded"},
	}))
	app.GET("/tests/cache/vary-multi", http.HandlerFunc(s.cacheVaryMulti), cacheMW(cache.Config{}))
	app.GET("/tests/cache/legacy", http.HandlerFunc(s.cacheAuth), cacheMW(cache.Config{
		HeaderStyle: cache.HeaderStyleLegacy,
	}))
	includedCacheMW := cacheMW(cache.Config{
		IncludedPaths: []string{"/tests/cache/included/"},
	})
	app.GET("/tests/cache/included/hit", http.HandlerFunc(s.cacheAuth), includedCacheMW)
	app.GET("/tests/cache/included-outside", http.HandlerFunc(s.cacheAuth), includedCacheMW)
	invalidateVariantsMW := cacheMW(cache.Config{})
	app.GET("/tests/cache/invalidate-variants", http.HandlerFunc(s.cacheInvalidateVariantsGet), invalidateVariantsMW)
	app.POST("/tests/cache/invalidate-variants", http.HandlerFunc(s.cacheInvalidateVariantsPost), invalidateVariantsMW)
	app.GET("/tests/cache/no-cache", http.HandlerFunc(s.cacheNoCacheResponse), cacheMW(cache.Config{}))
	app.GET("/tests/cache/both", http.HandlerFunc(s.cacheAuth), cacheMW(cache.Config{
		HeaderStyle: cache.HeaderStyleBoth,
	}))
	app.GET("/tests/cache/custom-status", http.HandlerFunc(s.cacheAuth), cacheMW(cache.Config{
		CacheStatusHeader: new("X-Cache-Status"),
	}))
	app.GET("/tests/cache/s-maxage-precedence", http.HandlerFunc(s.cacheSMaxAgePrecedence), cacheMW(cache.Config{}))
	app.GET("/tests/cache/s-maxage-zero", http.HandlerFunc(s.cacheSMaxAgeZero), cacheMW(cache.Config{}))
	app.GET("/tests/cache/expires-future", http.HandlerFunc(s.cacheExpiresFuture), cacheMW(cache.Config{}))
	app.GET("/tests/cache/expires-past", http.HandlerFunc(s.cacheExpiresPast), cacheMW(cache.Config{}))
	app.GET("/tests/cache/stale-while-revalidate", http.HandlerFunc(s.cacheSWR), cacheMW(cache.Config{}))
	app.GET("/tests/cache/stale-if-error", http.HandlerFunc(s.cacheSIE), cacheMW(cache.Config{}))
	app.GET("/tests/cache/stale-window-expiry", http.HandlerFunc(s.cacheWindow), cacheMW(cache.Config{}))
}
