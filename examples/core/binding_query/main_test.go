package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestSearchQueryBinding(t *testing.T) {
	req := zhtest.NewRequest(http.MethodGet, "/search?q=golang&category=tech&tags=api&tags=web").Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("query", "golang").
		JSONPathEqual("category", "tech").
		JSONPathEqual("tags.0", "api").
		JSONPathEqual("tags.1", "web")
}

func TestItemsDefaultsAndCaps(t *testing.T) {
	req := zhtest.NewRequest(http.MethodGet, "/items?page=0&limit=500&is_admin=true").Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("page", 1).
		JSONPathEqual("limit", 100).
		JSONPathEqual("is_admin", true).
		JSONPathEqual("is_admin_provided", true)
}

func TestInvalidQueryValue(t *testing.T) {
	req := zhtest.NewRequest(http.MethodGet, "/items?page=not-a-number").Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		IsClientError().
		IsProblemDetail().
		ProblemDetailStatus(http.StatusBadRequest)
}
