package fixture

import (
	"net/http"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/ratelimit"
	"go.zerohttp.dev/zerohttp/v2/middleware/realip"
	recovermw "go.zerohttp.dev/zerohttp/v2/middleware/recover"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestbodysize"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestid"
	"go.zerohttp.dev/zerohttp/v2/middleware/setheader"
	"go.zerohttp.dev/zerohttp/v2/middleware/timeout"
	"go.zerohttp.dev/zerohttp/v2/middleware/value"
)

func (s *State) registerTraffic(app *zh.Server) {
	// Request body size.
	app.POST(
		"/tests/requestbodysize/limit64",
		http.HandlerFunc(s.bodyEcho),
		s.middleware("requestbodysize", requestbodysize.New(requestbodysize.Config{MaxBytes: 64})),
	)
	app.POST(
		"/tests/requestbodysize/excluded",
		http.HandlerFunc(s.bodyEcho),
		s.middleware("requestbodysize", requestbodysize.New(requestbodysize.Config{
			MaxBytes:      64,
			ExcludedPaths: []string{"/tests/requestbodysize/excluded"},
		})),
	)
	app.POST(
		"/tests/requestbodysize/excluded/child",
		http.HandlerFunc(s.bodyEcho),
		s.middleware("requestbodysize", requestbodysize.New(requestbodysize.Config{
			MaxBytes:      64,
			ExcludedPaths: []string{"/tests/requestbodysize/excluded"},
		})),
	)
	includedSizeMW := s.middleware("requestbodysize", requestbodysize.New(requestbodysize.Config{
		MaxBytes:      64,
		IncludedPaths: []string{"/tests/requestbodysize/included/"},
	}))
	app.POST("/tests/requestbodysize/included/hit", http.HandlerFunc(s.bodyEcho), includedSizeMW)
	app.POST("/tests/requestbodysize/included-outside", http.HandlerFunc(s.bodyEcho), includedSizeMW)
	app.POST(
		"/tests/requestbodysize/excluded-prefix/child",
		http.HandlerFunc(s.bodyEcho),
		s.middleware("requestbodysize", requestbodysize.New(requestbodysize.Config{
			MaxBytes:      64,
			ExcludedPaths: []string{"/tests/requestbodysize/excluded-prefix/"},
		})),
	)
	app.POST(
		"/tests/requestbodysize/excluded-prefix",
		http.HandlerFunc(s.bodyEcho),
		s.middleware("requestbodysize", requestbodysize.New(requestbodysize.Config{
			MaxBytes:      64,
			ExcludedPaths: []string{"/tests/requestbodysize/excluded-prefix/"},
		})),
	)
	app.POST(
		"/tests/requestbodysize/wild/child",
		http.HandlerFunc(s.bodyEcho),
		s.middleware("requestbodysize", requestbodysize.New(requestbodysize.Config{
			MaxBytes:      64,
			ExcludedPaths: []string{"/tests/requestbodysize/wild/*"},
		})),
	)
	app.GET(
		"/tests/requestbodysize/limit64-get",
		http.HandlerFunc(s.bodyEcho),
		s.middleware("requestbodysize", requestbodysize.New(requestbodysize.Config{MaxBytes: 64})),
	)
	// Rate limiting. Every route gets its own resettable fixed-window store
	// with a small quota and a long window so cases are deterministic.
	rateMW := func(cfg ratelimit.Config) zh.MiddlewareFunc {
		if cfg.Rate == 0 {
			cfg.Rate = 2
		}
		if cfg.Window == 0 {
			cfg.Window = time.Hour
		}
		if cfg.Algorithm == "" {
			cfg.Algorithm = ratelimit.FixedWindow
		}
		store := newResetRateStore(cfg.Algorithm, cfg.Window, cfg.Rate)
		s.rateStores = append(s.rateStores, store)
		cfg.Store = store
		return s.middleware("ratelimit", ratelimit.New(cfg))
	}
	rateEcho := http.HandlerFunc(s.rateEcho)
	app.GET("/tests/ratelimit/standard", rateEcho, rateMW(ratelimit.Config{PolicyName: "probe"}))
	app.GET("/tests/ratelimit/legacy", rateEcho, rateMW(ratelimit.Config{HeaderStyle: ratelimit.HeaderStyleLegacy}))
	app.GET("/tests/ratelimit/both", rateEcho, rateMW(ratelimit.Config{HeaderStyle: ratelimit.HeaderStyleBoth}))
	app.GET("/tests/ratelimit/no-headers", rateEcho, rateMW(ratelimit.Config{IncludeHeaders: new(false)}))
	app.GET("/tests/ratelimit/key-header", rateEcho, rateMW(ratelimit.Config{
		KeyExtractor: ratelimit.HeaderKeyExtractor("X-Client"),
	}))
	app.GET("/tests/ratelimit/custom-status", rateEcho, rateMW(ratelimit.Config{
		StatusCode: http.StatusServiceUnavailable,
		Message:    "Slow down",
	}))
	app.GET("/tests/ratelimit/excluded", rateEcho, rateMW(ratelimit.Config{
		ExcludedPaths: []string{"/tests/ratelimit/excluded"},
	}))
	rateIncludedMW := rateMW(ratelimit.Config{
		IncludedPaths: []string{"/tests/ratelimit/included/"},
	})
	app.GET("/tests/ratelimit/included/hit", rateEcho, rateIncludedMW)
	app.GET("/tests/ratelimit/included-outside", rateEcho, rateIncludedMW)
	app.GET("/tests/ratelimit/realip-order", rateEcho,
		s.middleware("realip", realip.New(realip.Config{TrustedProxies: []string{"10.0.0.0/8"}})),
		rateMW(ratelimit.Config{}),
	)

	// Timeouts. The slow handler waits for cancellation; the ignore handler
	// deliberately keeps running past the deadline.
	timeoutMW := func(cfg timeout.Config) zh.MiddlewareFunc {
		if cfg.Duration == 0 {
			cfg.Duration = 100 * time.Millisecond
		}
		return s.middleware("timeout", timeout.New(cfg))
	}
	// With the timeout group disabled, use the short fallback so the negative
	// control fails quickly instead of waiting for the long safety fallback.
	timeoutWait := http.HandlerFunc(s.timeoutWaitLong)
	if s.groupDisabled("timeout") {
		timeoutWait = http.HandlerFunc(s.timeoutWait)
	}
	app.GET("/tests/timeout/fast", http.HandlerFunc(s.timeoutEcho), timeoutMW(timeout.Config{}))
	app.GET("/tests/timeout/slow", timeoutWait, timeoutMW(timeout.Config{}))
	app.GET("/tests/timeout/ignores", http.HandlerFunc(s.timeoutIgnore), timeoutMW(timeout.Config{}))
	app.GET("/tests/timeout/custom", timeoutWait, timeoutMW(timeout.Config{
		StatusCode: http.StatusServiceUnavailable,
		Message:    "Deadline exceeded",
	}))
	app.GET("/tests/timeout/excluded", http.HandlerFunc(s.timeoutWait), timeoutMW(timeout.Config{
		ExcludedPaths: []string{"/tests/timeout/excluded"},
	}))
	timeoutIncludedMW := timeoutMW(timeout.Config{
		IncludedPaths: []string{"/tests/timeout/included/"},
	})
	app.GET("/tests/timeout/included/hit", timeoutWait, timeoutIncludedMW)
	app.GET("/tests/timeout/included-outside", http.HandlerFunc(s.timeoutEcho), timeoutIncludedMW)
	app.GET("/tests/timeout/committed", http.HandlerFunc(s.timeoutCommitted), timeoutMW(timeout.Config{}))
	app.HEAD("/tests/timeout/head", timeoutWait, timeoutMW(timeout.Config{}))
	// Request IDs.
	requestIDEcho := http.HandlerFunc(s.requestIDEcho)
	fixedRequestID := func() string { return "generated-0001" }
	app.GET("/tests/requestid/default", requestIDEcho, s.middleware("requestid", requestid.New()))
	app.GET("/tests/requestid/fixed", requestIDEcho, s.middleware("requestid", requestid.New(requestid.Config{
		Generator: fixedRequestID,
	})))
	app.GET("/tests/requestid/no-trace", requestIDEcho, s.middleware("requestid", requestid.New(requestid.Config{
		Generator:  fixedRequestID,
		UseTraceID: new(false),
	})))
	app.GET("/tests/requestid/custom-header", requestIDEcho, s.middleware("requestid", requestid.New(requestid.Config{
		Header:    "X-Correlation-Id",
		Generator: fixedRequestID,
	})))

	// Panic recovery.
	recoverMW := func() zh.MiddlewareFunc {
		return s.middleware("recover", recovermw.New(recovermw.Config{EnableStackTrace: new(false)}))
	}
	app.GET("/tests/recover/panic", http.HandlerFunc(s.recoverPanic), recoverMW())
	app.GET("/tests/recover/ok", http.HandlerFunc(s.recoverOK), recoverMW())
	app.GET("/tests/recover/committed", http.HandlerFunc(s.recoverCommitted), recoverMW())
	app.GET("/tests/recover/framing", http.HandlerFunc(s.recoverFraming), recoverMW())
	app.GET("/tests/recover/panic-nil", http.HandlerFunc(s.recoverPanicNil), recoverMW())

	// Static response headers.
	setHeaderEcho := http.HandlerFunc(s.setHeaderEcho)
	app.GET("/tests/setheader/default", setHeaderEcho, s.middleware("setheader", setheader.New(setheader.Config{
		Headers: map[string]string{
			"X-Frame-Options":        "DENY",
			"X-Content-Type-Options": "nosniff",
		},
	})))
	app.GET("/tests/setheader/override", http.HandlerFunc(s.setHeaderOverride), s.middleware("setheader", setheader.New(setheader.Config{
		Headers: map[string]string{"X-Frame-Options": "DENY"},
	})))
	app.GET("/tests/setheader/crlf", setHeaderEcho, s.middleware("setheader", setheader.New(setheader.Config{
		Headers: map[string]string{"X-Test": "one\r\ntwo"},
	})))
	app.GET("/tests/setheader/excluded", setHeaderEcho, s.middleware("setheader", setheader.New(setheader.Config{
		Headers:       map[string]string{"X-Frame-Options": "DENY"},
		ExcludedPaths: []string{"/tests/setheader/excluded"},
	})))
	setHeaderIncludedMW := s.middleware("setheader", setheader.New(setheader.Config{
		Headers:       map[string]string{"X-Frame-Options": "DENY"},
		IncludedPaths: []string{"/tests/setheader/included/"},
	}))
	app.GET("/tests/setheader/included/hit", setHeaderEcho, setHeaderIncludedMW)
	app.GET("/tests/setheader/included-outside", setHeaderEcho, setHeaderIncludedMW)

	// Typed context values.
	valueEcho := http.HandlerFunc(s.valueEcho)
	app.GET("/tests/value/with", valueEcho,
		s.middleware("value", value.With(valueVersionKey, "1.0.0")),
		s.middleware("value", value.With(valueCallKey, 42)),
	)
	app.GET("/tests/value/without", valueEcho)
	app.GET("/tests/value/nil", valueEcho, s.middleware("value", value.With(valuePointerKey, (*string)(nil))))
	app.GET("/tests/value/overwrite", valueEcho,
		s.middleware("value", value.With(valueVersionKey, "first")),
		s.middleware("value", value.With(valueVersionKey, "second")),
	)
	app.GET("/tests/value/overwrite-reverse", valueEcho,
		s.middleware("value", value.With(valueVersionKey, "second")),
		s.middleware("value", value.With(valueVersionKey, "first")),
	)
	app.GET("/tests/value/zero", valueEcho, s.middleware("value", value.With(valueCallKey, 0)))
	app.GET("/tests/value/empty", valueEcho, s.middleware("value", value.With(valueVersionKey, "")))
}
