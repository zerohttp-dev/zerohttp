package main

import (
	"net/http"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestCreateUserValid(t *testing.T) {
	req := zhtest.NewRequest(http.MethodPost, "/users").
		WithJSON(map[string]any{
			"name":     "Alice",
			"email":    "alice@example.com",
			"age":      30,
			"username": "alice123",
		}).
		Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		Status(http.StatusCreated).
		JSONPathEqual("message", "User created").
		JSONPathEqual("name", "Alice").
		JSONPathEqual("email", "alice@example.com").
		JSONPathEqual("username", "alice123")
}

func TestCreateUserInvalid(t *testing.T) {
	req := zhtest.NewRequest(http.MethodPost, "/users").
		WithJSON(map[string]any{
			"name":     "A",
			"email":    "not-an-email",
			"age":      5,
			"username": "a",
		}).
		Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		Status(http.StatusUnprocessableEntity).
		ProblemDetailStatus(http.StatusUnprocessableEntity).
		JSONPathEqual("errors.Email", "failed email validation").
		JSONPathEqual("errors.Name", "failed min validation")
}

func TestCreateUserInvalidJSON(t *testing.T) {
	req := zhtest.NewRequest(http.MethodPost, "/users").
		WithHeader("Content-Type", "application/json").
		WithBody(strings.NewReader("{")).
		Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).IsClientError()
}
