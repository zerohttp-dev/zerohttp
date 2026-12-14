package main

import (
	"net/http"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func postWithContentType(path, contentType, body string) *http.Request {
	return zhtest.NewRequest(http.MethodPost, path).
		WithHeader("Content-Type", contentType).
		WithBody(strings.NewReader(body)).
		Build()
}

func TestAllowedCharset(t *testing.T) {
	w := zhtest.Serve(newApp(), postWithContentType("/api/data", "application/json; charset=utf-8", "{}"))
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "Data received with valid charset")
}

func TestMissingCharsetRejected(t *testing.T) {
	w := zhtest.Serve(newApp(), postWithContentType("/api/data", "application/json", "{}"))
	zhtest.AssertWith(t, w).
		Status(http.StatusUnsupportedMediaType).
		IsProblemDetail().
		ProblemDetailStatus(http.StatusUnsupportedMediaType)
}

func TestUnsupportedCharsetRejected(t *testing.T) {
	w := zhtest.Serve(newApp(), postWithContentType("/api/data", "application/json; charset=latin1", "{}"))
	zhtest.AssertWith(t, w).
		Status(http.StatusUnsupportedMediaType).
		ProblemDetailStatus(http.StatusUnsupportedMediaType).
		JSONPathEqual("allowedCharsets.0", "utf-8")
}
