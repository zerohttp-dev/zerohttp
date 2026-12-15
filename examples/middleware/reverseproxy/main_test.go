package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func apiBackend(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"path":      r.URL.Path,
			"raw_query": r.URL.RawQuery,
		})
	}))
	t.Cleanup(server.Close)
	return server
}

func lbBackend(t *testing.T, id string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"backend": id})
	}))
	t.Cleanup(server.Close)
	return server
}

func proxiedApp(t *testing.T) (http.Handler, *httptest.Server, []*httptest.Server) {
	t.Helper()
	api := apiBackend(t)
	lb1 := lbBackend(t, "one")
	lb2 := lbBackend(t, "two")
	app, cleanup := newApp(api.URL, []string{lb1.URL, lb2.URL})
	t.Cleanup(cleanup)
	return app, api, []*httptest.Server{lb1, lb2}
}

func TestDirectResponse(t *testing.T) {
	app, _, _ := proxiedApp(t)
	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "Hello from zerohttp!")
}

func TestAPIProxyStripsPrefix(t *testing.T) {
	app, _, _ := proxiedApp(t)
	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/users?limit=2").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("path", "/users").
		JSONPathEqual("raw_query", "limit=2")
}

func TestLoadBalancerRoundRobin(t *testing.T) {
	app, _, _ := proxiedApp(t)

	seen := make(map[string]bool)
	for range 4 {
		w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/lb/anything").Build())
		zhtest.AssertWith(t, w).IsSuccess()
		var body struct {
			Backend string `json:"backend"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode load balancer response: %v", err)
		}
		if body.Backend == "" {
			t.Fatalf("empty backend in response: %s", w.Body.String())
		}
		seen[body.Backend] = true
	}
	if !seen["one"] || !seen["two"] {
		t.Fatalf("expected both backends, got %v", seen)
	}
}
