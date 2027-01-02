package fixture

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/compress"
	"go.zerohttp.dev/zerohttp/v2/middleware/contentcharset"
	"go.zerohttp.dev/zerohttp/v2/middleware/contentencoding"
	"go.zerohttp.dev/zerohttp/v2/middleware/contenttype"
	"go.zerohttp.dev/zerohttp/v2/middleware/deprecation"
	"go.zerohttp.dev/zerohttp/v2/middleware/digest"
	"go.zerohttp.dev/zerohttp/v2/middleware/etag"
	"go.zerohttp.dev/zerohttp/v2/middleware/jwtauth"
	"go.zerohttp.dev/zerohttp/v2/middleware/mediatype"
	"go.zerohttp.dev/zerohttp/v2/middleware/nocache"
	"go.zerohttp.dev/zerohttp/v2/middleware/prefer"
	"go.zerohttp.dev/zerohttp/v2/middleware/reverseproxy"
	"go.zerohttp.dev/zerohttp/v2/middleware/trailingslash"
)

func (s *State) registerContent(app *zh.Server) {
	// Request content encoding whitelist.
	encodingEcho := http.HandlerFunc(s.encodingEcho)
	encodingMW := func(cfg contentencoding.Config) zh.MiddlewareFunc {
		return s.middleware("contentencoding", contentencoding.New(cfg))
	}
	app.POST("/tests/contentencoding/default", encodingEcho, encodingMW(contentencoding.Config{}))
	app.POST("/tests/contentencoding/br", encodingEcho, encodingMW(contentencoding.Config{
		Encodings: []string{"br"},
	}))
	app.POST("/tests/contentencoding/excluded", encodingEcho, encodingMW(contentencoding.Config{
		ExcludedPaths: []string{"/tests/contentencoding/excluded"},
	}))
	encodingIncludedMW := encodingMW(contentencoding.Config{
		IncludedPaths: []string{"/tests/contentencoding/included/"},
	})
	app.POST("/tests/contentencoding/included/hit", encodingEcho, encodingIncludedMW)
	app.POST("/tests/contentencoding/included-outside", encodingEcho, encodingIncludedMW)

	// Request content type whitelist.
	contentTypeMW := func(cfg contenttype.Config) zh.MiddlewareFunc {
		return s.middleware("contenttype", contenttype.New(cfg))
	}
	contentBody := http.HandlerFunc(s.bodyEcho)
	app.POST("/tests/contenttype/json", contentBody, contentTypeMW(contenttype.Config{
		ContentTypes: []string{"application/json"},
	}))
	app.POST("/tests/contenttype/wildcard", contentBody, contentTypeMW(contenttype.Config{
		ContentTypes: []string{"application/*"},
	}))
	app.POST("/tests/contenttype/suffix", contentBody, contentTypeMW(contenttype.Config{
		ContentTypes: []string{"application/*+json"},
	}))
	app.POST("/tests/contenttype/excluded", contentBody, contentTypeMW(contenttype.Config{
		ContentTypes:  []string{"application/json"},
		ExcludedPaths: []string{"/tests/contenttype/excluded"},
	}))
	contentTypeIncludedMW := contentTypeMW(contenttype.Config{
		ContentTypes:  []string{"application/json"},
		IncludedPaths: []string{"/tests/contenttype/included/"},
	})
	app.POST("/tests/contenttype/included/hit", contentBody, contentTypeIncludedMW)
	app.POST("/tests/contenttype/included-outside", contentBody, contentTypeIncludedMW)

	// Accept negotiation and request content type validation.
	mediaTypeEcho := http.HandlerFunc(s.mediaTypeEcho)
	app.GET("/tests/mediatype/json", mediaTypeEcho, s.middleware("mediatype", mediatype.New(mediatype.Config{
		AllowedTypes:       []string{"application/json"},
		DefaultType:        "application/json",
		ResponseTypeHeader: "X-Response-Type",
	})))
	app.GET("/tests/mediatype/wildcard", mediaTypeEcho, s.middleware("mediatype", mediatype.New(mediatype.Config{
		AllowedTypes:       []string{"application/*"},
		DefaultType:        "application/json",
		ResponseTypeHeader: "X-Response-Type",
	})))
	app.POST("/tests/mediatype/validate", contentBody, s.middleware("mediatype", mediatype.New(mediatype.Config{
		AllowedTypes:        []string{"application/json"},
		ValidateContentType: true,
	})))
	app.GET("/tests/mediatype/excluded", mediaTypeEcho, s.middleware("mediatype", mediatype.New(mediatype.Config{
		AllowedTypes:       []string{"application/json"},
		DefaultType:        "application/json",
		ResponseTypeHeader: "X-Response-Type",
		ExcludedPaths:      []string{"/tests/mediatype/excluded"},
	})))

	// Response compression.
	compressMW := func(cfg compress.Config) zh.MiddlewareFunc {
		return s.middleware("compress", compress.New(cfg))
	}
	app.GET("/tests/compress/json", http.HandlerFunc(s.compressEcho), compressMW(compress.Config{}))
	app.HEAD("/tests/compress/json", http.HandlerFunc(s.compressEcho), compressMW(compress.Config{}))
	app.GET("/tests/compress/png", http.HandlerFunc(s.compressPNG), compressMW(compress.Config{}))
	app.GET("/tests/compress/preencoded", http.HandlerFunc(s.compressPreencoded), compressMW(compress.Config{}))
	app.GET("/tests/compress/error", http.HandlerFunc(s.compressNotFound), compressMW(compress.Config{}))
	app.GET("/tests/compress/gzip-only", http.HandlerFunc(s.compressEcho), compressMW(compress.Config{
		Algorithms: []compress.Algorithm{compress.Gzip},
	}))
	app.GET("/tests/compress/excluded", http.HandlerFunc(s.compressEcho), compressMW(compress.Config{
		ExcludedPaths: []string{"/tests/compress/excluded"},
	}))
	compressIncludedMW := compressMW(compress.Config{
		IncludedPaths: []string{"/tests/compress/included/"},
	})
	app.GET("/tests/compress/included/hit", http.HandlerFunc(s.compressEcho), compressIncludedMW)
	app.GET("/tests/compress/included-outside", http.HandlerFunc(s.compressEcho), compressIncludedMW)

	// Trailing slash handling. Subtree patterns route both slash variants to
	// the middleware so it can canonicalize before the handler.
	slashEcho := http.HandlerFunc(s.slashEcho)
	stripSlashMW := func(cfg trailingslash.Config) zh.MiddlewareFunc {
		if cfg.Action == "" {
			cfg.Action = trailingslash.StripAction
		}
		return s.middleware("trailingslash", trailingslash.New(cfg))
	}
	app.GET("/tests/trailingslash/strip/{rest...}", slashEcho, stripSlashMW(trailingslash.Config{}))
	app.GET("/tests/trailingslash/redirect/{rest...}", slashEcho, s.middleware("trailingslash", trailingslash.New(trailingslash.Config{})))
	app.GET("/tests/trailingslash/prefer/{rest...}", slashEcho, s.middleware("trailingslash", trailingslash.New(trailingslash.Config{
		PreferTrailingSlash: true,
	})))
	app.GET("/tests/trailingslash/code301/{rest...}", slashEcho, s.middleware("trailingslash", trailingslash.New(trailingslash.Config{
		RedirectCode: http.StatusMovedPermanently,
	})))
	app.GET("/tests/trailingslash/excluded/{rest...}", slashEcho, stripSlashMW(trailingslash.Config{
		ExcludedPaths: []string{"/tests/trailingslash/excluded/"},
	}))
	slashIncludedMW := stripSlashMW(trailingslash.Config{
		IncludedPaths: []string{"/tests/trailingslash/included/"},
	})
	app.GET("/tests/trailingslash/included/{rest...}", slashEcho, slashIncludedMW)
	app.GET("/tests/trailingslash/outside/{rest...}", slashEcho, slashIncludedMW)
	app.GET("/tests/trailingslash/auth/{rest...}", http.HandlerFunc(s.jwtEcho),
		s.middleware("trailingslash", trailingslash.New(trailingslash.Config{Action: trailingslash.StripAction})),
		s.middleware("jwtauth", jwtauth.New(jwtauth.Config{Store: s.jwtStore})),
	)

	// ETag generation and conditional requests.
	etagEcho := http.HandlerFunc(s.etagEcho)
	precomputedValidator := func(_ *http.Request) (string, bool) {
		return `"pre-v1"`, true
	}
	app.GET("/tests/etag/default", etagEcho, s.middleware("etag", etag.New()))
	app.GET("/tests/etag/dated", http.HandlerFunc(s.etagDatedEcho), s.middleware("etag", etag.New()))
	app.GET("/tests/etag/gone", http.HandlerFunc(s.etagDatedGone), s.middleware("etag", etag.New()))
	app.GET("/tests/etag/weak", etagEcho, s.middleware("etag", etag.New(etag.Config{Weak: new(true)})))
	app.GET("/tests/etag/md5", etagEcho, s.middleware("etag", etag.New(etag.Config{Algorithm: etag.MD5})))
	app.GET("/tests/etag/precomputed", etagEcho, s.middleware("etag", etag.New(etag.Config{
		Validator: precomputedValidator,
	})))
	app.GET("/tests/etag/vary", etagEcho, s.middleware("etag", etag.New(etag.Config{
		Validator: precomputedValidator,
		// The second entry duplicates the first case-insensitively, so a
		// correct Vary set contains each field name once.
		Vary: []string{"Accept-Encoding", "accept-encoding", "Authorization"},
	})))
	app.GET("/tests/etag/notfound", http.HandlerFunc(s.etagNotFound), s.middleware("etag", etag.New()))
	app.POST("/tests/etag/post", etagEcho, s.middleware("etag", etag.New()))
	app.GET("/tests/etag/excluded", etagEcho, s.middleware("etag", etag.New(etag.Config{
		ExcludedPaths: []string{"/tests/etag/excluded"},
	})))
	etagIncludedMW := s.middleware("etag", etag.New(etag.Config{
		IncludedPaths: []string{"/tests/etag/included/"},
	}))
	app.GET("/tests/etag/included/hit", etagEcho, etagIncludedMW)
	app.GET("/tests/etag/included-outside", etagEcho, etagIncludedMW)

	// No-cache response headers and validator suppression.
	noCacheEcho := http.HandlerFunc(s.noCacheEcho)
	app.GET("/tests/nocache/default", noCacheEcho, s.middleware("nocache", nocache.New()))
	app.GET("/tests/nocache/custom", noCacheEcho, s.middleware("nocache", nocache.New(nocache.Config{
		Headers: map[string]string{
			"Cache-Control": "no-store",
			"X-Custom":      "on",
		},
		ETagHeaders: []string{"ETag"},
	})))
	app.GET("/tests/nocache/excluded", noCacheEcho, s.middleware("nocache", nocache.New(nocache.Config{
		ExcludedPaths: []string{"/tests/nocache/excluded"},
	})))
	noCacheIncludedMW := s.middleware("nocache", nocache.New(nocache.Config{
		IncludedPaths: []string{"/tests/nocache/included/"},
	}))
	app.GET("/tests/nocache/included/hit", noCacheEcho, noCacheIncludedMW)
	app.GET("/tests/nocache/included-outside", noCacheEcho, noCacheIncludedMW)
	// Response digests (RFC 9530).
	digestEcho := func(body string, headers map[string]string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			for name, value := range headers {
				w.Header().Set(name, value)
			}
			if w.Header().Get("Content-Type") == "" {
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			}
			_, _ = io.WriteString(w, body)
		}
	}
	digestMW := func(cfg digest.Config) zh.MiddlewareFunc {
		return s.middleware("digest", digest.New(cfg))
	}
	app.GET("/tests/digest/default", digestEcho("digest-body", nil), digestMW(digest.Config{}))
	app.HEAD("/tests/digest/default", digestEcho("digest-body", nil), digestMW(digest.Config{}))
	app.GET("/tests/digest/sha512", digestEcho("digest-body", nil), digestMW(digest.Config{
		Algorithms: []digest.Algorithm{digest.SHA256, digest.SHA512},
	}))
	app.GET("/tests/digest/sha512-only", digestEcho("digest-body", nil), digestMW(digest.Config{
		Algorithms: []digest.Algorithm{digest.SHA512},
	}))
	app.GET("/tests/digest/content-only", digestEcho("digest-body", nil), digestMW(digest.Config{
		Fields: []digest.Field{digest.ContentDigest},
	}))
	app.GET("/tests/digest/repr-only", digestEcho("digest-body", nil), digestMW(digest.Config{
		Fields: []digest.Field{digest.ReprDigest},
	}))
	app.GET("/tests/digest/precomputed", digestEcho("digest-body", map[string]string{
		"Content-Digest": "sha-256=:AAAA:",
	}), digestMW(digest.Config{}))
	app.GET("/tests/digest/encoded", digestEcho("digest-body", map[string]string{
		"Content-Encoding": "identity",
	}), digestMW(digest.Config{}))
	app.GET("/tests/digest/no-content", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}), digestMW(digest.Config{}))
	app.GET("/tests/digest/not-modified", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotModified)
	}), digestMW(digest.Config{}))
	app.GET("/tests/digest/excluded", digestEcho("digest-body", nil), digestMW(digest.Config{
		ExcludedPaths: []string{"/tests/digest/excluded"},
	}))
	digestIncludedMW := digestMW(digest.Config{
		IncludedPaths: []string{"/tests/digest/included/"},
	})
	app.GET("/tests/digest/included/hit", digestEcho("digest-body", nil), digestIncludedMW)
	app.GET("/tests/digest/included-outside", digestEcho("digest-body", nil), digestIncludedMW)
	app.GET("/tests/digest/oversized", digestEcho("oversized-digest-body", nil), digestMW(digest.Config{
		MaxBufferSize: new(int64(8)),
	}))
	app.GET("/tests/digest/event-stream", digestEcho("digest-body", map[string]string{
		"Content-Type": "text/event-stream",
	}), digestMW(digest.Config{}))
	// Request charset allowlist.
	charsetEcho := http.HandlerFunc(s.ok)
	charsetMW := func(cfg contentcharset.Config) zh.MiddlewareFunc {
		return s.middleware("contentcharset", contentcharset.New(cfg))
	}
	app.POST("/tests/contentcharset/default", charsetEcho, charsetMW(contentcharset.Config{}))
	app.POST("/tests/contentcharset/custom", charsetEcho, charsetMW(contentcharset.Config{
		Charsets: []string{"utf-8", "iso-8859-1"},
	}))
	app.POST("/tests/contentcharset/excluded", charsetEcho, charsetMW(contentcharset.Config{
		Charsets:      []string{"utf-8", "iso-8859-1"},
		ExcludedPaths: []string{"/tests/contentcharset/excluded"},
	}))
	charsetIncludedMW := charsetMW(contentcharset.Config{
		Charsets:      []string{"utf-8", "iso-8859-1"},
		IncludedPaths: []string{"/tests/contentcharset/included/"},
	})
	app.POST("/tests/contentcharset/included/hit", charsetEcho, charsetIncludedMW)
	app.POST("/tests/contentcharset/included-outside", charsetEcho, charsetIncludedMW)

	// Prefer header parsing and Preference-Applied.
	preferEcho := http.HandlerFunc(s.preferEcho)
	preferMW := func(cfg prefer.Config) zh.MiddlewareFunc {
		return s.middleware("prefer", prefer.New(cfg))
	}
	app.GET("/tests/prefer/default", preferEcho, preferMW(prefer.Config{}))
	app.GET("/tests/prefer/excluded", preferEcho, preferMW(prefer.Config{
		ExcludedPaths: []string{"/tests/prefer/excluded"},
	}))
	preferIncludedMW := preferMW(prefer.Config{
		IncludedPaths: []string{"/tests/prefer/included/"},
	})
	app.GET("/tests/prefer/included/hit", preferEcho, preferIncludedMW)
	app.GET("/tests/prefer/included-outside", preferEcho, preferIncludedMW)

	// Deprecation, Sunset, and Link response headers.
	deprecationEcho := http.HandlerFunc(s.ok)
	deprecatedAt := time.Unix(1700000000, 0).UTC()
	deprecationMW := func(cfg deprecation.Config) zh.MiddlewareFunc {
		return s.middleware("deprecation", deprecation.New(cfg))
	}
	app.GET("/tests/deprecation/default", deprecationEcho, deprecationMW(deprecation.Config{
		Deprecation: deprecatedAt,
		Sunset:      deprecatedAt,
		Link:        "https://example.com/deprecation",
	}))
	app.GET("/tests/deprecation/partial", deprecationEcho, deprecationMW(deprecation.Config{
		Sunset: deprecatedAt,
	}))
	app.GET("/tests/deprecation/empty", deprecationEcho, deprecationMW(deprecation.Config{}))
	app.GET("/tests/deprecation/only-deprecation", deprecationEcho, deprecationMW(deprecation.Config{
		Deprecation: deprecatedAt,
	}))
	app.GET("/tests/deprecation/only-link", deprecationEcho, deprecationMW(deprecation.Config{
		Link: "https://example.com/deprecation",
	}))
	app.GET("/tests/deprecation/excluded", deprecationEcho, deprecationMW(deprecation.Config{
		Deprecation:   deprecatedAt,
		ExcludedPaths: []string{"/tests/deprecation/excluded"},
	}))
	deprecationIncludedMW := deprecationMW(deprecation.Config{
		Deprecation:   deprecatedAt,
		IncludedPaths: []string{"/tests/deprecation/included/"},
	})
	app.GET("/tests/deprecation/included/hit", deprecationEcho, deprecationIncludedMW)
	app.GET("/tests/deprecation/included-outside", deprecationEcho, deprecationIncludedMW)

	// Reverse proxy with an in-process upstream so cases observe what the
	// upstream receives without opening a second listener.
	proxyNext := http.HandlerFunc(s.ok)
	proxyTransport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		recorder := httptest.NewRecorder()
		s.proxyEcho(recorder, r)
		return recorder.Result(), nil
	})
	proxyMW := func(cfg reverseproxy.Config) zh.MiddlewareFunc {
		if cfg.Target == "" {
			cfg.Target = "http://upstream.invalid"
		}
		if cfg.Transport == nil {
			cfg.Transport = proxyTransport
		}
		return s.middleware("reverseproxy", reverseproxy.New(cfg))
	}
	app.GET("/tests/reverseproxy/default", proxyNext, proxyMW(reverseproxy.Config{}))
	// The echo transport completes a 101 handshake over a duplex pipe so the
	// proxy's upgrade tunneling is exercised without a second listener.
	upgradeTransport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		clientConn, upstreamConn := net.Pipe()
		go func() {
			defer func() { _ = upstreamConn.Close() }()
			buf := make([]byte, 1024)
			for {
				n, err := upstreamConn.Read(buf)
				if n > 0 {
					if _, writeErr := upstreamConn.Write(buf[:n]); writeErr != nil {
						return
					}
				}
				if err != nil {
					return
				}
			}
		}()
		return &http.Response{
			Status:     "101 Switching Protocols",
			StatusCode: http.StatusSwitchingProtocols,
			Proto:      "HTTP/1.1",
			ProtoMajor: 1,
			ProtoMinor: 1,
			Header: http.Header{
				"Connection": []string{"Upgrade"},
				"Upgrade":    []string{"secprobe-echo"},
			},
			Body:          clientConn,
			ContentLength: -1,
			Request:       r,
		}, nil
	})
	app.GET("/tests/reverseproxy/upgrade", proxyNext, proxyMW(reverseproxy.Config{Transport: upgradeTransport}))
	app.GET("/tests/reverseproxy/forwarded", proxyNext, proxyMW(reverseproxy.Config{}))
	app.GET("/tests/reverseproxy/no-forwarded", proxyNext, proxyMW(reverseproxy.Config{
		ForwardHeaders: new(false),
	}))
	app.GET("/tests/reverseproxy/strip-prefix/target", proxyNext, proxyMW(reverseproxy.Config{
		StripPrefix: "/tests/reverseproxy/strip-prefix",
	}))
	app.GET("/tests/reverseproxy/add-prefix", proxyNext, proxyMW(reverseproxy.Config{
		AddPrefix: "/v2",
	}))
	app.GET("/tests/reverseproxy/rewrite/child", proxyNext, proxyMW(reverseproxy.Config{
		Rewrites: []reverseproxy.RewriteRule{{
			Pattern:     "/tests/reverseproxy/rewrite/*",
			Replacement: "/rewritten/$1",
		}},
	}))
	app.GET("/tests/reverseproxy/query", proxyNext, proxyMW(reverseproxy.Config{
		Target: "http://upstream.invalid?tenant=config",
	}))
	app.GET("/tests/reverseproxy/headers", proxyNext, proxyMW(reverseproxy.Config{
		SetHeaders:    map[string]string{"X-Added": "yes"},
		RemoveHeaders: []string{"X-Internal"},
	}))
	app.GET("/tests/reverseproxy/hop-request", proxyNext, proxyMW(reverseproxy.Config{}))
	app.GET("/tests/reverseproxy/hop-response", proxyNext, proxyMW(reverseproxy.Config{}))
	app.GET("/tests/reverseproxy/invalid/{rest...}", proxyNext, proxyMW(reverseproxy.Config{}))
	app.GET("/tests/reverseproxy/error", proxyNext, proxyMW(reverseproxy.Config{
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("upstream unavailable")
		}),
	}))
	app.POST("/tests/reverseproxy/body", proxyNext, proxyMW(reverseproxy.Config{}))
}
