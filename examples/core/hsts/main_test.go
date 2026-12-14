package main

import (
	"crypto/tls"
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestHSTSHeadersOnTLS(t *testing.T) {
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	req.TLS = &tls.ConnectionState{}

	w := zhtest.Serve(newApp(), req)
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "HSTS enabled!").
		JSONPathEqual("tls", true).
		Header("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
}

func TestNoHSTSOnPlainHTTP(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("tls", false).
		HeaderNotExists("Strict-Transport-Security")
}
