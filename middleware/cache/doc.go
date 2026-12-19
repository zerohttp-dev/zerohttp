// Package cache provides HTTP caching middleware with origin-driven RFC 9111
// behavior, ETag, and conditional request support.
//
// The cache middleware automatically generates ETags, handles conditional requests
// (If-None-Match, If-Modified-Since), and follows the origin's caching headers. It
// also supports stale-while-revalidate and coalesces concurrent misses.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/cache"
//
//	// Use defaults (in-memory store)
//	app.Use(cache.New())
//
//	// Custom configuration
//	app.Use(cache.New(cache.Config{
//	    MaxEntries: new(10000),
//	    DefaultTTL: 5 * time.Minute,
//	    StatusCodes: []int{200, 201, 404},
//	}))
//
// # Headers
//
// Standard RFC 9211 Cache-Status headers are sent by default:
//
//	Cache-Status: zerohttp; fwd=miss; fwd-status=200; stored
//	Cache-Status: zerohttp; hit; ttl=59
//
// Select a different style with HeaderStyle:
//
//	// Legacy X-Cache: HIT/MISS/STALE
//	cache.New(cache.Config{HeaderStyle: cache.HeaderStyleLegacy})
//
//	// Both header sets
//	cache.New(cache.Config{HeaderStyle: cache.HeaderStyleBoth})
//
// CacheStatusHeader overrides the primary header name (the standard header,
// or the legacy header in legacy mode); in both mode the legacy header is
// always X-Cache. CacheName overrides the cache identifier used in standard
// output.
//
// # Origin Directives
//
// By default the cache follows RFC 9111 shared-cache rules. Response s-maxage,
// max-age, Expires and Date determine freshness, while no-store and private
// responses are not stored unless CachePrivate is enabled. Responses that set
// cookies are not stored unless CacheSetCookie is enabled. A response Vary
// header, including Vary: *, and the configured Vary fields are combined into
// the cache key. Entries are also scoped by the transport scheme (whether the
// connection uses TLS), so a response cached for an HTTP request, such as a
// redirect to HTTPS, is never served to an HTTPS client. A scheme supplied in
// an absolute-form request target is client-controlled and is not used for
// live cache keys.
//
// Request directives are honored as well: no-store bypasses the cache, no-cache
// and max-age=0 revalidate the stored response, min-fresh rejects responses
// that are about to expire, max-stale permits stale responses, and
// only-if-cached returns 504 instead of contacting the origin. Requests that
// carry a header listed in BypassRequestHeaders always bypass the cache; this
// is useful for custom authentication headers such as X-API-Key.
//
// # Authenticated requests
//
// Requests carrying Authorization, Cookie, a header listed in
// BypassRequestHeaders, or a verified TLS client certificate bypass the cache
// unless CacheAuthenticated is enabled. When enabled, the header values and
// the client certificate fingerprint are hashed into the cache key and
// responses advertise Vary: Authorization, Cookie, so each identity gets its
// own entries and downstream caches keep header identities apart. A client
// certificate cannot be expressed as a Vary field for downstream caches, so
// do not put a shared downstream cache in front of certificate-authenticated
// responses.
//
// When a stored response has an ETag or Last-Modified value and cannot be served
// fresh, the cache revalidates it with a conditional request. A 304 response
// updates the stored headers without replacing the body. If the origin fails
// with a 5xx and the stored directives allow stale-if-error, the stale response
// is served instead of the error. As required by RFC 9111, s-maxage implies
// proxy-revalidate, so a response with s-maxage is never served stale.
//
// Cache hits honor the client's preconditions: If-Match and
// If-Unmodified-Since return 412 when they fail, while If-None-Match and
// If-Modified-Since return 304.
//
// When the origin does not send Cache-Control or Expires, the configured
// CacheControl header is used as a fallback. DefaultTTL applies when no explicit
// freshness is available. Set RespectOrigin to false to keep the pre-RFC-9111
// behavior, where the configured TTL and Vary decide freshness and cache keys.
//
// # Invalidation and Bypass
//
// A successful unsafe request, meaning any method other than GET, HEAD,
// OPTIONS, or TRACE, invalidates every cached variant for its URL, as required
// by RFC 9111 §4.4, and discards stores that were already in flight.
// Invalidation applies to the transport scheme, so HTTP and HTTPS entries are
// invalidated separately. The invalidation epoch lives in the configured store,
// so middleware instances that share a store see each other's invalidations.
// Range and protocol upgrade requests bypass the cache.
//
// To invalidate a URL programmatically, call [Invalidate] with the configured
// store. The URL must be absolute, and its scheme, host, path, and query must
// match the request that stored the entry. Invalidation writes a new epoch and
// removes the metadata record for the previous epoch, so every stored Vary
// variant becomes unreachable:
//
//	// The request reached the application over plaintext HTTP, as it does
//	// behind a TLS-terminating proxy. Use https only when TLS terminates in
//	// this process.
//	u, _ := url.Parse("http://example.com/assets/app.js")
//	if err := cache.Invalidate(ctx, store, u); err != nil {
//	    return err
//	}
//
// The scheme must match the transport that served the request. Entries are
// scoped by the transport scheme, so an https URL cannot invalidate an entry
// stored by a request that reached the application over plaintext HTTP. A
// mismatched scheme writes an epoch for the other namespace and returns nil
// without touching the served entry.
//
// # Stale-While-Revalidate
//
// Set StaleTTL to keep serving a cached response after DefaultTTL while it is
// refreshed in the background. The value is added to the fallback Cache-Control
// header, so an origin's own stale-while-revalidate directive takes precedence:
//
//	app.Use(cache.New(cache.Config{
//	    DefaultTTL: time.Minute,
//	    StaleTTL:   5 * time.Minute,
//	}))
//
// Stale responses carry an RFC 9211 Cache-Status entry such as
// "zerohttp; hit; ttl=-1; detail=stale-while-revalidate". Only one background
// refresh runs per key, bounded by RefreshTimeout. When the entry has
// validators, the background refresh uses a conditional request.
//
// A background refresh re-runs the middleware chain inside the cache. Add
// cache.New after middleware with side effects so it is closest to the routes
// and the refresh reaches only the handler. Middleware can also check
// [IsBackgroundRefresh] and skip work that requires a client; the ratelimit
// and requestlogger middleware already do.
//
// # Testing
//
// Config.Now overrides the clock used for freshness, age, and stale-window
// calculations. Tests can advance it deterministically instead of sleeping:
//
//	now := time.Now()
//	cache.New(cache.Config{Now: func() time.Time { return now }})
//
// The in-memory store still uses the wall clock for physical eviction. That
// does not change freshness decisions, which use Config.Now.
//
// # Singleflight
//
// Concurrent misses for the same key are coalesced so only one request reaches
// the origin; the rest replay the fetched response. It is enabled by default
// and can be disabled with Singleflight: new(false). The leader stores the
// response and releases the slot before writing to its client, so waiters are
// not blocked behind a slow client.
//
// Non-cacheable responses are never shared: requests waiting on the origin
// execute the handler themselves. Coalescing uses the same key as the cache,
// so configure Vary for responses that depend on request headers.
//
// # Custom Store
//
// Implement the Store interface for Redis or other backends:
//
//	app.Use(cache.New(cache.Config{
//	    Store: myRedisStore,
//	}))
//
// # Storage Adapter
//
// Use [NewStorageAdapter] to wrap a [storage.Storage] implementation:
//
//	import (
//	    "go.zerohttp.dev/zerohttp/v2/middleware/cache"
//	    "go.zerohttp.dev/zerohttp/v2/storage"
//	)
//
//	myStore := redis.New("localhost:6379") // implements storage.Storage
//	adapter, err := cache.NewStorageAdapter(myStore)
//	if err != nil {
//	    log.Fatal(err)
//	}
//	app.Use(cache.New(cache.Config{
//	    Store: adapter,
//	}))
//
// # Store Lifecycle
//
// The middleware never calls Close. The caller that created the store owns it
// and calls Close once, after in-flight requests. The in-memory store created
// internally by New needs no close.
package cache
