package main

import (
	"context"
	"log"
	"net/http"
	"sort"
	"sync"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/openapi"
)

// UserResponse is the JSON response body for a user.
type UserResponse struct {
	ID   int    `json:"id" doc:"User identifier" example:"1"`
	Name string `json:"name" doc:"Display name" example:"Alice"`
	Age  int    `json:"age" doc:"Age in years" example:"30"`
}

// UserCreateRequest is the body of POST /users.
type UserCreateRequest struct {
	Name string `json:"name" validate:"required,min=2,max=50" doc:"Display name" example:"Alice"`
	Age  int    `json:"age" validate:"gte=0,lte=150" doc:"Age in years" example:"30"`
}

// UserPathRequest is the request for routes addressing a single user.
type UserPathRequest struct {
	ID int `path:"id" json:"-" validate:"required,gte=1" doc:"User identifier" example:"1"`
}

// UsersListRequest is the query for GET /users.
type UsersListRequest struct {
	Limit int `query:"limit" json:"-" validate:"omitempty,gte=1,lte=100" doc:"Maximum number of users" example:"10"`
}

// UsersListResponse is the body of GET /users.
type UsersListResponse struct {
	Users []UserResponse `json:"users" doc:"Users matching the request"`
}

// UserStore is a small in-memory store.
type UserStore struct {
	mu     sync.RWMutex
	users  map[int]UserResponse
	nextID int
}

func NewUserStore() *UserStore {
	return &UserStore{
		users:  make(map[int]UserResponse),
		nextID: 1,
	}
}

func (s *UserStore) list(limit int) *UsersListResponse {
	s.mu.RLock()
	defer s.mu.RUnlock()

	users := make([]UserResponse, 0, len(s.users))
	for _, user := range s.users {
		users = append(users, user)
	}
	sort.Slice(users, func(i, j int) bool { return users[i].ID < users[j].ID })

	if limit > 0 && len(users) > limit {
		users = users[:limit]
	}
	return &UsersListResponse{Users: users}
}

func (s *UserStore) create(req *UserCreateRequest) *UserResponse {
	s.mu.Lock()
	defer s.mu.Unlock()

	user := UserResponse{ID: s.nextID, Name: req.Name, Age: req.Age}
	s.users[user.ID] = user
	s.nextID++
	return &user
}

func (s *UserStore) get(id int) (*UserResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, ok := s.users[id]
	if !ok {
		return nil, zh.NewProblemDetail(http.StatusNotFound, "user not found")
	}
	return &user, nil
}

func (s *UserStore) delete(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.users[id]; !ok {
		return zh.NewProblemDetail(http.StatusNotFound, "user not found")
	}
	delete(s.users, id)
	return nil
}

func main() {
	store := NewUserStore()
	app, err := newApp(store)
	if err != nil {
		log.Fatal(err)
	}

	log.Fatal(app.Start(context.Background()))
}

func newApp(store *UserStore) (*zh.Server, error) {
	app := zh.New()

	app.GET("/users", openapi.Handler[UsersListRequest, UsersListResponse](
		openapi.Endpoint{OperationID: "listUsers", Summary: "List users", Tags: []string{"users"}},
		func(w http.ResponseWriter, r *http.Request, req *UsersListRequest) (*UsersListResponse, error) {
			return store.list(req.Limit), nil
		},
	))

	app.POST("/users", openapi.Handler[UserCreateRequest, UserResponse](
		openapi.Endpoint{
			OperationID: "createUser",
			Summary:     "Create a user",
			Status:      http.StatusCreated,
			Tags:        []string{"users"},
		},
		func(w http.ResponseWriter, r *http.Request, req *UserCreateRequest) (*UserResponse, error) {
			return store.create(req), nil
		},
	))

	app.GET("/users/{id}", openapi.Handler[UserPathRequest, UserResponse](
		openapi.Endpoint{OperationID: "getUser", Summary: "Get a user", Tags: []string{"users"}},
		func(w http.ResponseWriter, r *http.Request, req *UserPathRequest) (*UserResponse, error) {
			return store.get(req.ID)
		},
	))

	app.DELETE("/users/{id}", openapi.Handler[UserPathRequest, openapi.NoContent](
		openapi.Endpoint{OperationID: "deleteUser", Summary: "Delete a user", Tags: []string{"users"}},
		func(w http.ResponseWriter, r *http.Request, req *UserPathRequest) (*openapi.NoContent, error) {
			if err := store.delete(req.ID); err != nil {
				return nil, err
			}
			return &openapi.NoContent{}, nil
		},
	))

	_, err := openapi.Collect(app, openapi.Config{
		Info: openapi.Info{
			Title:       "Users API",
			Description: "Example API generated from typed handlers.",
			Version:     "1.0.0",
		},
		Servers:       []openapi.Server{{URL: "http://localhost:8080"}},
		Tags:          []openapi.Tag{{Name: "users", Description: "User management"}},
		ServeDocument: true,
	})
	if err != nil {
		return nil, err
	}

	return app, nil
}
