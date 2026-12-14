package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func validBulkBody() map[string]any {
	return map[string]any{
		"tags":       []string{"abc", "def"},
		"recipients": []string{"a@example.com", "b@example.com"},
		"products": []map[string]any{
			{"sku": "ABCDEFGHIJ", "name": "Widget", "price": 9.99},
		},
	}
}

func TestBulkCreateValid(t *testing.T) {
	req := zhtest.NewRequest(http.MethodPost, "/bulk").WithJSON(validBulkBody()).Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		Status(http.StatusCreated).
		JSONPathEqual("message", "Bulk operation completed").
		JSONPathEqual("tags_count", 2).
		JSONPathEqual("products_count", 1)
}

func TestBulkCreateInvalidTag(t *testing.T) {
	body := validBulkBody()
	body["tags"] = []string{"ab"}
	req := zhtest.NewRequest(http.MethodPost, "/bulk").WithJSON(body).Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		Status(http.StatusUnprocessableEntity).
		ProblemDetailStatus(http.StatusUnprocessableEntity)
}

func validOrganizationBody() map[string]any {
	return map[string]any{
		"name": "Acme",
		"slug": "acme",
		"owner": map[string]any{
			"name":  "Alice",
			"email": "alice@example.com",
			"role":  "admin",
		},
		"admins": []map[string]any{
			{"name": "Bob", "email": "bob@example.com", "role": "member"},
		},
		"billing": map[string]any{"plan": "free"},
	}
}

func TestCreateOrganizationValid(t *testing.T) {
	req := zhtest.NewRequest(http.MethodPost, "/organizations").WithJSON(validOrganizationBody()).Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		Status(http.StatusCreated).
		JSONPathEqual("message", "Organization created").
		JSONPathEqual("name", "Acme").
		JSONPathEqual("slug", "acme").
		JSONPathEqual("owner", "alice@example.com").
		JSONPathEqual("plan", "free")
}

func TestCreateOrganizationInvalidOwnerEmail(t *testing.T) {
	body := validOrganizationBody()
	body["owner"].(map[string]any)["email"] = "bad"
	req := zhtest.NewRequest(http.MethodPost, "/organizations").WithJSON(body).Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		Status(http.StatusUnprocessableEntity).
		ProblemDetailStatus(http.StatusUnprocessableEntity)
}

func TestCreateOrganizationPaidPlanRequiresCard(t *testing.T) {
	body := validOrganizationBody()
	body["billing"] = map[string]any{"plan": "pro"}
	req := zhtest.NewRequest(http.MethodPost, "/organizations").WithJSON(body).Build()
	w := zhtest.Serve(newApp(), req)
	zhtest.AssertWith(t, w).
		Status(http.StatusUnprocessableEntity).
		ProblemDetailStatus(http.StatusUnprocessableEntity)

	body["billing"] = map[string]any{"plan": "pro", "card_token": "tok_test"}
	req = zhtest.NewRequest(http.MethodPost, "/organizations").WithJSON(body).Build()
	w = zhtest.Serve(newApp(), req)
	zhtest.AssertWith(t, w).
		Status(http.StatusCreated).
		JSONPathEqual("plan", "pro")
}
