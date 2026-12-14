package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestRoot(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "Hello, World!")
}

func TestProblemDetailError(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/error").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusNotFound).
		IsProblemDetail().
		ProblemDetailStatus(http.StatusNotFound).
		ProblemDetailType("https://example.com/probs/not-found").
		ProblemDetailDetail("The requested resource was not found")
}

func TestSimpleValidationProblem(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodPost, "/validate-simple").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusUnprocessableEntity).
		IsProblemDetail().
		ProblemDetailStatus(http.StatusUnprocessableEntity).
		ProblemDetailDetail("Validation failed").
		JSONPathEqual("errors.0.detail", "must be positive")
}

func TestCustomValidationProblem(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodPost, "/validate-custom").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusUnprocessableEntity).
		IsProblemDetail().
		ProblemDetailStatus(http.StatusUnprocessableEntity).
		ProblemDetailDetail("Custom validation failed").
		JSONPathEqual("errors.0.code", "INVALID_AGE").
		JSONPathEqual("errors.0.field", "age").
		JSONPathEqual("errors.0.issue", "must be positive")
}
