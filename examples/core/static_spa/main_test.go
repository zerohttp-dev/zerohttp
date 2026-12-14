package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestAPIHealth(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/health").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("status", "healthy")
}

func TestSPAFallback(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains("<title>Test SPA</title>")

	w = zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/about").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains("<title>Test SPA</title>")
}

func TestAssets(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/assets/app.js").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains("Simple SPA router")

	w = zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/assets/style.css").Build())
	zhtest.AssertWith(t, w).IsSuccess()
}

func TestMissingAssetsAndAPIRoutes(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/assets/missing.js").Build())
	zhtest.AssertWith(t, w).Status(http.StatusNotFound)

	w = zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/missing").Build())
	zhtest.AssertWith(t, w).Status(http.StatusNotFound)
}
