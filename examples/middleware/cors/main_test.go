package main

import (
	"net/http"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestAllowedOrigin(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/data").
		WithHeader(httpx.HeaderOrigin, "http://localhost:3000").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header(httpx.HeaderAccessControlAllowOrigin, "http://localhost:3000").
		Header(httpx.HeaderAccessControlAllowCredentials, "true").
		Header(httpx.HeaderAccessControlExposeHeaders, httpx.HeaderXRequestId).
		HeaderContains(httpx.HeaderVary, httpx.HeaderOrigin)
}

func TestDisallowedOrigin(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/data").
		WithHeader(httpx.HeaderOrigin, "https://evil.example.com").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		HeaderNotExists(httpx.HeaderAccessControlAllowOrigin)
}

func TestRequestWithoutOrigin(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/data").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		HeaderNotExists(httpx.HeaderAccessControlAllowOrigin).
		HeaderContains(httpx.HeaderVary, httpx.HeaderOrigin)
}

func TestPreflightAllowed(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodOptions, "/api/data").
		WithHeader(httpx.HeaderOrigin, "https://example.com").
		WithHeader(httpx.HeaderAccessControlRequestMethod, http.MethodPost).
		WithHeader(httpx.HeaderAccessControlRequestHeaders, "content-type, x-csrf-token").
		Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusNoContent).
		Header(httpx.HeaderAccessControlAllowOrigin, "https://example.com").
		Header(httpx.HeaderAccessControlAllowMethods, "GET, POST, PUT, DELETE, OPTIONS").
		Header(httpx.HeaderAccessControlAllowHeaders, "Accept, Authorization, Content-Type, X-CSRF-Token").
		Header(httpx.HeaderAccessControlMaxAge, "86400")

	vary := strings.Join(w.Header().Values(httpx.HeaderVary), ", ")
	for _, token := range []string{
		httpx.HeaderOrigin,
		httpx.HeaderAccessControlRequestMethod,
		httpx.HeaderAccessControlRequestHeaders,
	} {
		zhtest.AssertContains(t, vary, token)
	}
}
