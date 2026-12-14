package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestTrustedProxyUsesForwardedFor(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").
		WithRemoteAddr("127.0.0.1:1234").
		WithHeader("X-Forwarded-For", "203.0.113.7").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("remote_addr", "203.0.113.7:1234").
		JSONPathEqual("real_ip", "203.0.113.7:1234")
}

func TestUntrustedProxyIgnoresForwardedFor(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").
		WithRemoteAddr("192.0.2.1:1234").
		WithHeader("X-Forwarded-For", "203.0.113.7").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("remote_addr", "192.0.2.1:1234")
}

func TestNoForwardingHeaders(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").
		WithRemoteAddr("127.0.0.1:1234").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("remote_addr", "127.0.0.1:1234")
}

func TestXRealIPExtractor(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/nginx").
		WithRemoteAddr("192.0.2.1:5678").
		WithHeader("X-Real-IP", "198.51.100.9").
		WithHeader("X-Forwarded-For", "203.0.113.7").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("remote_addr", "198.51.100.9:5678")
}

func TestRemoteAddrExtractorIgnoresHeaders(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/direct").
		WithRemoteAddr("192.0.2.1:5678").
		WithHeader("X-Forwarded-For", "203.0.113.7").
		WithHeader("X-Real-IP", "198.51.100.9").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("remote_addr", "192.0.2.1:5678")
}
