package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestExactHostMatch(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/basic").
		WithHost("api.example.com").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("host", "api.example.com")
}

func TestExactHostMismatch(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/basic").
		WithHost("evil.example.com").
		Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusBadRequest).
		IsProblemDetail().
		ProblemDetailDetail("Invalid Host header")
}

func TestSubdomainAllowed(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/subdomains").
		WithHost("app.example.com").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("host", "app.example.com")
}

func TestMultipleAllowedHosts(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/multi").
		WithHost("app.example.com").
		Build())
	zhtest.AssertWith(t, w).IsSuccess()
}

func TestStrictPortAccepted(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/strict-port").
		WithHost("localhost:8080").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("host", "localhost:8080")
}

func TestStrictPortRejected(t *testing.T) {
	for _, h := range []string{"localhost", "localhost:9090"} {
		w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/strict-port").
			WithHost(h).
			Build())
		zhtest.AssertWith(t, w).Status(http.StatusBadRequest)
	}
}

func TestExcludedPathBypassesValidation(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/health").
		WithHost("evil.example.com").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("status", "healthy")
}

func TestCustomRejectionResponse(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/custom").
		WithHost("evil.example.com").
		Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusForbidden).
		IsProblemDetail().
		ProblemDetailDetail("Access denied: invalid host")
}
