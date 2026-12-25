package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type notModifiedOutput struct {
	status int
	header http.Header
}

func (o *notModifiedOutput) DecodeResponse(status int, header http.Header, _ []byte) error {
	o.status = status
	o.header = header
	return nil
}

func TestDoAllowsNotModified(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		w.WriteHeader(http.StatusNotModified)
	}))
	defer server.Close()

	c, err := New(WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	var out notModifiedOutput
	err = c.Do(context.Background(), Request{
		Method:           http.MethodGet,
		Path:             "/items",
		AllowNotModified: true,
	}, &out)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	if out.status != http.StatusNotModified || out.header.Get("ETag") != `"v1"` {
		t.Fatalf("decoded response = %d, %v", out.status, out.header)
	}
}

func TestDoRejectsUndeclaredNotModified(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotModified)
	}))
	defer server.Close()

	c, err := New(WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	err = c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/items"}, nil)
	apiErr, ok := errors.AsType[*Error](err)
	if !ok || apiErr.StatusCode != http.StatusNotModified {
		t.Fatalf("Do() error = %v", err)
	}
}
