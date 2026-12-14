package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestUserParam(t *testing.T) {
	req := zhtest.NewRequest(http.MethodGet, "/users/42").Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("user_id", "42").
		JSONPathEqual("type", "string")
}

func TestPostParams(t *testing.T) {
	req := zhtest.NewRequest(http.MethodGet, "/users/12/posts/34").Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("user_id", 12).
		JSONPathEqual("post_id", 34).
		JSONPathEqual("message", "Fetched post 34 for user 12")
}

func TestInvalidPostParam(t *testing.T) {
	req := zhtest.NewRequest(http.MethodGet, "/users/abc/posts/34").Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		IsClientError().
		IsProblemDetail().
		ProblemDetailStatus(http.StatusBadRequest)
}
