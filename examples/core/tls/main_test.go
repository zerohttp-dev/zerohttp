package main

import (
	"crypto/tls"
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestPlainHTTPRequest(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "Hello, World!").
		JSONPathEqual("tls", false)
}

func TestTLSRequest(t *testing.T) {
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	req.TLS = &tls.ConnectionState{}

	w := zhtest.Serve(newApp(), req)
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("tls", true)
}
