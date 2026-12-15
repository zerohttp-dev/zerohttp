package main

import (
	"net/http"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestHealthIsUnversioned(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/health").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Body("ok").
		HeaderNotExists(httpx.HeaderDeprecation)
}

func TestCurrentVersionByPath(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/v2/users").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("version", "v2").
		JSONPathEqual("users.0.name", "alice")
}

func TestDefaultVersion(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/users").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("version", "v2")
}

func TestHeaderVersion(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/users").
		WithHeader("API-Version", "v2").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("version", "v2")
}

func TestDeprecatedVersion(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/v1/users").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("version", "v1").
		HeaderExists(httpx.HeaderDeprecation).
		HeaderExists(httpx.HeaderSunset)
	zhtest.AssertContains(t, strings.Join(w.Header().Values(httpx.HeaderLink), ", "), "successor-version")
}

func TestMediaTypeVersion(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/users").
		WithHeader(httpx.HeaderAccept, "application/vnd.example.v1+json").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("version", "v1").
		HeaderExists(httpx.HeaderDeprecation)
}

func TestRetiredVersion(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/v3/users").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusGone).
		ProblemDetailDetail("API version is no longer available").
		HeaderContains(httpx.HeaderLink, "successor-version")
}

func TestUnsupportedVersion(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/users").
		WithHeader("API-Version", "v99").
		Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusBadRequest).
		ProblemDetailDetail("Unsupported API version")
}
