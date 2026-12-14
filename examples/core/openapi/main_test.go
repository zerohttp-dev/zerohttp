package main

import (
	"net/http"
	"testing"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func mustApp(t *testing.T) *zh.Server {
	t.Helper()
	app, err := newApp(NewUserStore())
	if err != nil {
		t.Fatal(err)
	}
	return app
}

func createUser(t *testing.T, app *zh.Server, name string, age int) {
	t.Helper()
	req := zhtest.NewRequest(http.MethodPost, "/users").
		WithJSON(map[string]any{"name": name, "age": age}).
		Build()
	w := zhtest.Serve(app, req)
	zhtest.AssertWith(t, w).Status(http.StatusCreated)
}

func TestCreateAndGetUser(t *testing.T) {
	app := mustApp(t)

	req := zhtest.NewRequest(http.MethodPost, "/users").
		WithJSON(map[string]any{"name": "Alice", "age": 30}).
		Build()
	w := zhtest.Serve(app, req)
	zhtest.AssertWith(t, w).
		Status(http.StatusCreated).
		JSONPathEqual("id", 1).
		JSONPathEqual("name", "Alice").
		JSONPathEqual("age", 30)

	w = zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/users/1").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("name", "Alice")

	w = zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/users/99").Build())
	zhtest.AssertWith(t, w).Status(http.StatusNotFound)
}

func TestListUsersLimit(t *testing.T) {
	app := mustApp(t)
	createUser(t, app, "Alice", 30)
	createUser(t, app, "Bob", 25)

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/users?limit=1").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("users.0.name", "Alice").
		JSONPathNotExists("users.1")
}

func TestDeleteUser(t *testing.T) {
	app := mustApp(t)
	createUser(t, app, "Alice", 30)

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodDelete, "/users/1").Build())
	zhtest.AssertWith(t, w).Status(http.StatusNoContent)

	w = zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/users/1").Build())
	zhtest.AssertWith(t, w).Status(http.StatusNotFound)
}

func TestCreateUserValidation(t *testing.T) {
	app := mustApp(t)

	req := zhtest.NewRequest(http.MethodPost, "/users").
		WithJSON(map[string]any{"name": "A", "age": 200}).
		Build()
	w := zhtest.Serve(app, req)
	zhtest.AssertWith(t, w).Status(http.StatusUnprocessableEntity)
}

func TestOpenAPIDocument(t *testing.T) {
	app := mustApp(t)

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/openapi.json").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("info.title", "Users API").
		JSONPathEqual("info.version", "1.0.0").
		JSONPathExists("paths")
}
