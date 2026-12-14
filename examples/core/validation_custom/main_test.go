package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

const (
	testCustomerID = "123e4567-e89b-12d3-a456-426614174000"
	testProductID  = "123e4567-e89b-12d3-a456-426614174001"
)

func validOrderBody() map[string]any {
	return map[string]any{
		"customer_id": testCustomerID,
		"items": []map[string]any{
			{"product_id": testProductID, "quantity": 2, "price": 10.5},
		},
		"status":   "pending",
		"discount": 1.0,
		"total":    21.0,
	}
}

func TestCreateOrderValid(t *testing.T) {
	req := zhtest.NewRequest(http.MethodPost, "/orders").WithJSON(validOrderBody()).Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		Status(http.StatusCreated).
		JSONPathEqual("message", "Order created").
		JSONPathEqual("customer_id", testCustomerID).
		JSONPathEqual("item_count", 1).
		JSONPathEqual("total", 20)
}

func TestCreateOrderInvalidTotal(t *testing.T) {
	body := validOrderBody()
	body["total"] = 99.0
	req := zhtest.NewRequest(http.MethodPost, "/orders").WithJSON(body).Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		Status(http.StatusUnprocessableEntity).
		ProblemDetailStatus(http.StatusUnprocessableEntity).
		JSONPathExists("errors.0")
}

func TestCreateOrderInvalidUUID(t *testing.T) {
	body := validOrderBody()
	body["customer_id"] = "not-a-uuid"
	req := zhtest.NewRequest(http.MethodPost, "/orders").WithJSON(body).Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		Status(http.StatusUnprocessableEntity).
		ProblemDetailStatus(http.StatusUnprocessableEntity)
}

func TestRegisterValid(t *testing.T) {
	req := zhtest.NewRequest(http.MethodPost, "/register").
		WithJSON(map[string]any{
			"email":            "alice@example.com",
			"password":         "Abcdefg1!",
			"confirm_password": "Abcdefg1!",
		}).
		Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		Status(http.StatusCreated).
		JSONPathEqual("email", "alice@example.com")
}

func TestRegisterWeakPassword(t *testing.T) {
	req := zhtest.NewRequest(http.MethodPost, "/register").
		WithJSON(map[string]any{
			"email":            "alice@example.com",
			"password":         "abcdefgh",
			"confirm_password": "abcdefgh",
		}).
		Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		Status(http.StatusUnprocessableEntity).
		ProblemDetailStatus(http.StatusUnprocessableEntity)
}

func TestRegisterPasswordMismatch(t *testing.T) {
	req := zhtest.NewRequest(http.MethodPost, "/register").
		WithJSON(map[string]any{
			"email":            "alice@example.com",
			"password":         "Abcdefg1!",
			"confirm_password": "Abcdefg2!",
		}).
		Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		Status(http.StatusUnprocessableEntity).
		ProblemDetailStatus(http.StatusUnprocessableEntity)
}
