package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestGlobalCustomMiddleware(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header("X-Custom-Version", "1.0").
		JSONPathEqual("message", "Hello from custom middleware")
}

func TestCustomMiddlewareWithParam(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/hello/Alice").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header("X-Custom-Version", "1.0").
		JSONPathEqual("message", "Hello Alice")
}
