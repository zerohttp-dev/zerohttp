package main

import (
	"net/http"
	"testing"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func mustApp(t *testing.T) *zh.Server {
	t.Helper()
	app, err := newApp()
	if err != nil {
		t.Fatal(err)
	}
	return app
}

func TestIndex(t *testing.T) {
	w := zhtest.Serve(mustApp(t), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		HeaderContains("Content-Type", "text/html").
		BodyContains("<title>Welcome - My App</title>").
		BodyContains("<h1>Hello, World!</h1>").
		BodyContains("This is a simple zerohttp example app.")
}

func TestAbout(t *testing.T) {
	w := zhtest.Serve(mustApp(t), zhtest.NewRequest(http.MethodGet, "/about").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains("<title>About - My App</title>").
		BodyContains("<h1>About Our App</h1>").
		BodyContains("Built with zerohttp framework.")
}

func TestNotFound(t *testing.T) {
	w := zhtest.Serve(mustApp(t), zhtest.NewRequest(http.MethodGet, "/missing").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusNotFound).
		BodyContains("<title>404 - Page Not Found - My App</title>").
		BodyContains("<h1>Page Not Found</h1>").
		BodyContains("Back to Home")
}
