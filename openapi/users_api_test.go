package openapi

import (
	"encoding/json"
	"net/http"
	"testing"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

// These types mirror examples/core/openapi. The generated document is checked
// in as the first client-generation conformance fixture.

type UserResponse struct {
	ID   int    `json:"id" doc:"User identifier" example:"1"`
	Name string `json:"name" doc:"Display name" example:"Alice"`
	Age  int    `json:"age" doc:"Age in years" example:"30"`
}

type UserCreateRequest struct {
	Name string `json:"name" validate:"required,min=2,max=50" doc:"Display name" example:"Alice"`
	Age  int    `json:"age" validate:"gte=0,lte=150" doc:"Age in years" example:"30"`
}

type UserPathRequest struct {
	ID int `path:"id" json:"-" validate:"required,gte=1" doc:"User identifier" example:"1"`
}

type UsersListRequest struct {
	Limit int `query:"limit" json:"-" validate:"omitempty,gte=1,lte=100" doc:"Maximum number of users" example:"10"`
}

type UsersListResponse struct {
	Users []UserResponse `json:"users" doc:"Users matching the request"`
}

func newUsersAPIRouter() zh.Router {
	router := zh.NewRouter()

	router.GET("/users", Handler[UsersListRequest, UsersListResponse](
		Endpoint{OperationID: "listUsers", Summary: "List users", Tags: []string{"users"}},
		func(http.ResponseWriter, *http.Request, *UsersListRequest) (*UsersListResponse, error) {
			return &UsersListResponse{}, nil
		},
	))

	router.POST("/users", Handler[UserCreateRequest, UserResponse](
		Endpoint{
			OperationID: "createUser",
			Summary:     "Create a user",
			Status:      http.StatusCreated,
			Tags:        []string{"users"},
		},
		func(http.ResponseWriter, *http.Request, *UserCreateRequest) (*UserResponse, error) {
			return &UserResponse{}, nil
		},
	))

	router.GET("/users/{id}", Handler[UserPathRequest, UserResponse](
		Endpoint{OperationID: "getUser", Summary: "Get a user", Tags: []string{"users"}},
		func(http.ResponseWriter, *http.Request, *UserPathRequest) (*UserResponse, error) {
			return &UserResponse{}, nil
		},
	))

	router.DELETE("/users/{id}", Handler[UserPathRequest, NoContent](
		Endpoint{OperationID: "deleteUser", Summary: "Delete a user", Tags: []string{"users"}},
		func(http.ResponseWriter, *http.Request, *UserPathRequest) (*NoContent, error) {
			return &NoContent{}, nil
		},
	))

	return router
}

func TestUsersAPIDocumentGolden(t *testing.T) {
	doc, err := Collect(newUsersAPIRouter(), Config{
		Info: Info{
			Title:       "Users API",
			Description: "Example API generated from typed handlers.",
			Version:     "1.0.0",
		},
		Servers: []Server{{URL: "http://localhost:8080"}},
		Tags:    []Tag{{Name: "users", Description: "User management"}},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatalf("MarshalIndent() error = %v", err)
	}
	data = append(data, '\n')

	zhtest.AssertGoldenBytes(t, data, "users-api.json")
}
