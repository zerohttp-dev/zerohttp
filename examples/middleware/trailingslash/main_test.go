package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestStripTrailingSlash(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/users/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("path", "/api/users")
}

func TestAppendTrailingSlash(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/docs").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("path", "/docs/")
}

func TestCanonicalPathsUnchanged(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/users").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("path", "/api/users")

	w = zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/docs/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("path", "/docs/")
}
