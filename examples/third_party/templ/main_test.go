package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestHomePage(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		HeaderContains(httpx.HeaderContentType, "text/html").
		HeaderContains(httpx.HeaderContentSecurityPolicy, "default-src 'self'").
		BodyContains("Hello from Templ!").
		BodyContains("Type-safe components")
}

func TestAboutPage(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/about").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains("About Our App").
		BodyContains("Built with zerohttp and Templ")
}

func TestNotFound(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/missing").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusNotFound).
		BodyContains("Page Not Found").
		BodyContains("404")
}
