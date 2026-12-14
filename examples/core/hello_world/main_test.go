package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestHelloWorld(t *testing.T) {
	req := zhtest.NewRequest(http.MethodGet, "/hello/Alex").Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "Hello, Alex!")
}
