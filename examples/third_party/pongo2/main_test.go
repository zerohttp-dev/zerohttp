package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestIndexPage(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		HeaderContains(httpx.HeaderContentType, "text/html").
		BodyContains("Hello from Pongo2!").
		BodyContains("This is a zerohttp example using Pongo2 templates.")
}

func TestAboutPage(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/about").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains("About Our App").
		BodyContains("Built with zerohttp and Pongo2 templates.")
}

func TestNotFound(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/missing").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusNotFound).
		BodyContains("Page Not Found").
		BodyContains("404")
}
