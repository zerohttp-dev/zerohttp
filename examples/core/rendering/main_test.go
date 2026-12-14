package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestJSONAndText(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/json").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "Hello, JSON!").
		JSONPathEqual("count", 42)

	w = zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/text").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Body("Hello, Text!")
}

func TestHTMLAndBlob(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/html").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		HeaderContains("Content-Type", "text/html").
		BodyContains("<h1>Hello, HTML!</h1>")

	w = zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/blob").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		HeaderContains("Content-Type", "image/png").
		BodyNotEmpty()
}

func TestStreamAndFile(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/stream").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains("Third line")

	w = zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/file").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains("package main")
}

func TestProblemDetail(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/error").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusBadRequest).
		IsProblemDetail().
		ProblemDetailStatus(http.StatusBadRequest).
		ProblemDetailExtension("field", "email").
		ProblemDetailExtension("reason", "Email format is invalid")
}
