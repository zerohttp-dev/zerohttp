package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestDefaultRateLimitHeaders(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/default").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		HeaderExists(httpx.HeaderRateLimit).
		HeaderExists(httpx.HeaderRateLimitPolicy).
		BodyNotEmpty()
}

func TestDefaultLimitExceeded(t *testing.T) {
	app := newApp()
	var last int
	for range 150 {
		w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/default").Build())
		last = w.Code
		if w.Code == http.StatusTooManyRequests {
			zhtest.AssertWith(t, w).
				IsProblemDetail().
				ProblemDetailDetail("Rate limit exceeded")
			return
		}
	}
	t.Fatalf("expected 429 after exhausting the default limit, last status %d", last)
}

func TestStrictSlidingWindow(t *testing.T) {
	app := newApp()

	first := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/strict").Build())
	zhtest.AssertWith(t, first).
		IsSuccess().
		HeaderExists(httpx.HeaderRateLimit).
		HeaderExists(httpx.HeaderXRateLimitLimit)

	for range 50 {
		w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/strict").Build())
		if w.Code == http.StatusTooManyRequests {
			zhtest.AssertWith(t, w).
				IsProblemDetail().
				HeaderExists(httpx.HeaderRetryAfter)
			return
		}
	}
	t.Fatal("expected strict limit to reject a request")
}

func TestPerUserLimit(t *testing.T) {
	app := newApp()
	request := func(user string) *http.Request {
		return zhtest.NewRequest(http.MethodGet, "/api/user").
			WithHeader("X-User-ID", user).
			Build()
	}

	for range 5 {
		w := zhtest.Serve(app, request("alice"))
		zhtest.AssertWith(t, w).IsSuccess()
	}

	w := zhtest.Serve(app, request("alice"))
	zhtest.AssertWith(t, w).Status(http.StatusTooManyRequests)

	w = zhtest.Serve(app, request("bob"))
	zhtest.AssertWith(t, w).IsSuccess()
}

func TestHealthExcluded(t *testing.T) {
	app := newApp()
	for range 15 {
		w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/health").Build())
		zhtest.AssertWith(t, w).IsSuccess()
	}
}

func TestLegacyHeaders(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/legacy").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("limit", "5").
		JSONPathEqual("window", "1m0s").
		JSONPathExists("remaining").
		JSONPathExists("reset")
}
