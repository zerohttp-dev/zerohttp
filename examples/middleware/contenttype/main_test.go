package main

import (
	"net/http"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestJSONAllowed(t *testing.T) {
	req := zhtest.NewRequest(http.MethodPost, "/api/data").
		WithHeader("Content-Type", "application/json").
		WithBody(strings.NewReader("{}")).
		Build()
	w := zhtest.Serve(newApp(), req)
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "JSON data received")
}

func TestTextRejected(t *testing.T) {
	req := zhtest.NewRequest(http.MethodPost, "/api/data").
		WithHeader("Content-Type", "text/plain").
		WithBody(strings.NewReader("hello")).
		Build()
	w := zhtest.Serve(newApp(), req)
	zhtest.AssertWith(t, w).
		Status(http.StatusUnsupportedMediaType).
		IsProblemDetail().
		ProblemDetailStatus(http.StatusUnsupportedMediaType).
		JSONPathEqual("supportedTypes.0", "application/json")
}

func TestMissingContentTypeRejected(t *testing.T) {
	req := zhtest.NewRequest(http.MethodPost, "/api/data").
		WithBody(strings.NewReader("{}")).
		Build()
	w := zhtest.Serve(newApp(), req)
	zhtest.AssertWith(t, w).
		Status(http.StatusUnsupportedMediaType).
		ProblemDetailStatus(http.StatusUnsupportedMediaType)
}
