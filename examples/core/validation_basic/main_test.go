package main

import (
	"net/http"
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
		JSONPathEqual("email", "alice@example.com")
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
		IsProblemDetail().
		ProblemDetailStatus(http.StatusUnprocessableEntity).
		JSONPathExists("errors.0")
}

func TestPatchUser(t *testing.T) {
	req := zhtest.NewRequest(http.MethodPatch, "/users/1").
		WithJSON(map[string]any{"name": "Bob"}).
		Build()
	w := zhtest.Serve(newApp(), req)
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("name", "Bob")

	req = zhtest.NewRequest(http.MethodPatch, "/users/1").
		WithJSON(map[string]any{"age": 200}).
		Build()
	w = zhtest.Serve(newApp(), req)
	zhtest.AssertWith(t, w).
		Status(http.StatusUnprocessableEntity).
		ProblemDetailStatus(http.StatusUnprocessableEntity)
}
