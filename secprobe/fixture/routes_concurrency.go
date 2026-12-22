package fixture

import (
	"net/http"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/bulkhead"
	"go.zerohttp.dev/zerohttp/v2/middleware/loadshed"
)

func (s *State) registerConcurrency(app *zh.Server) {
	// Bulkhead. The outer request holds the only slot and calls an inner route
	// through the same limiter, so rejection is deterministic without the
	// runner issuing concurrent requests.
	bulkheadMW := func(cfg bulkhead.Config, key string) zh.MiddlewareFunc {
		cfg.KeyExtractor = func(*http.Request) string { return key }
		return s.middleware("bulkhead", bulkhead.New(cfg))
	}
	rejectBulkMW := bulkheadMW(bulkhead.Config{
		Limit:      1,
		QueueSize:  0,
		StatusCode: http.StatusServiceUnavailable,
		Message:    "bulkhead full",
	}, "reject")
	app.GET("/tests/bulkhead/inner", http.HandlerFunc(s.ok), rejectBulkMW)
	app.GET("/tests/bulkhead/nested", http.HandlerFunc(s.bulkheadNested), rejectBulkMW)

	queueBulkMW := bulkheadMW(bulkhead.Config{
		Limit:       1,
		QueueSize:   1,
		WaitTimeout: 50 * time.Millisecond,
		StatusCode:  http.StatusServiceUnavailable,
		Message:     "queue timeout",
	}, "queue")
	app.GET("/tests/bulkhead/queue-inner", http.HandlerFunc(s.ok), queueBulkMW)
	app.GET("/tests/bulkhead/queued", http.HandlerFunc(s.bulkheadQueued), queueBulkMW)

	excludedBulkMW := bulkheadMW(bulkhead.Config{
		Limit:         1,
		QueueSize:     0,
		StatusCode:    http.StatusServiceUnavailable,
		Message:       "bulkhead full",
		ExcludedPaths: []string{"/tests/bulkhead/excluded", "/tests/bulkhead/excluded-inner"},
	}, "excluded")
	app.GET("/tests/bulkhead/excluded-inner", http.HandlerFunc(s.ok), excludedBulkMW)
	app.GET("/tests/bulkhead/excluded", http.HandlerFunc(s.bulkheadExcluded), excludedBulkMW)

	customBulkMW := bulkheadMW(bulkhead.Config{
		Limit:      1,
		QueueSize:  0,
		StatusCode: http.StatusTooManyRequests,
		Message:    "bulkhead busy",
		RetryAfter: new(7 * time.Second),
	}, "custom")
	app.GET("/tests/bulkhead/custom-inner", http.HandlerFunc(s.ok), customBulkMW)
	app.GET("/tests/bulkhead/custom", http.HandlerFunc(s.bulkheadCustom), customBulkMW)

	includedBulkMW := bulkheadMW(bulkhead.Config{
		Limit:         1,
		QueueSize:     0,
		StatusCode:    http.StatusServiceUnavailable,
		Message:       "bulkhead full",
		IncludedPaths: []string{"/tests/bulkhead/included/"},
	}, "included")
	app.GET("/tests/bulkhead/included/inner", http.HandlerFunc(s.ok), includedBulkMW)
	app.GET("/tests/bulkhead/included", http.HandlerFunc(s.bulkheadIncluded), includedBulkMW)
	app.GET("/tests/bulkhead/included-outside-inner", http.HandlerFunc(s.ok), includedBulkMW)
	app.GET("/tests/bulkhead/included-outside", http.HandlerFunc(s.bulkheadIncludedOutside), includedBulkMW)

	noRetryBulkMW := bulkheadMW(bulkhead.Config{
		Limit:      1,
		QueueSize:  0,
		StatusCode: http.StatusServiceUnavailable,
		Message:    "bulkhead full",
		RetryAfter: new(time.Duration(0)),
	}, "no-retry")
	app.GET("/tests/bulkhead/no-retry-inner", http.HandlerFunc(s.ok), noRetryBulkMW)
	app.GET("/tests/bulkhead/no-retry", http.HandlerFunc(s.bulkheadNoRetry), noRetryBulkMW)

	wildBulkMW := bulkheadMW(bulkhead.Config{
		Limit:         1,
		QueueSize:     0,
		StatusCode:    http.StatusServiceUnavailable,
		Message:       "bulkhead full",
		ExcludedPaths: []string{"/tests/bulkhead/wild/skip/"},
	}, "wild")
	app.GET("/tests/bulkhead/wild/skip/inner", http.HandlerFunc(s.ok), wildBulkMW)
	app.GET("/tests/bulkhead/wild/skip", http.HandlerFunc(s.bulkheadWildSkip), wildBulkMW)
	app.GET("/tests/bulkhead/wild/inner", http.HandlerFunc(s.ok), wildBulkMW)
	app.GET("/tests/bulkhead/wild/nested", http.HandlerFunc(s.bulkheadWildNested), wildBulkMW)

	// Load shedding. Adaptive limits are pinned to one slot so the nested
	// self-request is shed deterministically; probes and reserved priority are
	// covered by separate routes.
	shedMW := func(cfg loadshed.Config, key string) zh.MiddlewareFunc {
		cfg.KeyExtractor = func(*http.Request) string { return key }
		return s.middleware("loadshed", loadshed.New(cfg))
	}
	rejectShedMW := shedMW(loadshed.Config{
		MinLimit:     1,
		MaxLimit:     1,
		InitialLimit: 1,
		StatusCode:   http.StatusServiceUnavailable,
		Message:      "load shed",
	}, "reject")
	app.GET("/tests/loadshed/inner", http.HandlerFunc(s.ok), rejectShedMW)
	app.GET("/tests/loadshed/nested", http.HandlerFunc(s.loadshedNested), rejectShedMW)

	probeShedMW := shedMW(loadshed.Config{
		MinLimit:         1,
		MaxLimit:         1,
		InitialLimit:     1,
		MaxProbes:        1,
		ProbeProbability: 1,
		PriorityFunc: func(r *http.Request) bool {
			return r.Header.Get("X-Priority") == "high"
		},
		StatusCode: http.StatusServiceUnavailable,
		Message:    "load shed",
	}, "probe")
	app.GET("/tests/loadshed/probe-inner", http.HandlerFunc(s.ok), probeShedMW)
	app.GET("/tests/loadshed/probe", http.HandlerFunc(s.loadshedProbe), probeShedMW)

	excludedShedMW := shedMW(loadshed.Config{
		MinLimit:      1,
		MaxLimit:      1,
		InitialLimit:  1,
		StatusCode:    http.StatusServiceUnavailable,
		Message:       "load shed",
		ExcludedPaths: []string{"/tests/loadshed/excluded", "/tests/loadshed/excluded-inner"},
	}, "excluded")
	app.GET("/tests/loadshed/excluded-inner", http.HandlerFunc(s.ok), excludedShedMW)
	app.GET("/tests/loadshed/excluded", http.HandlerFunc(s.loadshedExcluded), excludedShedMW)

	customShedMW := shedMW(loadshed.Config{
		MinLimit:     1,
		MaxLimit:     1,
		InitialLimit: 1,
		StatusCode:   http.StatusTooManyRequests,
		Message:      "too busy",
	}, "custom")
	app.GET("/tests/loadshed/custom-inner", http.HandlerFunc(s.ok), customShedMW)
	app.GET("/tests/loadshed/custom", http.HandlerFunc(s.loadshedCustom), customShedMW)

	includedShedMW := shedMW(loadshed.Config{
		MinLimit:      1,
		MaxLimit:      1,
		InitialLimit:  1,
		StatusCode:    http.StatusServiceUnavailable,
		Message:       "load shed",
		IncludedPaths: []string{"/tests/loadshed/included/"},
	}, "included")
	app.GET("/tests/loadshed/included/inner", http.HandlerFunc(s.ok), includedShedMW)
	app.GET("/tests/loadshed/included", http.HandlerFunc(s.loadshedIncluded), includedShedMW)
	app.GET("/tests/loadshed/included-outside-inner", http.HandlerFunc(s.ok), includedShedMW)
	app.GET("/tests/loadshed/included-outside", http.HandlerFunc(s.loadshedIncludedOutside), includedShedMW)

	noRetryShedMW := shedMW(loadshed.Config{
		MinLimit:     1,
		MaxLimit:     1,
		InitialLimit: 1,
		StatusCode:   http.StatusServiceUnavailable,
		Message:      "load shed",
		RetryAfter:   new(time.Duration(0)),
	}, "no-retry")
	app.GET("/tests/loadshed/no-retry-inner", http.HandlerFunc(s.ok), noRetryShedMW)
	app.GET("/tests/loadshed/no-retry", http.HandlerFunc(s.loadshedNoRetry), noRetryShedMW)

	// High-priority requests still saturate when probing is disabled.
	noProbeShedMW := shedMW(loadshed.Config{
		MinLimit:     1,
		MaxLimit:     1,
		InitialLimit: 1,
		PriorityFunc: func(r *http.Request) bool {
			return r.Header.Get("X-Priority") == "high"
		},
		StatusCode: http.StatusServiceUnavailable,
		Message:    "load shed",
	}, "no-probe")
	app.GET("/tests/loadshed/no-probe-inner", http.HandlerFunc(s.ok), noProbeShedMW)
	app.GET("/tests/loadshed/no-probe", http.HandlerFunc(s.loadshedNoProbe), noProbeShedMW)

	// Low-priority requests are never admitted as probes.
	lowShedMW := shedMW(loadshed.Config{
		MinLimit:         1,
		MaxLimit:         1,
		InitialLimit:     1,
		MaxProbes:        1,
		ProbeProbability: 1,
		PriorityFunc:     func(*http.Request) bool { return false },
		StatusCode:       http.StatusServiceUnavailable,
		Message:          "load shed",
	}, "low")
	app.GET("/tests/loadshed/low-inner", http.HandlerFunc(s.ok), lowShedMW)
	app.GET("/tests/loadshed/low", http.HandlerFunc(s.loadshedLow), lowShedMW)
}
