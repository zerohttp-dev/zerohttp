package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestMissingAPIKey(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/me").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusUnauthorized).
		IsProblemDetail().
		ProblemDetailStatus(http.StatusUnauthorized)
}

func TestValidAPIKey(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/me").
		WithHeader(httpx.HeaderXAPIKey, "demo-key").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("key_id", "demo").
		JSONPathEqual("scopes.0", "read").
		JSONPathEqual("scopes.1", "write")
}

func TestRotatedAPIKey(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/me").
		WithHeader(httpx.HeaderXAPIKey, "demo-key-old").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("key_id", "demo")
}

func TestInvalidAPIKey(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/me").
		WithHeader(httpx.HeaderXAPIKey, "not-a-key").
		Build())
	zhtest.AssertWith(t, w).Status(http.StatusUnauthorized)
}

func TestWriteScopeRequired(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/admin").
		WithHeader(httpx.HeaderXAPIKey, "read-only-key").
		Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusForbidden).
		JSONPathEqual("error", "write scope required")
}

func TestAdminAccessWithWriteScope(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/admin").
		WithHeader(httpx.HeaderXAPIKey, "demo-key").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "admin access granted")
}

func TestPublicRouteDoesNotRequireKey(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/public").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "public response")
}
