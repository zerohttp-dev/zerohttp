package openapi

import (
	"net/http"
	"strings"
	"testing"

	zh "go.zerohttp.dev/zerohttp/v2"
)

func TestDeriveOperationID(t *testing.T) {
	tests := []struct {
		method string
		path   string
		want   string
	}{
		{http.MethodGet, "/", "getRoot"},
		{http.MethodGet, "/{$}", "getRoot"},
		{http.MethodGet, "/users", "getUsers"},
		{http.MethodPost, "/users", "postUsers"},
		{http.MethodGet, "/users/{id}", "getUsersById"},
		{http.MethodPatch, "/users/{id}", "patchUsersById"},
		{http.MethodDelete, "/users/{id}", "deleteUsersById"},
		{http.MethodGet, "/files/{path}", "getFilesByPath"},
		{http.MethodGet, "/users/{userID}/posts/{postID}", "getUsersByUserIDPostsByPostID"},
		{http.MethodGet, "/user-profiles", "getUserProfiles"},
		{http.MethodGet, "/v1.0/users", "getV10Users"},
		{http.MethodGet, "/users/{}", "getUsers"},
	}

	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			if got := deriveOperationID(tt.method, tt.path); got != tt.want {
				t.Fatalf("deriveOperationID(%q, %q) = %q, want %q", tt.method, tt.path, got, tt.want)
			}
		})
	}
}

func TestCollectRejectsDuplicateOperationIDs(t *testing.T) {
	tests := []struct {
		name   string
		routes func(router zh.Router)
	}{
		{
			name: "explicit",
			routes: func(router zh.Router) {
				router.GET("/users", Handler[NoBody, testUserResp](
					Endpoint{OperationID: "same"},
					func(http.ResponseWriter, *http.Request, *NoBody) (*testUserResp, error) {
						return &testUserResp{}, nil
					},
				))
				router.POST("/users", Handler[NoBody, testUserResp](
					Endpoint{OperationID: "same"},
					func(http.ResponseWriter, *http.Request, *NoBody) (*testUserResp, error) {
						return &testUserResp{}, nil
					},
				))
			},
		},
		{
			name: "derived and explicit",
			routes: func(router zh.Router) {
				router.GET("/users", Handler[NoBody, testUserResp](
					Endpoint{},
					func(http.ResponseWriter, *http.Request, *NoBody) (*testUserResp, error) {
						return &testUserResp{}, nil
					},
				))
				router.GET("/accounts", Handler[NoBody, testUserResp](
					Endpoint{OperationID: "getUsers"},
					func(http.ResponseWriter, *http.Request, *NoBody) (*testUserResp, error) {
						return &testUserResp{}, nil
					},
				))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := zh.NewRouter()
			tt.routes(router)

			_, err := Collect(router, Config{
				Info: Info{Title: "Users API", Version: "1.0.0"},
			})
			if err == nil {
				t.Fatal("Collect() accepted duplicate operation IDs")
			}
			if !strings.Contains(err.Error(), "duplicate operation ID") {
				t.Fatalf("error = %v, want a duplicate operation ID error", err)
			}
		})
	}
}
