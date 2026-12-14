package main

import (
	"encoding/base64"
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func basicAuth(user, password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password))
}

func TestMissingCredentials(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusUnauthorized).
		Header("WWW-Authenticate", `Basic realm="Protected Area"`).
		IsProblemDetail().
		ProblemDetailStatus(http.StatusUnauthorized)
}

func TestValidCredentials(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").
		WithHeader(httpx.HeaderAuthorization, basicAuth("admin", "secret")).
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "Welcome to the protected area!")
}

func TestSecondUserCredentials(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/data").
		WithHeader(httpx.HeaderAuthorization, basicAuth("user", "password")).
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("data", "This is protected data")
}

func TestInvalidCredentials(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").
		WithHeader(httpx.HeaderAuthorization, basicAuth("admin", "wrong")).
		Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusUnauthorized).
		Header("WWW-Authenticate", `Basic realm="Protected Area"`)
}
