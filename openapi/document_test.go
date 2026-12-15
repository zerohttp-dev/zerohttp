package openapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	zh "go.zerohttp.dev/zerohttp/v2"
)

func addTypedRoute(router zh.Router, pattern string) {
	router.GET(pattern, Handler[NoBody, testUserResp](Endpoint{},
		func(http.ResponseWriter, *http.Request, *NoBody) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))
}

func documentRoute(t *testing.T, router zh.Router, path string) http.Handler {
	t.Helper()
	h, ok := router.RouteHandler(http.MethodGet, path)
	if !ok {
		t.Fatalf("no document route at %s", path)
	}
	return h
}

func serveDocument(t *testing.T, h http.Handler) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	return rec
}

func TestCollectServesDocument(t *testing.T) {
	router := zh.NewRouter()
	addTypedRoute(router, "/users")

	if _, err := Collect(router, Config{
		Info:          Info{Title: "Users API", Version: "1.0.0"},
		ServeDocument: true,
	}); err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	rec := serveDocument(t, documentRoute(t, router, "/openapi.json"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	var doc Document
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode document: %v", err)
	}
	if _, exists := doc.Paths["/openapi.json"]; exists {
		t.Error("document route appeared in the document")
	}
}

func TestCollectDerivesDocumentPathFromMount(t *testing.T) {
	router := zh.NewRouter()
	addTypedRoute(router, "/api/widgets")
	addTypedRoute(router, "/api/widgets/{id}")

	if _, err := Collect(router, Config{
		Info:          Info{Title: "Widgets API", Version: "1.0.0"},
		ServeDocument: true,
	}); err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	rec := serveDocument(t, documentRoute(t, router, "/api/openapi.json"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	var doc Document
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode document: %v", err)
	}
	if _, exists := doc.Paths["/api/openapi.json"]; exists {
		t.Error("document route appeared in the document")
	}
	if _, ok := router.RouteHandler(http.MethodGet, "/openapi.json"); ok {
		t.Error("registered document at the root instead of the mount prefix")
	}
}

func TestCollectInferenceIgnoresPlainRoutes(t *testing.T) {
	router := zh.NewRouter()
	addTypedRoute(router, "/users")
	router.GET("/api/health", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))

	if _, err := Collect(router, Config{
		Info:          Info{Title: "Users API", Version: "1.0.0"},
		ServeDocument: true,
	}); err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	documentRoute(t, router, "/openapi.json")
	if _, ok := router.RouteHandler(http.MethodGet, "/api/openapi.json"); ok {
		t.Error("plain route influenced document path inference")
	}
}

func TestCollectRejectsRelativeDocumentPath(t *testing.T) {
	router := zh.NewRouter()
	addTypedRoute(router, "/users")

	_, err := Collect(router, Config{
		Info:          Info{Title: "Users API", Version: "1.0.0"},
		ServeDocument: true,
		DocumentPath:  "openapi.json",
	})
	if err == nil {
		t.Fatal("Collect() accepted a relative document path")
	}
	if _, ok := router.RouteHandler(http.MethodGet, "openapi.json"); ok {
		t.Error("registered a route for an invalid document path")
	}
}

func TestCollectExplicitDocumentPath(t *testing.T) {
	router := zh.NewRouter()
	addTypedRoute(router, "/widgets")

	_, err := Collect(router, Config{
		Info:          Info{Title: "Widgets API", Version: "1.0.0"},
		ServeDocument: true,
		DocumentPath:  "/docs/openapi.json",
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	documentRoute(t, router, "/docs/openapi.json")
}

func TestCollectDoesNotServeDocumentByDefault(t *testing.T) {
	router := zh.NewRouter()
	addTypedRoute(router, "/widgets")

	_, err := Collect(router, Config{
		Info:         Info{Title: "Widgets API", Version: "1.0.0"},
		DocumentPath: "/docs/openapi.json",
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	if _, ok := router.RouteHandler(http.MethodGet, "/openapi.json"); ok {
		t.Error("document route registered without ServeDocument")
	}
	if _, ok := router.RouteHandler(http.MethodGet, "/docs/openapi.json"); ok {
		t.Error("explicit document route registered without ServeDocument")
	}
}

func TestCollectKeepsExistingDocumentRoute(t *testing.T) {
	router := zh.NewRouter()
	addTypedRoute(router, "/widgets")
	router.GET("/openapi.json", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("custom"))
	}))

	if _, err := Collect(router, Config{
		Info:          Info{Title: "Widgets API", Version: "1.0.0"},
		ServeDocument: true,
	}); err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	rec := serveDocument(t, documentRoute(t, router, "/openapi.json"))
	if got := rec.Body.String(); got != "custom" {
		t.Fatalf("body = %q, want custom", got)
	}
}

func TestInferredDocumentPath(t *testing.T) {
	tests := []struct {
		name  string
		paths []string
		want  string
	}{
		{name: "no routes", want: "/openapi.json"},
		{name: "root", paths: []string{"/"}, want: "/openapi.json"},
		{name: "single resource", paths: []string{"/users"}, want: "/openapi.json"},
		{name: "resource with parameter", paths: []string{"/users", "/users/{id}"}, want: "/openapi.json"},
		{name: "api mount", paths: []string{"/api/widgets", "/api/widgets/{id}"}, want: "/api/openapi.json"},
		{name: "versioned api mount", paths: []string{"/api/v1/users", "/api/v1/orders"}, want: "/api/v1/openapi.json"},
		{name: "versioned mount", paths: []string{"/v2/users", "/v2/orders"}, want: "/v2/openapi.json"},
		{name: "different mounts", paths: []string{"/api/users", "/v1/users"}, want: "/openapi.json"},
		{name: "shared api only", paths: []string{"/api/health", "/api/v1/users"}, want: "/api/openapi.json"},
		{name: "different versions", paths: []string{"/api/v1/users", "/api/v2/orders"}, want: "/api/openapi.json"},
		{name: "uppercase api", paths: []string{"/API/users"}, want: "/openapi.json"},
		{name: "plain version letter", paths: []string{"/v/users"}, want: "/openapi.json"},
		{name: "non-numeric version suffix", paths: []string{"/v1beta1/users"}, want: "/openapi.json"},
		{name: "api with non-numeric version suffix", paths: []string{"/api/v1beta1/users"}, want: "/api/openapi.json"},
		{name: "numeric version", paths: []string{"/v10/users"}, want: "/v10/openapi.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := inferredDocumentPath(tt.paths); got != tt.want {
				t.Errorf("inferredDocumentPath(%v) = %q, want %q", tt.paths, got, tt.want)
			}
		})
	}
}
