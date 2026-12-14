package main

import (
	"encoding/base64"
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func basicAuthHeader() string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte("admin:admin"))
}

func TestPublicAndAPIRoutes(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Body("Welcome to the public API")

	w = zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/users").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("users.0", "alice")
}

func TestAdminGroupRequiresAuth(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/admin/dashboard").Build())
	zhtest.AssertWith(t, w).Status(http.StatusUnauthorized)

	req := zhtest.NewRequest(http.MethodGet, "/admin/dashboard").
		WithHeader("Authorization", basicAuthHeader()).
		Build()
	w = zhtest.Serve(newApp(), req)
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("admin", true).
		JSONPathEqual("page", "dashboard")
}

func TestNestedV2Group(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/v2/public/status").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("status", "ok")

	w = zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/v2/profile").Build())
	zhtest.AssertWith(t, w).Status(http.StatusUnauthorized)

	req := zhtest.NewRequest(http.MethodGet, "/v2/profile").
		WithHeader("Authorization", basicAuthHeader()).
		Build()
	w = zhtest.Serve(newApp(), req)
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("user", "current")
}
