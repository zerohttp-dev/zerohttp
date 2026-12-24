package openapi

import (
	"net/http"
	"strings"
	"testing"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/httpx"
)

func TestCommonLeadingSegments(t *testing.T) {
	tests := []struct {
		name  string
		paths []string
		want  []string
	}{
		{name: "none"},
		{name: "diverges", paths: []string{"/api/users", "/v1/users"}},
		{name: "common", paths: []string{"/api/users", "/api/items"}, want: []string{"api"}},
		{name: "parameter", paths: []string{"/api/{id}", "/api/{id}/items"}, want: []string{"api"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := commonLeadingSegments(tt.paths)
			if len(got) != len(tt.want) {
				t.Fatalf("commonLeadingSegments() = %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("commonLeadingSegments() = %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestValidateSecurityNames(t *testing.T) {
	if err := validateSecurityNames(nil, nil); err != nil {
		t.Fatalf("validateSecurityNames(nil) = %v", err)
	}
	if err := validateSecurityNames([]string{"ok"}, map[string]bool{"ok": true}); err != nil {
		t.Fatalf("validateSecurityNames(ok) = %v", err)
	}
	if err := validateSecurityNames([]string{"missing"}, nil); err == nil || !strings.Contains(err.Error(), "not declared") {
		t.Fatalf("validateSecurityNames(missing) = %v", err)
	}
	if err := validateSecurityNames([]string{""}, nil); err == nil || !strings.Contains(err.Error(), "must not be empty") {
		t.Fatalf("validateSecurityNames(empty) = %v", err)
	}
}

func TestCollect_EndpointStatusError(t *testing.T) {
	router := zh.NewRouter()
	// Bypass Handler's own validation to cover Collect's check of metadata
	// that was mutated after the handler was built.
	router.GET("/bad-status", &typedHandler[NoBody, testUserResp]{
		endpoint: Endpoint{Status: 600},
	})

	_, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}})
	if err == nil || !strings.Contains(err.Error(), "not a final HTTP status code") {
		t.Fatalf("Collect() error = %v", err)
	}
}

func TestCollect_ErrorStatusResponse(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/bad-request", Handler(
		Endpoint{Status: http.StatusBadRequest},
		func(w http.ResponseWriter, r *http.Request, req *NoBody) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	doc, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	response := doc.Paths["/bad-request"].Get.Responses["400"]
	if response == nil || response.Content[httpx.MIMEApplicationJSON] == nil {
		t.Fatalf("400 response = %+v, want a JSON success body", response)
	}
	if response.Content[httpx.MIMEApplicationProblemJSON] != nil {
		t.Fatal("400 response was documented twice")
	}
}

func TestCollect_PathParameterExampleError(t *testing.T) {
	type req struct {
		ID int `path:"id" json:"id" example:"not-a-number"`
	}

	router := zh.NewRouter()
	router.GET("/bad-example/{id}", Handler(
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *req) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	_, err := Collect(router, Config{Info: Info{Title: "T", Version: "1"}})
	if err == nil || !strings.Contains(err.Error(), "path parameter id") {
		t.Fatalf("Collect() error = %v", err)
	}
}
