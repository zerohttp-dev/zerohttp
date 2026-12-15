package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestHealthEndpoint(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/health").Build())
	zhtest.AssertWith(t, w).IsSuccess().Body("OK")
}

func TestRootEndpoint(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).IsSuccess().Body("Hello, World!")
}

func TestUsersEndpoint(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/users").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains(`"alice"`).
		BodyContains(`"charlie"`)
}

func TestUserDetailEndpoint(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/users/123").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("id", "123").
		JSONPathEqual("name", "user-123")
}

func TestOrderEndpoint(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodPost, "/api/orders").
		WithHeader("X-Region", "eu").
		Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusCreated).
		JSONPathEqual("status", "created")
}

func TestErrorEndpoint(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/error").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusInternalServerError).
		JSONPathEqual("error", "intentional error")
}

func TestPanicRecovered(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/panic").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusInternalServerError).
		IsProblemDetail().
		ProblemDetailDetail("Internal server error")
}
