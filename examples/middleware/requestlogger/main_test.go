package main

import (
	"bytes"
	"log/slog"
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestLoginLoggedWithTenant(t *testing.T) {
	var logs bytes.Buffer
	app := newAppWithLogger(slog.New(slog.NewTextHandler(&logs, nil)))

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodPost, "/api/login").
		WithHeader(httpx.HeaderXAPIKey, "sk-1234567890abcdef").
		WithJSON(map[string]string{"password": "secret"}).
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("status", "success")

	output := logs.String()
	for _, want := range []string{
		"tenant_id=tenant-acme",
		"request_body=",
		"response_body=",
		"path=/api/login",
	} {
		zhtest.AssertContains(t, output, want)
	}
}

func TestAdminAccessLogged(t *testing.T) {
	var logs bytes.Buffer
	app := newAppWithLogger(slog.New(slog.NewTextHandler(&logs, nil)))

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/admin/users").
		WithHeader(httpx.HeaderXAPIKey, "sk-abcdef1234567890").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("users.0", "user1")

	output := logs.String()
	zhtest.AssertContains(t, output, "tenant_id=tenant-cyberdyne")
	zhtest.AssertContains(t, output, "access_level=admin")
	zhtest.AssertContains(t, output, "path=/admin/users")
}

func TestHealthEndpoint(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/health").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("status", "healthy")
}
