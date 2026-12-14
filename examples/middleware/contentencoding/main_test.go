package main

import (
	"net/http"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func postWithEncoding(t *testing.T, encoding string) *http.Request {
	t.Helper()
	builder := zhtest.NewRequest(http.MethodPost, "/api/data").
		WithBody(strings.NewReader("payload"))
	if encoding != "" {
		builder = builder.WithHeader("Content-Encoding", encoding)
	}
	return builder.Build()
}

func TestGzipAllowed(t *testing.T) {
	w := zhtest.Serve(newApp(), postWithEncoding(t, "gzip"))
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "Data received with valid encoding")
}

func TestIdentityAllowed(t *testing.T) {
	w := zhtest.Serve(newApp(), postWithEncoding(t, "identity"))
	zhtest.AssertWith(t, w).IsSuccess()
}

func TestUnsupportedEncodingRejected(t *testing.T) {
	w := zhtest.Serve(newApp(), postWithEncoding(t, "br"))
	zhtest.AssertWith(t, w).
		Status(http.StatusUnsupportedMediaType).
		IsProblemDetail().
		ProblemDetailStatus(http.StatusUnsupportedMediaType).
		HeaderContains("Accept-Encoding", "gzip")
}
