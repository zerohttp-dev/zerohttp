package fixture

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/cache"
	"go.zerohttp.dev/zerohttp/v2/middleware/compress"
	"go.zerohttp.dev/zerohttp/v2/middleware/contenttype"
	"go.zerohttp.dev/zerohttp/v2/middleware/cors"
	"go.zerohttp.dev/zerohttp/v2/middleware/csrf"
	"go.zerohttp.dev/zerohttp/v2/middleware/digest"
	"go.zerohttp.dev/zerohttp/v2/middleware/etag"
	"go.zerohttp.dev/zerohttp/v2/middleware/idempotency"
	"go.zerohttp.dev/zerohttp/v2/middleware/jwtauth"
	recovermw "go.zerohttp.dev/zerohttp/v2/middleware/recover"
	"go.zerohttp.dev/zerohttp/v2/middleware/reverseproxy"
	"go.zerohttp.dev/zerohttp/v2/middleware/securityheaders"
	"go.zerohttp.dev/zerohttp/v2/middleware/timeout"
)

// registerComposition mounts routes that combine independent middleware. Each
// middleware is wrapped through s.middleware so disabling its group during the
// negative control changes only that layer of the composition.
func (s *State) registerComposition(app *zh.Server) {
	cacheMW := s.middleware("cache", cache.New(cache.Config{Store: s.store, Now: s.clock.Now}))
	etagMW := s.middleware("etag", etag.New())
	compressMW := s.middleware("compress", compress.New(compress.Config{}))

	// ETag before compression derives a distinct validator per content coding,
	// and conditional requests cannot match the representation of another
	// coding.
	app.GET("/tests/composition/etag-compress",
		http.HandlerFunc(s.etagStableEcho),
		etagMW,
		compressMW,
	)
	app.HEAD("/tests/composition/etag-compress",
		http.HandlerFunc(s.etagStableEcho),
		etagMW,
		compressMW,
	)
	app.GET("/tests/composition/etag-compress-png",
		http.HandlerFunc(s.compressPNG),
		etagMW,
		compressMW,
	)

	// The inner cache has validation disabled so the outer ETag middleware owns
	// conditionals over replayed cache records, including encoded variants.
	app.GET("/tests/composition/etag-compress-cache",
		http.HandlerFunc(s.etagStableEcho),
		etagMW,
		compressMW,
		s.middleware("cache", cache.New(cache.Config{
			Store: s.store,
			Now:   s.clock.Now,
			ETag:  new(false),
		})),
	)

	// Authenticated responses must not be stored by the shared cache, while a
	// public response is stored.
	app.GET("/tests/composition/cache-auth",
		http.HandlerFunc(s.cacheAuth),
		cacheMW,
		s.middleware("jwtauth", jwtauth.New(jwtauth.Config{Store: s.jwtStore})),
	)

	// Vary: Origin must be part of the cache key, so one origin's response is
	// not served to another origin.
	app.GET("/tests/composition/cache-cors",
		http.HandlerFunc(s.cacheHit),
		cacheMW,
		s.middleware("cors", cors.New(cors.Config{
			AllowedOrigins: []string{"https://app.example"},
		})),
	)

	// Vary: Accept-Encoding must be part of the cache key, so an encoded
	// response is not served to an identity client.
	app.GET("/tests/composition/cache-compress",
		http.HandlerFunc(s.compressEcho),
		cacheMW,
		s.middleware("compress", compress.New(compress.Config{})),
	)

	// Security headers set before caching must be replayed with the cached
	// response.
	app.GET("/tests/composition/cache-securityheaders",
		http.HandlerFunc(s.cacheHit),
		cacheMW,
		s.middleware("securityheaders", securityheaders.New(securityheaders.Config{})),
	)

	// Content type validation runs before CSRF validation, and CSRF still
	// rejects an unsafe request that has an accepted content type.
	app.POST("/tests/composition/csrf-contenttype",
		http.HandlerFunc(s.csrfEcho),
		s.middleware("contenttype", contenttype.New(contenttype.Config{
			ContentTypes: []string{"application/json"},
		})),
		s.middleware("csrf", csrf.New(csrf.Config{HMACKey: []byte(csrfHMACKey)})),
	)

	// A timed-out response is recorded by idempotency and replayed without
	// executing the handler again.
	timeoutWait := http.HandlerFunc(s.timeoutWaitLong)
	if s.groupDisabled("timeout") {
		timeoutWait = http.HandlerFunc(s.timeoutWait)
	}
	app.POST("/tests/composition/idempotency-timeout",
		timeoutWait,
		s.middleware("idempotency", idempotency.New(idempotency.Config{Store: s.idemStore})),
		s.middleware("timeout", timeout.New(timeout.Config{Duration: 20 * time.Millisecond})),
	)

	// Digest covers the encoded bytes and Repr-Digest is omitted when the
	// response is compressed.
	app.GET("/tests/composition/digest-compress",
		http.HandlerFunc(s.compositionDigestBody),
		s.middleware("digest", digest.New(digest.Config{})),
		s.middleware("compress", compress.New(compress.Config{})),
	)

	// Security headers apply to router-generated errors and to a panic
	// recovered by the recover middleware.
	securityMW := s.middleware("securityheaders", securityheaders.New(securityheaders.Config{}))
	app.Pre(func(next http.Handler) http.Handler {
		scoped := securityMW(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/tests/composition/security/") {
				scoped.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	app.GET("/tests/composition/security/ok", http.HandlerFunc(s.ok))
	app.GET("/tests/composition/security/only-get", http.HandlerFunc(s.ok))
	app.GET("/tests/composition/security/panic",
		http.HandlerFunc(s.recoverPanic),
		s.middleware("recover", recovermw.New(recovermw.Config{EnableStackTrace: new(false)})),
	)

	// A proxied response keeps security headers set by the outer middleware
	// while preserving the upstream response body.
	proxyTransport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		recorder := httptest.NewRecorder()
		s.proxyEcho(recorder, r)
		return recorder.Result(), nil
	})
	app.GET("/tests/composition/proxy-security",
		http.HandlerFunc(s.ok),
		s.middleware("securityheaders", securityheaders.New(securityheaders.Config{})),
		s.middleware("reverseproxy", reverseproxy.New(reverseproxy.Config{
			Target:    "http://upstream.invalid",
			Transport: proxyTransport,
		})),
	)
}
