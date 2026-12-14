package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestFastRequest(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/fast").
		WithHeader("X-Tenant", "tenant-a").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "fast response")
}

func TestSlowRequest(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/slow").
		WithHeader("X-Tenant", "tenant-a").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "slow response")
}

func TestFailingRequest(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/fail").
		WithHeader("X-Tenant", "tenant-a").
		Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusInternalServerError).
		IsProblemDetail()
}
