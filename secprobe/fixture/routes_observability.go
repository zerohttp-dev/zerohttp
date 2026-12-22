package fixture

import (
	"net/http"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/circuitbreaker"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestlogger"
	"go.zerohttp.dev/zerohttp/v2/middleware/servertiming"
	tracermw "go.zerohttp.dev/zerohttp/v2/middleware/tracer"
)

func (s *State) registerObservability(app *zh.Server) {
	// Circuit breaker. Failures are counted per request path.
	breakerMW := func(cfg circuitbreaker.Config, keys ...string) zh.MiddlewareFunc {
		breaker := circuitbreaker.NewBreaker(cfg)
		s.breakerResets = append(s.breakerResets, breakerReset{breaker: breaker, keys: keys})
		return s.middleware("circuitbreaker", breaker.Handler)
	}
	breakerConfig := circuitbreaker.Config{
		FailureThreshold:    2,
		RecoveryTimeout:     time.Hour,
		SuccessThreshold:    1,
		MaxHalfOpenRequests: 1,
		OpenStatusCode:      http.StatusServiceUnavailable,
		OpenMessage:         "circuit open",
		KeyExtractor:        breakerKey,
	}
	app.GET(
		"/tests/circuitbreaker/failing",
		http.HandlerFunc(s.circuitFail),
		breakerMW(breakerConfig,
			"/tests/circuitbreaker/failing|open-case",
			"/tests/circuitbreaker/failing|healthy-case",
		),
	)
	app.GET(
		"/tests/circuitbreaker/healthy",
		http.HandlerFunc(s.ok),
		breakerMW(breakerConfig, "/tests/circuitbreaker/healthy|healthy-case"),
	)
	app.GET("/tests/circuitbreaker/excluded", http.HandlerFunc(s.circuitFail), breakerMW(circuitbreaker.Config{
		FailureThreshold:    1,
		RecoveryTimeout:     time.Hour,
		SuccessThreshold:    1,
		MaxHalfOpenRequests: 1,
		OpenStatusCode:      http.StatusServiceUnavailable,
		OpenMessage:         "circuit open",
		ExcludedPaths:       []string{"/tests/circuitbreaker/excluded"},
		KeyExtractor:        breakerKey,
	}, "/tests/circuitbreaker/excluded|excluded-case"))
	app.GET("/tests/circuitbreaker/custom-open", http.HandlerFunc(s.circuitFail), breakerMW(circuitbreaker.Config{
		FailureThreshold:    1,
		RecoveryTimeout:     time.Hour,
		SuccessThreshold:    1,
		MaxHalfOpenRequests: 1,
		OpenStatusCode:      http.StatusTooManyRequests,
		OpenMessage:         "slow down",
		KeyExtractor:        breakerKey,
	}, "/tests/circuitbreaker/custom-open|custom-case"))

	// IncludedPaths limits circuit breaking to a prefix.
	includedBreakerConfig := circuitbreaker.Config{
		FailureThreshold:    1,
		RecoveryTimeout:     time.Hour,
		SuccessThreshold:    1,
		MaxHalfOpenRequests: 1,
		OpenStatusCode:      http.StatusServiceUnavailable,
		OpenMessage:         "circuit open",
		KeyExtractor:        breakerKey,
		IncludedPaths:       []string{"/tests/circuitbreaker/included/"},
	}
	app.GET("/tests/circuitbreaker/included/failing", http.HandlerFunc(s.circuitFail), breakerMW(includedBreakerConfig, "/tests/circuitbreaker/included/failing|included-case"))
	app.GET("/tests/circuitbreaker/included-outside", http.HandlerFunc(s.circuitFail), breakerMW(includedBreakerConfig, "/tests/circuitbreaker/included-outside|included-case"))

	// Open circuits are never evicted, so a full key table rejects new keys.
	app.GET("/tests/circuitbreaker/max-keys", http.HandlerFunc(s.circuitFail), breakerMW(circuitbreaker.Config{
		FailureThreshold:    1,
		RecoveryTimeout:     time.Hour,
		SuccessThreshold:    1,
		MaxHalfOpenRequests: 1,
		OpenStatusCode:      http.StatusServiceUnavailable,
		OpenMessage:         "circuit open",
		KeyExtractor:        breakerKey,
		MaxKeys:             new(1),
	}, "/tests/circuitbreaker/max-keys|maxkeys-a", "/tests/circuitbreaker/max-keys|maxkeys-b"))

	// Clients errors do not count as failures; server errors open the circuit.
	app.GET("/tests/circuitbreaker/toggle-status", http.HandlerFunc(s.circuitToggle), breakerMW(circuitbreaker.Config{
		FailureThreshold:    1,
		RecoveryTimeout:     time.Hour,
		SuccessThreshold:    1,
		MaxHalfOpenRequests: 1,
		OpenStatusCode:      http.StatusServiceUnavailable,
		OpenMessage:         "circuit open",
		KeyExtractor:        breakerKey,
	}, "/tests/circuitbreaker/toggle-status|status-case"))

	// A half-open probe is admitted once the recovery timeout elapses.
	app.GET("/tests/circuitbreaker/toggle-recovery", http.HandlerFunc(s.circuitToggle), breakerMW(circuitbreaker.Config{
		FailureThreshold:    1,
		RecoveryTimeout:     500 * time.Millisecond,
		SuccessThreshold:    1,
		MaxHalfOpenRequests: 1,
		OpenStatusCode:      http.StatusServiceUnavailable,
		OpenMessage:         "circuit open",
		KeyExtractor:        breakerKey,
	}, "/tests/circuitbreaker/toggle-recovery|recovery-case"))

	// Server-Timing metrics.
	timingMW := func(cfg servertiming.Config) zh.MiddlewareFunc {
		return s.middleware("servertiming", servertiming.New(cfg))
	}
	app.GET("/tests/servertiming/default", http.HandlerFunc(s.serverTimingEcho), timingMW(servertiming.Config{}))
	app.GET("/tests/servertiming/no-total", http.HandlerFunc(s.serverTimingEcho), timingMW(servertiming.Config{
		IncludeTotal: new(false),
	}))
	app.GET("/tests/servertiming/empty", http.HandlerFunc(s.ok), timingMW(servertiming.Config{
		IncludeTotal: new(false),
	}))
	app.GET("/tests/servertiming/invalid-name", http.HandlerFunc(s.serverTimingInvalidName), timingMW(servertiming.Config{
		IncludeTotal: new(false),
	}))
	app.GET("/tests/servertiming/escaped-desc", http.HandlerFunc(s.serverTimingEscaped), timingMW(servertiming.Config{
		IncludeTotal: new(false),
	}))
	app.GET("/tests/servertiming/excluded", http.HandlerFunc(s.serverTimingEcho), timingMW(servertiming.Config{
		IncludeTotal:  new(false),
		ExcludedPaths: []string{"/tests/servertiming/excluded"},
	}))

	// Request logging. Records are captured by the fixture logger and exposed
	// by /tests/requestlogger/last, which is not itself logged.
	loggerConfig := requestlogger.DefaultConfig()
	loggerConfig.Fields = append(loggerConfig.Fields, requestlogger.FieldRequestBody)
	loggerConfig.LogRequestBody = true
	loggerMW := func(cfg requestlogger.Config) zh.MiddlewareFunc {
		return s.middleware("requestlogger", requestlogger.New(cfg))
	}
	app.GET("/tests/requestlogger/default", http.HandlerFunc(s.requestLoggerEcho), loggerMW(loggerConfig))
	app.POST("/tests/requestlogger/default", http.HandlerFunc(s.requestLoggerEcho), loggerMW(loggerConfig))
	app.GET("/tests/requestlogger/path/{rest...}", http.HandlerFunc(s.requestLoggerEcho), loggerMW(loggerConfig))
	app.GET("/tests/requestlogger/excluded", http.HandlerFunc(s.requestLoggerEcho), loggerMW(requestlogger.Config{
		ExcludedPaths: []string{"/tests/requestlogger/excluded"},
	}))
	app.GET("/tests/requestlogger/fail", http.HandlerFunc(s.requestLoggerFail), loggerMW(requestlogger.DefaultConfig()))

	responseLoggerConfig := requestlogger.DefaultConfig()
	responseLoggerConfig.Fields = append(responseLoggerConfig.Fields, requestlogger.FieldResponseBody)
	responseLoggerConfig.LogResponseBody = true
	app.GET("/tests/requestlogger/response", http.HandlerFunc(s.requestLoggerSecretResponse), loggerMW(responseLoggerConfig))

	truncatedLoggerConfig := requestlogger.DefaultConfig()
	truncatedLoggerConfig.Fields = append(truncatedLoggerConfig.Fields, requestlogger.FieldRequestBody)
	truncatedLoggerConfig.LogRequestBody = true
	truncatedLoggerConfig.MaxBodySize = new(16)
	app.POST("/tests/requestlogger/truncated", http.HandlerFunc(s.requestLoggerEcho), loggerMW(truncatedLoggerConfig))

	app.GET("/tests/requestlogger/last", http.HandlerFunc(s.requestLoggerLast))
	app.GET("/tests/requestlogger/text", http.HandlerFunc(s.requestLoggerText))
	// Tracing. Spans are recorded in-process and exposed by
	// /tests/tracer/last, which is not itself traced.
	recordingTracer := &recordingTracer{sink: s.traceSink}
	tracerMW := func(cfg tracermw.Config) zh.MiddlewareFunc {
		cfg.TracerField = recordingTracer
		return s.middleware("tracer", tracermw.New(cfg))
	}
	recordedTraceMW := tracerMW(tracermw.Config{})
	app.GET("/tests/tracer/recorded", http.HandlerFunc(s.ok), recordedTraceMW)
	app.GET("/tests/tracer/error", http.HandlerFunc(s.circuitFail), recordedTraceMW)
	app.GET("/tests/tracer/forwarded-untrusted", http.HandlerFunc(s.ok), recordedTraceMW)
	app.GET("/tests/tracer/untrusted", http.HandlerFunc(s.ok), tracerMW(tracermw.Config{
		TrustIncomingTraceContext: new(false),
	}))
	app.GET("/tests/tracer/forwarded", http.HandlerFunc(s.ok), tracerMW(tracermw.Config{
		TrustForwardedProto: new(true),
	}))
	app.GET("/tests/tracer/excluded", http.HandlerFunc(s.ok), tracerMW(tracermw.Config{
		ExcludedPaths: []string{"/tests/tracer/excluded"},
	}))
	app.GET("/tests/tracer/last", http.HandlerFunc(s.traceLast))
}
