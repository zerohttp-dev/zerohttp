package fixture

import (
	"net/http"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/basicauth"
	"go.zerohttp.dev/zerohttp/v2/middleware/cors"
	"go.zerohttp.dev/zerohttp/v2/middleware/host"
	"go.zerohttp.dev/zerohttp/v2/middleware/ratelimit"
	"go.zerohttp.dev/zerohttp/v2/middleware/realip"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestbodysize"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestid"
	"go.zerohttp.dev/zerohttp/v2/middleware/securityheaders"
	"go.zerohttp.dev/zerohttp/v2/middleware/trailingslash"
)

func (s *State) registerCore(app *zh.Server) {
	// CORS. The explicit route rejects TRACE; the wildcard route echoes the
	// requested method and headers when credentials are in use.
	explicitCORS := s.middleware("cors", cors.New(cors.Config{
		AllowedOrigins:   []string{"https://app.example", "https://example.com"},
		AllowedMethods:   []string{http.MethodGet, http.MethodPost, http.MethodOptions},
		AllowedHeaders:   []string{"Content-Type"},
		AllowCredentials: true,
		MaxAge:           new(3600),
	}))
	wildcardCORS := s.middleware("cors", cors.New(cors.Config{
		AllowedOrigins:   []string{"https://app.example", "https://example.com"},
		AllowedMethods:   []string{"*"},
		AllowedHeaders:   []string{"*"},
		AllowCredentials: true,
		MaxAge:           new(3600),
	}))
	corsEcho := http.HandlerFunc(s.corsEcho)
	app.GET("/tests/cors/explicit/echo", corsEcho, explicitCORS)
	app.OPTIONS("/tests/cors/explicit/echo", corsEcho, explicitCORS)
	app.GET("/tests/cors/wildcard/echo", corsEcho, wildcardCORS)
	app.OPTIONS("/tests/cors/wildcard/echo", corsEcho, wildcardCORS)
	defaultCORS := s.middleware("cors", cors.New())
	app.GET("/tests/cors/default/echo", corsEcho, defaultCORS)
	app.OPTIONS("/tests/cors/default/echo", corsEcho, defaultCORS)
	nullCORS := s.middleware("cors", cors.New(cors.Config{
		AllowedOrigins: []string{"null"},
	}))
	app.GET("/tests/cors/null/echo", corsEcho, nullCORS)
	app.OPTIONS("/tests/cors/null/echo", corsEcho, nullCORS)
	exposedCORS := s.middleware("cors", cors.New(cors.Config{
		AllowedOrigins: []string{"https://app.example"},
		ExposedHeaders: []string{"X-Request-Id", "X-RateLimit-Remaining"},
	}))
	app.GET("/tests/cors/exposed/echo", corsEcho, exposedCORS)
	passthroughCORS := s.middleware("cors", cors.New(cors.Config{
		AllowedOrigins:     []string{"https://app.example"},
		AllowedMethods:     []string{http.MethodGet, http.MethodPost, http.MethodOptions},
		AllowedHeaders:     []string{"Content-Type"},
		AllowCredentials:   true,
		MaxAge:             new(3600),
		OptionsPassthrough: true,
	}))
	app.OPTIONS("/tests/cors/passthrough/echo", corsEcho, passthroughCORS)
	funcCORS := s.middleware("cors", cors.New(cors.Config{
		AllowOriginFunc: func(origin string) bool {
			return origin == "https://func.example"
		},
	}))
	app.GET("/tests/cors/func/echo", corsEcho, funcCORS)
	app.OPTIONS("/tests/cors/func/echo", corsEcho, funcCORS)
	excludedCORS := s.middleware("cors", cors.New(cors.Config{
		AllowedOrigins: []string{"https://app.example"},
		ExcludedPaths:  []string{"/tests/cors/excluded/echo"},
	}))
	app.GET("/tests/cors/excluded/echo", corsEcho, excludedCORS)
	includedCORS := s.middleware("cors", cors.New(cors.Config{
		AllowedOrigins: []string{"https://app.example"},
		IncludedPaths:  []string{"/tests/cors/included/"},
	}))
	app.GET("/tests/cors/included/echo", corsEcho, includedCORS)
	app.GET("/tests/cors/included-outside", corsEcho, includedCORS)

	// Security headers. HSTS is configured on every route so the spoofed-proto
	// case proves the trust gate rather than a missing policy.
	defaultHeaders := s.middleware("securityheaders", securityheaders.New(securityheaders.Config{
		StrictTransportSecurity: securityheaders.StrictTransportSecurity{MaxAge: 31536000},
	}))
	trustedProtoHeaders := s.middleware("securityheaders", securityheaders.New(securityheaders.Config{
		StrictTransportSecurity: securityheaders.StrictTransportSecurity{MaxAge: 31536000},
		TrustForwardedProto:     new(true),
	}))
	nonceHeaders := s.middleware("securityheaders", securityheaders.New(securityheaders.Config{
		ContentSecurityPolicy:             "default-src 'self'; script-src 'self' 'nonce-{{nonce}}'",
		ContentSecurityPolicyNonceEnabled: true,
	}))
	fullHSTSHeaders := s.middleware("securityheaders", securityheaders.New(securityheaders.Config{
		StrictTransportSecurity: securityheaders.StrictTransportSecurity{
			MaxAge:            31536000,
			IncludeSubdomains: true,
			PreloadEnabled:    true,
		},
		TrustForwardedProto: new(true),
	}))
	includeHSTSHeaders := s.middleware("securityheaders", securityheaders.New(securityheaders.Config{
		StrictTransportSecurity: securityheaders.StrictTransportSecurity{
			MaxAge:            31536000,
			IncludeSubdomains: true,
		},
		TrustForwardedProto: new(true),
	}))
	preloadHSTSHeaders := s.middleware("securityheaders", securityheaders.New(securityheaders.Config{
		StrictTransportSecurity: securityheaders.StrictTransportSecurity{
			MaxAge:         31536000,
			PreloadEnabled: true,
		},
		TrustForwardedProto: new(true),
	}))
	customHeaders := s.middleware("securityheaders", securityheaders.New(securityheaders.Config{
		Server:                    "fixture-server",
		ReferrerPolicy:            "strict-origin-when-cross-origin",
		XFrameOptions:             "SAMEORIGIN",
		CrossOriginResourcePolicy: "cross-origin",
		PermissionsPolicy:         "camera=(), microphone=()",
	}))
	reportOnlyNonceHeaders := s.middleware("securityheaders", securityheaders.New(securityheaders.Config{
		ContentSecurityPolicy:             "script-src 'self' 'nonce-{{nonce}}'",
		ContentSecurityPolicyReportOnly:   true,
		ContentSecurityPolicyNonceEnabled: true,
	}))
	reportOnlyHeaders := s.middleware("securityheaders", securityheaders.New(securityheaders.Config{
		ContentSecurityPolicy:           "default-src 'none'",
		ContentSecurityPolicyReportOnly: true,
	}))
	app.GET("/tests/securityheaders/default", http.HandlerFunc(s.ok), defaultHeaders)
	app.GET("/tests/securityheaders/trusted-proto", http.HandlerFunc(s.ok), trustedProtoHeaders)
	app.GET("/tests/securityheaders/nonce", http.HandlerFunc(s.nonceEcho), nonceHeaders)
	hstsDisabledHeaders := s.middleware("securityheaders", securityheaders.New(securityheaders.Config{
		TrustForwardedProto: new(true),
	}))
	disabledHeaderHeaders := s.middleware("securityheaders", securityheaders.New(securityheaders.Config{
		DisableHeaders: []string{"X-Frame-Options"},
	}))
	excludedHeaders := s.middleware("securityheaders", securityheaders.New(securityheaders.Config{
		ExcludedPaths: []string{"/tests/securityheaders/excluded"},
	}))
	disableCaseHeaders := s.middleware("securityheaders", securityheaders.New(securityheaders.Config{
		StrictTransportSecurity: securityheaders.StrictTransportSecurity{MaxAge: 31536000},
		TrustForwardedProto:     new(true),
		DisableHeaders:          []string{"x-frame-options", "strict-transport-security"},
	}))
	includedHeaders := s.middleware("securityheaders", securityheaders.New(securityheaders.Config{
		IncludedPaths: []string{"/tests/securityheaders/included/"},
	}))
	app.GET("/tests/securityheaders/hsts-full", http.HandlerFunc(s.ok), fullHSTSHeaders)
	app.GET("/tests/securityheaders/hsts-include", http.HandlerFunc(s.ok), includeHSTSHeaders)
	app.GET("/tests/securityheaders/hsts-preload", http.HandlerFunc(s.ok), preloadHSTSHeaders)
	app.GET("/tests/securityheaders/custom", http.HandlerFunc(s.ok), customHeaders)
	app.GET("/tests/securityheaders/nonce-report-only", http.HandlerFunc(s.nonceEcho), reportOnlyNonceHeaders)
	app.GET("/tests/securityheaders/report-only", http.HandlerFunc(s.ok), reportOnlyHeaders)
	app.GET("/tests/securityheaders/hsts-disabled", http.HandlerFunc(s.ok), hstsDisabledHeaders)
	app.GET("/tests/securityheaders/disabled-header", http.HandlerFunc(s.ok), disabledHeaderHeaders)
	app.GET("/tests/securityheaders/excluded", http.HandlerFunc(s.ok), excludedHeaders)
	app.GET("/tests/securityheaders/disable-case", http.HandlerFunc(s.ok), disableCaseHeaders)
	app.GET("/tests/securityheaders/included/yes", http.HandlerFunc(s.ok), includedHeaders)
	app.GET("/tests/securityheaders/included-outside", http.HandlerFunc(s.ok), includedHeaders)
	// Host validation.
	app.GET(
		"/tests/host/exact",
		http.HandlerFunc(s.hostEcho),
		s.middleware("host", host.New(host.Config{AllowedHosts: []string{"example.com"}})),
	)
	app.GET(
		"/tests/host/strict",
		http.HandlerFunc(s.hostEcho),
		s.middleware("host", host.New(host.Config{
			AllowedHosts: []string{"example.com"},
			StrictPort:   true,
			Port:         8080,
		})),
	)
	app.GET(
		"/tests/host/malformed",
		http.HandlerFunc(s.hostEcho),
		s.middleware("host", host.New(host.Config{AllowedHosts: []string{"example.com"}})),
	)
	app.GET(
		"/tests/host/wildcard",
		http.HandlerFunc(s.hostEcho),
		s.middleware("host", host.New(host.Config{AllowedHosts: []string{"*"}})),
	)
	app.GET(
		"/tests/host/subdomains",
		http.HandlerFunc(s.hostEcho),
		s.middleware("host", host.New(host.Config{
			AllowedHosts:    []string{"example.com"},
			AllowSubdomains: true,
		})),
	)
	app.GET(
		"/tests/host/allowed-port",
		http.HandlerFunc(s.hostEcho),
		s.middleware("host", host.New(host.Config{AllowedHosts: []string{"example.com:8080"}})),
	)
	app.GET(
		"/tests/host/ipv6",
		http.HandlerFunc(s.hostEcho),
		s.middleware("host", host.New(host.Config{AllowedHosts: []string{"::1"}})),
	)
	app.GET(
		"/tests/host/excluded",
		http.HandlerFunc(s.hostEcho),
		s.middleware("host", host.New(host.Config{
			AllowedHosts:  []string{"example.com"},
			ExcludedPaths: []string{"/tests/host/excluded"},
		})),
	)
	app.GET(
		"/tests/host/multiple",
		http.HandlerFunc(s.hostEcho),
		s.middleware("host", host.New(host.Config{AllowedHosts: []string{"example.com", "api.example.net"}})),
	)
	app.GET(
		"/tests/host/ipv6-strict",
		http.HandlerFunc(s.hostEcho),
		s.middleware("host", host.New(host.Config{
			AllowedHosts: []string{"::1"},
			StrictPort:   true,
			Port:         8080,
		})),
	)
	includedHostMW := s.middleware("host", host.New(host.Config{
		AllowedHosts:  []string{"example.com"},
		IncludedPaths: []string{"/tests/host/included/"},
	}))
	app.GET("/tests/host/included/hit", http.HandlerFunc(s.hostEcho), includedHostMW)
	app.GET("/tests/host/included-outside", http.HandlerFunc(s.hostEcho), includedHostMW)

	// Real IP extraction. The integration test connects from 127.0.0.1, so the
	// default route deliberately does not trust that peer.
	app.GET(
		"/tests/realip/default",
		http.HandlerFunc(s.realIPEcho),
		s.middleware("realip", realip.New(realip.Config{TrustedProxies: []string{"10.0.0.0/8"}})),
	)
	app.GET(
		"/tests/realip/trusted",
		http.HandlerFunc(s.realIPEcho),
		s.middleware("realip", realip.New(realip.Config{
			TrustedProxies: []string{"127.0.0.1", "10.0.0.0/8"},
		})),
	)
	app.GET(
		"/tests/realip/xreal",
		http.HandlerFunc(s.realIPEcho),
		s.middleware("realip", realip.New(realip.Config{
			TrustedProxies: []string{"127.0.0.1"},
			TrustedHeader:  "X-Real-IP",
		})),
	)
	app.GET(
		"/tests/realip/x-forwarded",
		http.HandlerFunc(s.realIPEcho),
		s.middleware("realip", realip.New(realip.Config{
			TrustedProxies: []string{"127.0.0.1"},
			TrustedHeader:  "X-Forwarded",
		})),
	)
	app.GET(
		"/tests/realip/forwarded-header",
		http.HandlerFunc(s.realIPEcho),
		s.middleware("realip", realip.New(realip.Config{
			TrustedProxies: []string{"127.0.0.1"},
			TrustedHeader:  "Forwarded",
		})),
	)
	// Framing header echo. This route has no middleware so parser-level cases
	// stay independent of any group that the negative control disables.
	app.GET("/tests/framing/header-echo", http.HandlerFunc(s.framingEcho))
	app.GET("/tests/framing/trailer", http.HandlerFunc(s.framingTrailer))

	// Cross-middleware ordering. These attach middleware unconditionally so a
	// negative control run for one component does not leak failures into the
	// ordering group.
	orderingOK := http.HandlerFunc(s.ok)
	orderingAuth := basicauth.New(basicauth.Config{
		Credentials: map[string]string{"alice": "wonderland"},
	})
	orderingCORS := cors.New(cors.Config{
		AllowedOrigins: []string{"https://app.example"},
		AllowedMethods: []string{http.MethodGet, http.MethodPost, http.MethodOptions},
		AllowedHeaders: []string{"Content-Type"},
		MaxAge:         new(3600),
	})
	app.OPTIONS("/tests/ordering/preflight", orderingOK, orderingCORS, orderingAuth)
	app.GET("/tests/ordering/preflight", orderingOK, orderingCORS, orderingAuth)
	app.GET(
		"/tests/ordering/trailing-slash/{rest...}",
		orderingOK,
		trailingslash.New(trailingslash.Config{}),
		orderingAuth,
	)
	app.POST(
		"/tests/ordering/body-limit",
		orderingOK,
		requestbodysize.New(requestbodysize.Config{MaxBytes: 64}),
		orderingAuth,
	)

	// Header and redirect middleware set their output before authentication
	// runs, so rejection responses still carry the headers a client needs.
	app.GET("/tests/ordering/auth-securityheaders", orderingOK, securityheaders.New(securityheaders.Config{}), orderingAuth)
	app.GET("/tests/ordering/auth-cors", orderingOK, orderingCORS, orderingAuth)

	// A request ID is attached before rate limiting, so even a rejection is
	// traceable. Authentication runs after the limiter, so failures consume
	// quota.
	requestIDStore := newResetRateStore(ratelimit.FixedWindow, time.Hour, 2)
	s.rateStores = append(s.rateStores, requestIDStore)
	app.GET(
		"/tests/ordering/requestid-rate-limit",
		orderingOK,
		requestid.New(requestid.Config{}),
		ratelimit.New(ratelimit.Config{
			Algorithm: ratelimit.FixedWindow,
			Rate:      2,
			Window:    time.Hour,
			Store:     requestIDStore,
		}),
		orderingAuth,
	)

	// Authentication is outermost, so an unauthenticated request is rejected
	// instead of being redirected by the canonicalizer.
	app.GET(
		"/tests/ordering/auth-first/{rest...}",
		orderingOK,
		orderingAuth,
		trailingslash.New(trailingslash.Config{}),
	)

	// Failed authentication attempts consume the same quota as successful
	// ones, so a brute-force client cannot retry without limit. Middleware is
	// unconditional, like the other ordering routes.
	authFailureStore := newResetRateStore(ratelimit.FixedWindow, time.Hour, 2)
	s.rateStores = append(s.rateStores, authFailureStore)
	app.GET(
		"/tests/ordering/auth-rate-limit",
		http.HandlerFunc(s.basicAuthEcho),
		ratelimit.New(ratelimit.Config{
			Algorithm: ratelimit.FixedWindow,
			Rate:      2,
			Window:    time.Hour,
			Store:     authFailureStore,
		}),
		orderingAuth,
	)
}
