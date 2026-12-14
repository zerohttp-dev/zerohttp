package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestHealthyEndpoint(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/healthy").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("status", "healthy")
}

func TestBreakerOpensAfterFailures(t *testing.T) {
	app := newApp()

	for i := 1; i <= 3; i++ {
		w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/flaky").Build())
		zhtest.AssertWith(t, w).
			Status(http.StatusInternalServerError).
			JSONPathEqual("request", i)
	}

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/flaky").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusServiceUnavailable).
		IsProblemDetail().
		ProblemDetailDetail("Circuit breaker is OPEN - service temporarily unavailable")
}
