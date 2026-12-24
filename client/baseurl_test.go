package client

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestRequestBaseURLOverride(t *testing.T) {
	base := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("base server received the request")
	})
	override := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/items" {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	c := newTestClient(t, base.URL)
	if err := c.Do(context.Background(), Request{
		Method:  http.MethodGet,
		Path:    "/items",
		BaseURL: override.URL,
	}, nil); err != nil {
		t.Fatalf("Do() error = %v", err)
	}
}

func TestRequestBaseURLOverrideInvalid(t *testing.T) {
	c := newTestClient(t, "https://example.com")
	for _, override := range []string{"relative", "ftp://example.com", "https://user:pass@example.com"} {
		err := c.Do(context.Background(), Request{
			Method:  http.MethodGet,
			Path:    "/items",
			BaseURL: override,
		}, nil)
		if err == nil || !strings.Contains(err.Error(), "base URL override") {
			t.Fatalf("Do(BaseURL=%q) = %v, want a base URL override error", override, err)
		}
	}
}
