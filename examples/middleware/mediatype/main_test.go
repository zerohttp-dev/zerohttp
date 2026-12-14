package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestDefaultMediaType(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/users").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains(`"name":"Alice"`).
		BodyNotContains(`"meta"`)
}

func TestExplicitV1(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/users").
		WithHeader(httpx.HeaderAccept, "application/vnd.api.v1+json").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains(`"name":"Alice"`).
		BodyNotContains(`"meta"`)
}

func TestV2Representation(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/users").
		WithHeader(httpx.HeaderAccept, "application/vnd.api.v2+json").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("data.0.name", "Alice").
		JSONPathEqual("data.0.email", "alice@example.com").
		JSONPathEqual("meta.total", 2)
}

func TestWildcardUsesDefault(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/users").
		WithHeader(httpx.HeaderAccept, "*/*").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains(`"name":"Alice"`).
		BodyNotContains(`"meta"`)
}

func TestUnsupportedMediaType(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/users").
		WithHeader(httpx.HeaderAccept, "application/xml").
		Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusNotAcceptable).
		BodyContains("The requested media type is not supported")
}
