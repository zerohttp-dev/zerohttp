package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestHealth(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/health").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("status", "healthy")
}

func TestEmbeddedFiles(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/static/hello.txt").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains("Hello, World!")

	w = zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/static/hello.html").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		HeaderContains("Content-Type", "text/html").
		BodyContains("Hello World Page")
}

func TestDirectoryFiles(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/uploads/hello.txt").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains("Hello, World!")
}

func TestMissingFile(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/static/missing.txt").Build())
	zhtest.AssertWith(t, w).Status(http.StatusNotFound)
}
