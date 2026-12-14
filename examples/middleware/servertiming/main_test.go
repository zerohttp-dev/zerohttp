package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestHandlerTiming(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		HeaderExists("Server-Timing").
		HeaderContains("Server-Timing", "total").
		HeaderContains("Server-Timing", "handler")
}

func TestDatabaseTiming(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/users").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		HeaderContains("Server-Timing", "total").
		HeaderContains("Server-Timing", "db")
}
