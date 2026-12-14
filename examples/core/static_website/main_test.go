package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestIndex(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		HeaderContains("Content-Type", "text/html").
		BodyContains("Hello World!")
}

func TestMissingFallsBackToIndex(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/missing").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains("Hello World!")
}
