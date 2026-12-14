package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestDefaultNoCacheHeaders(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/user/profile").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header("Cache-Control", "no-cache, no-store, no-transform, must-revalidate, private, max-age=0").
		Header("Pragma", "no-cache").
		Header("Expires", "Thu, 01 Jan 1970 00:00:00 GMT").
		Header("X-Accel-Expires", "0")
}

func TestCustomNoCacheHeaders(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/admin/secrets").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header("Cache-Control", "no-cache, no-store, must-revalidate, max-age=0").
		Header("Pragma", "no-cache").
		Header("Expires", "0")
}
