package main

import (
	"bytes"
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestRequestBodyWithinLimit(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodPost, "/api/data").
		WithBytes([]byte("hello")).
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("size", 5)
}

func TestRequestBodyAtLimit(t *testing.T) {
	body := bytes.Repeat([]byte("a"), 100*1024)
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodPost, "/api/data").
		WithBytes(body).
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("size", 100*1024)
}

func TestRequestBodyOverLimit(t *testing.T) {
	body := bytes.Repeat([]byte("a"), 100*1024+1)
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodPost, "/api/data").
		WithBytes(body).
		Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusRequestEntityTooLarge).
		IsProblemDetail().
		ProblemDetailDetail("Request body exceeds maximum allowed size")
}

func TestWebhookOverLimit(t *testing.T) {
	body := bytes.Repeat([]byte("a"), 100*1024+1)
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodPost, "/api/webhook").
		WithBytes(body).
		Build())
	zhtest.AssertWith(t, w).Status(http.StatusRequestEntityTooLarge)
}
