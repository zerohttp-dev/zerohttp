package fixture

import (
	"context"
	"crypto/x509"
	"errors"
	"net/http"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/apikeyauth"
	"go.zerohttp.dev/zerohttp/v2/middleware/basicauth"
	"go.zerohttp.dev/zerohttp/v2/middleware/csrf"
	"go.zerohttp.dev/zerohttp/v2/middleware/hmacauth"
	"go.zerohttp.dev/zerohttp/v2/middleware/idempotency"
	"go.zerohttp.dev/zerohttp/v2/middleware/jwtauth"
	"go.zerohttp.dev/zerohttp/v2/middleware/mtls"
	"go.zerohttp.dev/zerohttp/v2/middleware/signedurl"
)

func (s *State) registerAuth(app *zh.Server) {
	// JWT authentication. The store validates issuer, audience, and exp.
	jwtStore := s.jwtStore
	jwtMW := s.middleware("jwtauth", jwtauth.New(jwtauth.Config{Store: jwtStore}))
	app.GET("/tests/jwtauth/protected", http.HandlerFunc(s.jwtEcho), jwtMW)
	app.OPTIONS("/tests/jwtauth/protected", http.HandlerFunc(s.jwtEcho), jwtMW)
	// Mints a correctly signed token with an unsupported critical header so
	// the rejection path can be exercised without a pre-signed fixture.
	app.GET("/tests/jwtauth/crit-token", http.HandlerFunc(s.jwtCritToken))
	app.GET("/tests/jwtauth/duplicate-exp-tokens", http.HandlerFunc(s.jwtDuplicateExpTokens))
	app.GET("/tests/jwtauth/duplicate-audience-tokens", http.HandlerFunc(s.jwtDuplicateAudienceTokens))
	cookieJWTMiddleware := s.middleware("jwtauth", jwtauth.New(jwtauth.Config{
		Store:     jwtStore,
		Extractor: jwtauth.HeaderOrCookieExtractor("access_token"),
	}))
	app.GET("/tests/jwtauth/cookie", http.HandlerFunc(s.jwtEcho), cookieJWTMiddleware)
	if !s.groupDisabled("jwtauth") {
		app.POST("/tests/jwtauth/login", http.HandlerFunc(s.jwtLogin))
		app.POST("/tests/jwtauth/refresh", jwtauth.RefreshTokenHandler(s.jwtTokenConfig))
		app.POST("/tests/jwtauth/logout", jwtauth.LogoutTokenHandler(s.jwtTokenConfig))
	}
	excludedJWTMiddleware := s.middleware("jwtauth", jwtauth.New(jwtauth.Config{
		Store:         jwtStore,
		ExcludedPaths: []string{"/tests/jwtauth/excluded"},
	}))
	app.GET("/tests/jwtauth/excluded", http.HandlerFunc(s.jwtEcho), excludedJWTMiddleware)
	requiredClaimsMW := s.middleware("jwtauth", jwtauth.New(jwtauth.Config{
		Store:          jwtStore,
		RequiredClaims: []string{"scope"},
	}))
	app.GET("/tests/jwtauth/required-claims", http.HandlerFunc(s.jwtEcho), requiredClaimsMW)
	excludedMethodMW := s.middleware("jwtauth", jwtauth.New(jwtauth.Config{
		Store:           jwtStore,
		ExcludedMethods: []string{http.MethodPost},
	}))
	app.GET("/tests/jwtauth/excluded-method", http.HandlerFunc(s.jwtEcho), excludedMethodMW)
	app.POST("/tests/jwtauth/excluded-method", http.HandlerFunc(s.jwtEcho), excludedMethodMW)
	includedJWTMiddleware := s.middleware("jwtauth", jwtauth.New(jwtauth.Config{
		Store:         jwtStore,
		IncludedPaths: []string{"/tests/jwtauth/included/"},
	}))
	app.GET("/tests/jwtauth/included/hit", http.HandlerFunc(s.jwtEcho), includedJWTMiddleware)
	app.GET("/tests/jwtauth/included-outside", http.HandlerFunc(s.jwtEcho), includedJWTMiddleware)

	// Idempotency. All routes share a resettable store so /tests/meta/reset
	// gives every case a clean slate.
	idemMW := func(cfg idempotency.Config) zh.MiddlewareFunc {
		cfg.Store = s.idemStore
		return s.middleware("idempotency", idempotency.New(cfg))
	}
	app.POST("/tests/idempotency/required", http.HandlerFunc(s.idemEcho), idemMW(idempotency.Config{Required: true}))
	app.POST("/tests/idempotency/optional", http.HandlerFunc(s.idemEcho), idemMW(idempotency.Config{}))
	app.POST("/tests/idempotency/one", http.HandlerFunc(s.idemEcho), idemMW(idempotency.Config{}))
	app.POST("/tests/idempotency/ttl", http.HandlerFunc(s.idemEcho), idemMW(idempotency.Config{
		TTL: 200 * time.Millisecond,
	}))
	app.POST("/tests/idempotency/concurrent", http.HandlerFunc(s.idemConcurrent), idemMW(idempotency.Config{}))
	app.POST("/tests/idempotency/two", http.HandlerFunc(s.idemEcho), idemMW(idempotency.Config{}))
	app.POST("/tests/idempotency/set-cookie", http.HandlerFunc(s.idemSetCookie), idemMW(idempotency.Config{}))
	app.POST("/tests/idempotency/fail", http.HandlerFunc(s.idemFail), idemMW(idempotency.Config{}))
	app.POST("/tests/idempotency/custom-header", http.HandlerFunc(s.idemEcho), idemMW(idempotency.Config{
		HeaderName: "X-Request-Key",
	}))
	app.POST("/tests/idempotency/excluded", http.HandlerFunc(s.idemEcho), idemMW(idempotency.Config{
		ExcludedPaths: []string{"/tests/idempotency/excluded"},
	}))
	app.GET("/tests/idempotency/get", http.HandlerFunc(s.idemEcho), idemMW(idempotency.Config{}))
	app.POST("/tests/idempotency/get", http.HandlerFunc(s.idemEcho), idemMW(idempotency.Config{}))
	app.PUT("/tests/idempotency/put", http.HandlerFunc(s.idemEcho), idemMW(idempotency.Config{}))
	app.POST("/tests/idempotency/put", http.HandlerFunc(s.idemEcho), idemMW(idempotency.Config{}))
	app.PATCH("/tests/idempotency/patch", http.HandlerFunc(s.idemEcho), idemMW(idempotency.Config{}))
	app.POST("/tests/idempotency/max-body", http.HandlerFunc(s.idemEcho), idemMW(idempotency.Config{
		MaxBodySize: new(int64(16)),
	}))
	app.POST("/tests/idempotency/max-response", http.HandlerFunc(s.idemEcho), idemMW(idempotency.Config{
		MaxResponseSize: new(int64(8)),
	}))
	app.POST("/tests/idempotency/created", http.HandlerFunc(s.idemCreated), idemMW(idempotency.Config{}))
	app.POST("/tests/idempotency/gateway", http.HandlerFunc(s.idemGateway), idemMW(idempotency.Config{}))

	// CSRF. The default cookie is __Host-csrf_token over a secure origin.
	csrfHandler := http.HandlerFunc(s.csrfEcho)
	csrfMW := func(cfg csrf.Config) zh.MiddlewareFunc {
		cfg.HMACKey = []byte(csrfHMACKey)
		return s.middleware("csrf", csrf.New(cfg))
	}
	app.GET("/tests/csrf/protected", csrfHandler, csrfMW(csrf.Config{}))
	app.POST("/tests/csrf/protected", csrfHandler, csrfMW(csrf.Config{}))
	app.HEAD("/tests/csrf/protected", csrfHandler, csrfMW(csrf.Config{}))
	app.OPTIONS("/tests/csrf/protected", csrfHandler, csrfMW(csrf.Config{}))
	app.POST("/tests/csrf/form", csrfHandler, csrfMW(csrf.Config{TokenLookup: "form:csrf_token"}))
	app.POST("/tests/csrf/form-small", csrfHandler, csrfMW(csrf.Config{
		TokenLookup: "form:csrf_token",
		MaxFormSize: 16,
	}))
	app.POST("/tests/csrf/query", csrfHandler, csrfMW(csrf.Config{TokenLookup: "query:csrf_token"}))
	app.GET("/tests/csrf/token-header", csrfHandler, csrfMW(csrf.Config{TokenResponseHeader: "X-CSRF-Token"}))
	app.POST("/tests/csrf/token-header", csrfHandler, csrfMW(csrf.Config{TokenResponseHeader: "X-CSRF-Token"}))
	app.POST("/tests/csrf/excluded", csrfHandler, csrfMW(csrf.Config{
		ExcludedPaths: []string{"/tests/csrf/excluded"},
	}))
	app.GET("/tests/csrf/insecure-cookie", csrfHandler, csrfMW(csrf.Config{CookieSecure: new(false)}))

	// Signed URLs. Static routes do not bind the host or scheme so their
	// precomputed signatures work against the ephemeral test listener.
	signedEcho := http.HandlerFunc(s.signedEcho)
	staticSigned := signedurl.NewSigner(signedurl.Config{
		Secret:     []byte(signedURLSecret),
		BindHost:   new(false),
		BindScheme: new(false),
	})
	app.GET("/tests/signedurl/static", signedEcho, s.middleware("signedurl", staticSigned.Middleware()))
	app.POST("/tests/signedurl/static", signedEcho, s.middleware("signedurl", staticSigned.Middleware()))
	app.GET("/tests/signedurl/query", signedEcho, s.middleware("signedurl", staticSigned.Middleware()))
	boundSigned := signedurl.NewSigner(signedurl.Config{
		Secret:     []byte(signedURLSecret),
		BindHost:   new(true),
		BindScheme: new(true),
	})
	app.GET("/tests/signedurl/bound", signedEcho, s.middleware("signedurl", boundSigned.Middleware()))
	trustedProtoSigned := signedurl.NewSigner(signedurl.Config{
		Secret:              []byte(signedURLSecret),
		BindHost:            new(true),
		BindScheme:          new(true),
		TrustForwardedProto: new(true),
	})
	app.GET("/tests/signedurl/trusted-proto", signedEcho, s.middleware("signedurl", trustedProtoSigned.Middleware()))
	rotatedSigned := signedurl.NewSigner(signedurl.Config{
		Secrets: map[string][]byte{
			"new": []byte(signedURLSecret),
			"old": []byte(signedURLOldSecret),
		},
		ActiveKeyID: "new",
		BindHost:    new(false),
		BindScheme:  new(false),
	})
	app.GET("/tests/signedurl/rotated", signedEcho, s.middleware("signedurl", rotatedSigned.Middleware()))
	leewaySigned := signedurl.NewSigner(signedurl.Config{
		Secret:     []byte(signedURLSecret),
		BindHost:   new(false),
		BindScheme: new(false),
		Leeway:     time.Minute,
	})
	app.GET("/tests/signedurl/leeway", signedEcho, s.middleware("signedurl", leewaySigned.Middleware()))

	// Basic authentication.
	basicEcho := http.HandlerFunc(s.basicAuthEcho)
	basicMW := func(cfg basicauth.Config) zh.MiddlewareFunc {
		return s.middleware("basicauth", basicauth.New(cfg))
	}
	app.GET("/tests/basicauth/basic", basicEcho, basicMW(basicauth.Config{
		Credentials: map[string]string{"alice": "wonderland"},
	}))
	app.GET("/tests/basicauth/colon", basicEcho, basicMW(basicauth.Config{
		Credentials: map[string]string{"alice": "pa:ss"},
	}))
	app.GET("/tests/basicauth/empty-password", basicEcho, basicMW(basicauth.Config{
		Credentials: map[string]string{"alice": ""},
	}))
	app.GET("/tests/basicauth/realm", basicEcho, basicMW(basicauth.Config{
		Realm:       `Probe "Realm" \`,
		Credentials: map[string]string{"alice": "wonderland"},
	}))
	app.GET("/tests/basicauth/excluded", basicEcho, basicMW(basicauth.Config{
		Credentials:   map[string]string{"alice": "wonderland"},
		ExcludedPaths: []string{"/tests/basicauth/excluded"},
	}))
	basicIncludedMW := basicMW(basicauth.Config{
		Credentials:   map[string]string{"alice": "wonderland"},
		IncludedPaths: []string{"/tests/basicauth/included/"},
	})
	app.GET("/tests/basicauth/included/hit", basicEcho, basicIncludedMW)
	app.GET("/tests/basicauth/included-outside", basicEcho, basicIncludedMW)

	// API key authentication.
	apiKeyEcho := http.HandlerFunc(s.apiKeyEcho)
	apiKeys := []apikeyauth.Key{
		{ID: "alice", Secret: "key-alpha", Scopes: []string{"read"}},
		{ID: "bob", Secret: "key-beta", Scopes: []string{"write"}},
	}
	apiKeyMW := func(cfg apikeyauth.Config) zh.MiddlewareFunc {
		return s.middleware("apikeyauth", apikeyauth.New(cfg))
	}
	app.GET("/tests/apikeyauth/header", apiKeyEcho, apiKeyMW(apikeyauth.Config{Keys: apiKeys}))
	app.GET("/tests/apikeyauth/rotated", apiKeyEcho, apiKeyMW(apikeyauth.Config{Keys: []apikeyauth.Key{
		{ID: "alice", Secret: "key-alpha", Scopes: []string{"read"}},
		{ID: "alice", Secret: "key-alpha-old", Scopes: []string{"read"}},
		{ID: "bob", Secret: "key-beta", Scopes: []string{"write"}},
	}}))
	app.GET("/tests/apikeyauth/query", apiKeyEcho, apiKeyMW(apikeyauth.Config{
		Keys:       apiKeys,
		QueryParam: "api_key",
	}))
	app.GET("/tests/apikeyauth/custom-header", apiKeyEcho, apiKeyMW(apikeyauth.Config{
		Keys:       apiKeys,
		HeaderName: "X-Service-Key",
	}))
	app.GET("/tests/apikeyauth/lookup", apiKeyEcho, apiKeyMW(apikeyauth.Config{
		Lookup: func(_ context.Context, presented string) (apikeyauth.Identity, bool, error) {
			switch presented {
			case "lookup-alpha":
				return apikeyauth.Identity{KeyID: "alice", Scopes: []string{"read"}}, true, nil
			case "lookup-error":
				return apikeyauth.Identity{}, false, errors.New("backend unavailable")
			default:
				return apikeyauth.Identity{}, false, nil
			}
		},
	}))
	app.GET("/tests/apikeyauth/excluded", apiKeyEcho, apiKeyMW(apikeyauth.Config{
		Keys:          apiKeys,
		ExcludedPaths: []string{"/tests/apikeyauth/excluded"},
	}))
	apiKeyIncludedMW := apiKeyMW(apikeyauth.Config{
		Keys:          apiKeys,
		IncludedPaths: []string{"/tests/apikeyauth/included/"},
	})
	app.GET("/tests/apikeyauth/included/hit", apiKeyEcho, apiKeyIncludedMW)
	app.GET("/tests/apikeyauth/included-outside", apiKeyEcho, apiKeyIncludedMW)

	// HMAC authentication. The valid route uses a wide skew so the static
	// fixture timestamp stays inside the window; the stale route keeps the
	// default five-minute window.
	hmacKeyEcho := http.HandlerFunc(s.hmacEcho)
	hmacStore := func(accessKeyID string) []string {
		if accessKeyID == "alice" {
			return []string{hmacSecret}
		}
		return nil
	}
	wideSkew := 100 * 365 * 24 * time.Hour
	hmacMW := func(cfg hmacauth.Config) zh.MiddlewareFunc {
		cfg.CredentialStore = hmacStore
		return s.middleware("hmacauth", hmacauth.New(cfg))
	}
	app.GET("/tests/hmacauth/valid", hmacKeyEcho, hmacMW(hmacauth.Config{
		MaxSkew:         wideSkew,
		ClockSkewGrace:  wideSkew,
		RequiredHeaders: []string{"x-timestamp"},
		OptionalHeaders: []string{},
	}))
	app.GET("/tests/hmacauth/stale", hmacKeyEcho, hmacMW(hmacauth.Config{
		RequiredHeaders: []string{"x-timestamp"},
		OptionalHeaders: []string{},
	}))
	app.GET("/tests/hmacauth/unsigned", hmacKeyEcho, hmacMW(hmacauth.Config{
		RequiredHeaders: []string{"x-timestamp"},
	}))
	app.GET("/tests/hmacauth/presigned", hmacKeyEcho, hmacMW(hmacauth.Config{
		RequiredHeaders:    []string{"x-timestamp"},
		OptionalHeaders:    []string{},
		AllowPresignedURLs: true,
		MaxPresignLifetime: wideSkew,
	}))
	app.GET("/tests/hmacauth/excluded", hmacKeyEcho, hmacMW(hmacauth.Config{
		RequiredHeaders: []string{"x-timestamp"},
		OptionalHeaders: []string{},
		ExcludedPaths:   []string{"/tests/hmacauth/excluded"},
	}))
	hmacRotatedStore := func(accessKeyID string) []string {
		if accessKeyID == "alice" {
			return []string{hmacSecret, hmacOldSecret}
		}
		return nil
	}
	app.GET("/tests/hmacauth/rotated", hmacKeyEcho, s.middleware("hmacauth", hmacauth.New(hmacauth.Config{
		CredentialStore: hmacRotatedStore,
		MaxSkew:         wideSkew,
		ClockSkewGrace:  wideSkew,
		RequiredHeaders: []string{"x-timestamp"},
		OptionalHeaders: []string{},
	})))
	app.POST("/tests/hmacauth/method", hmacKeyEcho, hmacMW(hmacauth.Config{
		MaxSkew:         wideSkew,
		ClockSkewGrace:  wideSkew,
		RequiredHeaders: []string{"x-timestamp"},
		OptionalHeaders: []string{},
	}))
	// Mutual TLS client certificate enforcement.
	mtlsEcho := http.HandlerFunc(s.mtlsEcho)
	mtlsMW := func(cfg mtls.Config) zh.MiddlewareFunc {
		return s.middleware("mtls", mtls.New(cfg))
	}
	app.GET("/tests/mtls/protected", mtlsEcho, mtlsMW(mtls.Config{}))
	app.GET("/tests/mtls/excluded", mtlsEcho, mtlsMW(mtls.Config{
		ExcludedPaths: []string{"/tests/mtls/excluded"},
	}))
	mtlsIncludedMW := mtlsMW(mtls.Config{
		IncludedPaths: []string{"/tests/mtls/included/"},
	})
	app.GET("/tests/mtls/included/hit", mtlsEcho, mtlsIncludedMW)
	app.GET("/tests/mtls/included-outside", mtlsEcho, mtlsIncludedMW)
	app.GET("/tests/mtls/custom-status", mtlsEcho, mtlsMW(mtls.Config{
		StatusCode: http.StatusUnauthorized,
		Message:    "certificate needed",
	}))

	caCert, err := TestCA()
	if err != nil {
		panic(err)
	}
	crlEmpty, err := TestCRL("empty")
	if err != nil {
		panic(err)
	}
	crlRevoked, err := TestCRL("revoked")
	if err != nil {
		panic(err)
	}
	crlExpired, err := TestCRL("expired")
	if err != nil {
		panic(err)
	}
	crlIssuers := []*x509.Certificate{caCert}
	app.GET("/tests/mtls/crl-valid", mtlsEcho, mtlsMW(mtls.Config{
		CRL:        crlEmpty,
		CRLIssuers: crlIssuers,
	}))
	app.GET("/tests/mtls/crl-revoked", mtlsEcho, mtlsMW(mtls.Config{
		CRL:        crlRevoked,
		CRLIssuers: crlIssuers,
	}))
	app.GET("/tests/mtls/crl-expired", mtlsEcho, mtlsMW(mtls.Config{
		CRL:        crlExpired,
		CRLIssuers: crlIssuers,
	}))
	app.GET("/tests/mtls/crl-expired-allowed", mtlsEcho, mtlsMW(mtls.Config{
		CRL:             crlExpired,
		CRLIssuers:      crlIssuers,
		AllowExpiredCRL: true,
	}))
}
