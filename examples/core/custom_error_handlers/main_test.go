package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestRoot(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Body("Hello, World!")
}

func TestCustomNotFound(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/missing").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusNotFound).
		BodyContains("gone on vacation")
}

func TestCustomMethodNotAllowed(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodPost, "/").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusMethodNotAllowed).
		BodyContains("isn't welcome here")
}
