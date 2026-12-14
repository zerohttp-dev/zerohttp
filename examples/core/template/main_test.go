package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestIndexTemplate(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		HeaderContains("Content-Type", "text/html").
		BodyContains("<title>Home</title>").
		BodyContains("<h1>Hello, World!</h1>").
		BodyContains("Rendered with R.Template")
}

func TestNotFoundTemplate(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/missing").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusNotFound).
		BodyContains("<title>404</title>").
		BodyContains("<h1>Page Not Found</h1>")
}
