package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestPublicDataCached(t *testing.T) {
	app := newApp()

	first := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/public/data").Build())
	zhtest.AssertWith(t, first).
		IsSuccess().
		HeaderContains(httpx.HeaderCacheStatus, "fwd=miss").
		HeaderContains(httpx.HeaderCacheStatus, "stored")

	second := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/public/data").Build())
	zhtest.AssertWith(t, second).
		IsSuccess().
		HeaderContains(httpx.HeaderCacheStatus, "hit")

	if first.Body.String() != second.Body.String() {
		t.Fatalf("expected cached body, got %q then %q", first.Body.String(), second.Body.String())
	}
}

func TestVarySelectsVariants(t *testing.T) {
	app := newApp()
	french := func() *http.Request {
		return zhtest.NewRequest(http.MethodGet, "/api/users/1").
			WithHeader(httpx.HeaderAcceptLanguage, "fr").
			Build()
	}

	w := zhtest.Serve(app, french())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("greeting", "Bonjour").
		HeaderContains(httpx.HeaderCacheStatus, "fwd=miss")

	w = zhtest.Serve(app, french())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("greeting", "Bonjour").
		HeaderContains(httpx.HeaderCacheStatus, "hit")

	w = zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/users/1").
		WithHeader(httpx.HeaderAcceptLanguage, "en").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("greeting", "Hello").
		HeaderContains(httpx.HeaderCacheStatus, "fwd=miss")
}

func TestUnsafeRequestInvalidates(t *testing.T) {
	app := newApp()

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/records").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("version", 1)

	w = zhtest.Serve(app, zhtest.NewRequest(http.MethodPost, "/api/records").Build())
	zhtest.AssertWith(t, w).Status(http.StatusNoContent)

	w = zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/records").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("version", 2).
		HeaderContains(httpx.HeaderCacheStatus, "fwd=miss")
}

func TestBypassAndExcludedPaths(t *testing.T) {
	app := newApp()

	for range 2 {
		w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/public/data").
			WithHeader(httpx.HeaderXAPIKey, "demo-key").
			Build())
		zhtest.AssertWith(t, w).
			IsSuccess().
			HeaderContains(httpx.HeaderCacheStatus, "fwd=bypass")
	}

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/live").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		HeaderNotExists(httpx.HeaderCacheStatus)
}

func TestStaleIfError(t *testing.T) {
	app := newApp()

	first := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/flaky").Build())
	zhtest.AssertWith(t, first).
		IsSuccess().
		JSONPathEqual("message", "served stale when the origin fails")

	second := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/flaky").
		WithHeader("X-Fail", "1").
		Build())
	zhtest.AssertWith(t, second).IsSuccess()
	if first.Body.String() != second.Body.String() {
		t.Fatalf("expected stale body, got %q then %q", first.Body.String(), second.Body.String())
	}
}
