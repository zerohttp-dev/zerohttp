package client

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func headerServer(t *testing.T, seen *http.Header) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = r.Header.Clone()
		w.WriteHeader(http.StatusNoContent)
	}))
}

func TestWithAPIVersion(t *testing.T) {
	var seen http.Header
	server := headerServer(t, &seen)
	defer server.Close()

	c, err := New(WithBaseURL(server.URL), WithAPIVersion("v2"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Do(t.Context(), Request{Method: http.MethodGet, Path: "/"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := seen.Get("API-Version"); got != "v2" {
		t.Fatalf("API-Version = %q", got)
	}
}

func TestWithAPIVersionHeader(t *testing.T) {
	var seen http.Header
	server := headerServer(t, &seen)
	defer server.Close()

	c, err := New(WithBaseURL(server.URL), WithAPIVersionHeader("X-Version", "v3"))
	if err != nil {
		t.Fatal(err)
	}
	header := make(http.Header)
	header.Set("X-Version", "v4")
	if err := c.Do(t.Context(), Request{
		Method: http.MethodGet,
		Path:   "/",
		Header: header,
	}, nil); err != nil {
		t.Fatal(err)
	}
	if got := seen.Get("X-Version"); got != "v4" {
		t.Fatalf("X-Version = %q", got)
	}
}

func TestWithAccept(t *testing.T) {
	var seen http.Header
	server := headerServer(t, &seen)
	defer server.Close()

	c, err := New(WithBaseURL(server.URL), WithAccept("application/vnd.example.v2+json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Do(t.Context(), Request{Method: http.MethodGet, Path: "/"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := seen.Get("Accept"); got != "application/vnd.example.v2+json" {
		t.Fatalf("Accept = %q", got)
	}
	if err := c.Do(t.Context(), Request{
		Method: http.MethodGet,
		Path:   "/",
		Accept: "text/plain",
	}, nil); err != nil {
		t.Fatal(err)
	}
	if got := seen.Get("Accept"); got != "text/plain" {
		t.Fatalf("request Accept = %q", got)
	}
}

func TestAPIVersionOptionErrors(t *testing.T) {
	for name, opt := range map[string]Option{
		"empty header":  WithAPIVersionHeader("", "v1"),
		"empty version": WithAPIVersion(""),
		"empty accept":  WithAccept(""),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := New(WithBaseURL("https://example.com"), opt); err == nil {
				t.Fatal("New() error = nil")
			}
		})
	}
}
