package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestCreateAndGetUser(t *testing.T) {
	store := NewUserStore()
	app := newApp(store)

	create := zhtest.NewRequest(http.MethodPost, "/users").
		WithJSON(map[string]any{"name": "Carol", "age": 41}).
		Build()
	w := zhtest.Serve(app, create)
	zhtest.AssertWith(t, w).
		Status(http.StatusCreated).
		JSONPathEqual("id", 1).
		JSONPathEqual("name", "Carol").
		JSONPathEqual("age", 41)

	get := zhtest.NewRequest(http.MethodGet, "/users/1").Build()
	w = zhtest.Serve(app, get)
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("name", "Carol").
		JSONPathEqual("age", 41)
}

func TestCreateUserRequiresName(t *testing.T) {
	store := NewUserStore()
	app := newApp(store)

	req := zhtest.NewRequest(http.MethodPost, "/users").
		WithJSON(map[string]any{"age": 20}).
		Build()
	w := zhtest.Serve(app, req)

	zhtest.AssertWith(t, w).
		IsClientError().
		IsProblemDetail().
		ProblemDetailStatus(http.StatusBadRequest)
}

func TestUpdateAndDeleteUser(t *testing.T) {
	store := NewUserStore()
	store.users[1] = User{ID: 1, Name: "Alice", Age: 30}
	store.nextID = 2
	app := newApp(store)

	update := zhtest.NewRequest(http.MethodPut, "/users/1").
		WithJSON(map[string]any{"name": "Alicia"}).
		Build()
	w := zhtest.Serve(app, update)
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("name", "Alicia").
		JSONPathEqual("age", 30)

	del := zhtest.NewRequest(http.MethodDelete, "/users/1").Build()
	w = zhtest.Serve(app, del)
	zhtest.AssertWith(t, w).IsSuccess()

	get := zhtest.NewRequest(http.MethodGet, "/users/1").Build()
	w = zhtest.Serve(app, get)
	zhtest.AssertWith(t, w).Status(http.StatusNotFound)
}

func TestListUsers(t *testing.T) {
	store := NewUserStore()
	store.users[1] = User{ID: 1, Name: "Alice", Age: 30}
	store.users[2] = User{ID: 2, Name: "Bob", Age: 25}
	store.nextID = 3
	app := newApp(store)

	req := zhtest.NewRequest(http.MethodGet, "/users").Build()
	w := zhtest.Serve(app, req)

	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("count", 2)
}
