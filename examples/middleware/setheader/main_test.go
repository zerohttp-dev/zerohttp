package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestGlobalHeader(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header("X-Custom-Header", "global-value").
		HeaderNotExists("X-API-Version")
}

func TestRouteHeader(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header("X-Custom-Header", "global-value").
		Header("X-API-Version", "v1")
}
