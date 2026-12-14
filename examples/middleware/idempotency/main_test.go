package main

import (
	"net/http"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func paymentRequest(key string, amount int) *http.Request {
	return zhtest.NewRequest(http.MethodPost, "/api/payments").
		WithHeader(httpx.HeaderIdempotencyKey, key).
		WithJSON(map[string]int{"amount": amount}).
		Build()
}

func TestPaymentReplay(t *testing.T) {
	app := newApp()

	first := zhtest.Serve(app, paymentRequest("pay-1", 100))
	zhtest.AssertWith(t, first).
		Status(http.StatusCreated).
		HeaderNotExists(httpx.HeaderXIdempotencyReplay).
		JSONPathEqual("status", "completed")

	second := zhtest.Serve(app, paymentRequest("pay-1", 100))
	zhtest.AssertWith(t, second).
		Status(http.StatusCreated).
		Header(httpx.HeaderXIdempotencyReplay, "true")

	if first.Body.String() != second.Body.String() {
		t.Fatalf("expected replayed body, got %q then %q", first.Body.String(), second.Body.String())
	}
}

func TestKeyReuseWithDifferentBody(t *testing.T) {
	app := newApp()

	first := zhtest.Serve(app, paymentRequest("pay-2", 100))
	zhtest.AssertWith(t, first).Status(http.StatusCreated)

	second := zhtest.Serve(app, paymentRequest("pay-2", 200))
	zhtest.AssertWith(t, second).
		Status(http.StatusUnprocessableEntity).
		IsProblemDetail().
		ProblemDetailDetail("Idempotency-Key was reused with a different request body")
}

func TestRequiredKey(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodPost, "/api/transfers").
		WithJSON(map[string]int{"amount": 500}).
		Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusBadRequest).
		IsProblemDetail().
		ProblemDetailDetail("Idempotency-Key header is required")
}

func TestRequiredKeyAccepted(t *testing.T) {
	app := newApp()
	request := func() *http.Request {
		return zhtest.NewRequest(http.MethodPost, "/api/transfers").
			WithHeader(httpx.HeaderIdempotencyKey, "xfer-1").
			WithJSON(map[string]int{"amount": 500}).
			Build()
	}

	first := zhtest.Serve(app, request())
	zhtest.AssertWith(t, first).Status(http.StatusCreated)

	second := zhtest.Serve(app, request())
	zhtest.AssertWith(t, second).
		Status(http.StatusCreated).
		Header(httpx.HeaderXIdempotencyReplay, "true")
}

func TestExcludedWebhook(t *testing.T) {
	app := newApp()
	request := func() *http.Request {
		return zhtest.NewRequest(http.MethodPost, "/api/webhooks").
			WithHeader(httpx.HeaderIdempotencyKey, "hook-1").
			WithJSON(map[string]string{"event": "created"}).
			Build()
	}

	for range 2 {
		w := zhtest.Serve(app, request())
		zhtest.AssertWith(t, w).
			IsSuccess().
			HeaderNotExists(httpx.HeaderXIdempotencyReplay)
	}
}

func TestLargeBodyNotCached(t *testing.T) {
	app := newApp()
	request := func() *http.Request {
		return zhtest.NewRequest(http.MethodPost, "/api/bulk-import").
			WithHeader(httpx.HeaderIdempotencyKey, "bulk-1").
			WithJSON(map[string]string{"data": strings.Repeat("x", 2048)}).
			Build()
	}

	first := zhtest.Serve(app, request())
	zhtest.AssertWith(t, first).Status(http.StatusAccepted)

	second := zhtest.Serve(app, request())
	zhtest.AssertWith(t, second).
		Status(http.StatusAccepted).
		HeaderNotExists(httpx.HeaderXIdempotencyReplay)
}

func TestSafeMethodNotTracked(t *testing.T) {
	app := newApp()
	request := func() *http.Request {
		return zhtest.NewRequest(http.MethodGet, "/api/status").
			WithHeader(httpx.HeaderIdempotencyKey, "status-1").
			Build()
	}

	for range 2 {
		w := zhtest.Serve(app, request())
		zhtest.AssertWith(t, w).
			IsSuccess().
			HeaderNotExists(httpx.HeaderXIdempotencyReplay)
	}
}
