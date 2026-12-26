package client

import (
	"bytes"
	"context"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newTestClient(t *testing.T, baseURL string, opts ...Option) *Client {
	t.Helper()
	opts = append([]Option{WithBaseURL(baseURL)}, opts...)
	c, err := New(opts...)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	return c
}

func newTestServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	return srv
}

func TestDoJSON(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if r.URL.Path != "/users/42" {
			t.Errorf("path = %q, want /users/42", r.URL.Path)
		}
		if got := r.URL.Query().Get("expand"); got != "profile" {
			t.Errorf("expand = %q, want profile", got)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":42,"name":"Ada"}`)
	})

	c := newTestClient(t, srv.URL)
	var got struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}
	err := c.Do(context.Background(), Request{
		Method: http.MethodGet,
		Path:   "/users/" + PathParam(42),
		Query:  url.Values{"expand": {"profile"}},
	}, &got)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	if got.ID != 42 || got.Name != "Ada" {
		t.Fatalf("response = %+v", got)
	}
}

func TestDoJSONBody(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q", got)
		}
		var body struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		if body.Name != "Ada" {
			t.Errorf("name = %q", body.Name)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":1,"name":"Ada"}`)
	})

	c := newTestClient(t, srv.URL)
	var got struct {
		ID int `json:"id"`
	}
	err := c.Do(context.Background(), Request{
		Method: http.MethodPost,
		Path:   "/users",
		JSON:   map[string]any{"name": "Ada"},
	}, &got)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	if got.ID != 1 {
		t.Fatalf("id = %d", got.ID)
	}
}

func TestDoNoContent(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	c := newTestClient(t, srv.URL)
	err := c.Do(context.Background(), Request{Method: http.MethodDelete, Path: "/users/1"}, nil)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
}

func TestErrorProblem(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("X-Request-ID", "req-1")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = io.WriteString(w, `{
			"type": "about:blank",
			"title": "Validation failed",
			"status": 422,
			"detail": "The name field is required.",
			"instance": "/users",
			"requestId": "abc",
			"errors": [
				{"detail": "must not be empty", "pointer": "/name", "field": "name"},
				{"detail": "must be at least 2 characters", "pointer": "/name", "field": "name"}
			]
		}`)
	})

	c := newTestClient(t, srv.URL)
	err := c.Do(context.Background(), Request{Method: http.MethodPost, Path: "/users"}, nil)
	if err == nil {
		t.Fatal("Do() error = nil")
	}

	var apiErr *Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("error type = %T, want *Error", err)
	}
	if apiErr.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d", apiErr.StatusCode)
	}
	if !apiErr.IsStatus(http.StatusUnprocessableEntity) {
		t.Error("IsStatus(422) = false")
	}
	if apiErr.Problem.Type != "about:blank" || apiErr.Problem.Title != "Validation failed" {
		t.Errorf("problem = %+v", apiErr.Problem)
	}
	if apiErr.Problem.Detail != "The name field is required." {
		t.Errorf("detail = %q", apiErr.Problem.Detail)
	}
	if apiErr.Problem.Instance != "/users" {
		t.Errorf("instance = %q", apiErr.Problem.Instance)
	}
	if got := apiErr.Problem.Extensions["requestId"]; got != "abc" {
		t.Errorf("requestId = %v", got)
	}
	if got := apiErr.Header.Get("X-Request-ID"); got != "req-1" {
		t.Errorf("header = %q", got)
	}
	fieldErrors := apiErr.FieldErrors()
	if len(fieldErrors["name"]) != 2 {
		t.Fatalf("field errors = %v", fieldErrors)
	}
	if fieldErrors["name"][0] != "must not be empty" {
		t.Errorf("field errors = %v", fieldErrors)
	}
	if apiErr.Error() != "The name field is required." {
		t.Errorf("Error() = %q", apiErr.Error())
	}
	if apiErr.Request == nil || apiErr.Request.URL.Path != "/users" {
		t.Errorf("request = %+v", apiErr.Request)
	}
}

func TestErrorProblemMapErrors(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{
			"title": "Validation failed",
			"status": 400,
			"errors": {
				"name": ["is required", "is too short"],
				"email": ["is invalid"]
			}
		}`)
	})

	c := newTestClient(t, srv.URL)
	err := c.Do(context.Background(), Request{Method: http.MethodPost, Path: "/users"}, nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("error type = %T", err)
	}
	fieldErrors := apiErr.FieldErrors()
	if len(fieldErrors["name"]) != 2 || fieldErrors["name"][0] != "is required" {
		t.Fatalf("name errors = %v", fieldErrors["name"])
	}
	if len(fieldErrors["email"]) != 1 || fieldErrors["email"][0] != "is invalid" {
		t.Fatalf("email errors = %v", fieldErrors["email"])
	}
	if _, ok := apiErr.Problem.Extensions["errors"]; ok {
		t.Error("errors member leaked into extensions")
	}
}

func TestErrorProblemFallback(t *testing.T) {
	t.Run("text", func(t *testing.T) {
		srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, "upstream unavailable")
		})
		c := newTestClient(t, srv.URL)
		err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"}, nil)
		var apiErr *Error
		if !errors.As(err, &apiErr) {
			t.Fatalf("error type = %T", err)
		}
		if apiErr.Problem.Title != "Service Unavailable" {
			t.Errorf("title = %q", apiErr.Problem.Title)
		}
		if apiErr.Problem.Detail != "upstream unavailable" {
			t.Errorf("detail = %q", apiErr.Problem.Detail)
		}
		if apiErr.Problem.Status != http.StatusServiceUnavailable {
			t.Errorf("status = %d", apiErr.Problem.Status)
		}
	})

	t.Run("invalid json", func(t *testing.T) {
		srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, "{bad")
		})
		c := newTestClient(t, srv.URL)
		err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"}, nil)
		var apiErr *Error
		if !errors.As(err, &apiErr) {
			t.Fatalf("error type = %T", err)
		}
		if apiErr.Problem.Title != "Bad Gateway" || apiErr.Problem.Detail != "{bad" {
			t.Errorf("problem = %+v", apiErr.Problem)
		}
	})

	t.Run("json without content type", func(t *testing.T) {
		transport := roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Status:     "404 Not Found",
				Header:     http.Header{},
				Body:       io.NopCloser(strings.NewReader(`{"title":"Not here","detail":"missing"}`)),
				Request:    req,
			}, nil
		})
		c, err := New(
			WithBaseURL("http://example.invalid"),
			WithHTTPClient(&http.Client{Transport: transport}),
		)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		err = c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"}, nil)
		var apiErr *Error
		if !errors.As(err, &apiErr) {
			t.Fatalf("error type = %T", err)
		}
		if apiErr.Problem.Detail != "missing" || apiErr.Problem.Status != http.StatusNotFound {
			t.Errorf("problem = %+v", apiErr.Problem)
		}
	})
}

func TestDecodeError(t *testing.T) {
	tests := []struct {
		name        string
		status      int
		contentType string
		body        string
		want        string
	}{
		{name: "invalid json", status: 200, contentType: "application/json", body: `{`, want: "decode response"},
		{name: "empty body", status: 200, contentType: "application/json", body: "", want: "empty response body"},
		{name: "wrong content type", status: 200, contentType: "text/html", body: "<html>", want: "unexpected content type"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tt.contentType)
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			})
			c := newTestClient(t, srv.URL)
			var out struct{}
			err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"}, &out)
			var decodeErr *DecodeError
			if !errors.As(err, &decodeErr) {
				t.Fatalf("error type = %T, want *DecodeError: %v", err, err)
			}
			if decodeErr.StatusCode != tt.status {
				t.Errorf("status = %d", decodeErr.StatusCode)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %q, want substring %q", err, tt.want)
			}
		})
	}
}

func TestBearerAuth(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Authorization = %q", got)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	c := newTestClient(t, srv.URL, WithBearerToken("secret"))
	if err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"}, nil); err != nil {
		t.Fatalf("Do() error = %v", err)
	}
}

func TestBearerTokenSource(t *testing.T) {
	var calls atomic.Int32
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer dynamic" {
			t.Errorf("Authorization = %q", got)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	c := newTestClient(t, srv.URL, WithBearerTokenSource(TokenSourceFunc(func(context.Context) (string, error) {
		calls.Add(1)
		return "dynamic", nil
	})))
	for range 2 {
		if err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"}, nil); err != nil {
			t.Fatalf("Do() error = %v", err)
		}
	}
	if calls.Load() != 2 {
		t.Errorf("token source calls = %d, want 2", calls.Load())
	}
}

func TestBearerTokenSourceError(t *testing.T) {
	var calls atomic.Int32
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})

	c := newTestClient(t, srv.URL, WithBearerTokenSource(TokenSourceFunc(func(context.Context) (string, error) {
		return "", errors.New("boom")
	})))
	err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"}, nil)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Do() error = %v", err)
	}
	if calls.Load() != 0 {
		t.Errorf("server calls = %d, want 0", calls.Load())
	}
}

func TestBasicAuth(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		username, password, ok := r.BasicAuth()
		if !ok || username != "alice" || password != "hunter2" {
			t.Errorf("basic auth = %q, %q, %v", username, password, ok)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	c := newTestClient(t, srv.URL, WithBasicAuth("alice", "hunter2"))
	if err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"}, nil); err != nil {
		t.Fatalf("Do() error = %v", err)
	}
}

func TestAPIKey(t *testing.T) {
	tests := []struct {
		name  string
		in    string
		opt   Option
		check func(t *testing.T, r *http.Request)
	}{
		{
			name: "header",
			opt:  WithAPIKey("X-API-Key", "key-1"),
			check: func(t *testing.T, r *http.Request) {
				t.Helper()
				if got := r.Header.Get("X-API-Key"); got != "key-1" {
					t.Errorf("header = %q", got)
				}
			},
		},
		{
			name: "query",
			opt:  WithAPIKeyIn("query", "api_key", "key-1"),
			check: func(t *testing.T, r *http.Request) {
				t.Helper()
				if got := r.URL.Query().Get("api_key"); got != "key-1" {
					t.Errorf("query = %q", got)
				}
			},
		},
		{
			name: "cookie",
			opt:  WithAPIKeyIn("cookie", "api_key", "key-1"),
			check: func(t *testing.T, r *http.Request) {
				t.Helper()
				cookie, err := r.Cookie("api_key")
				if err != nil || cookie.Value != "key-1" {
					t.Errorf("cookie = %v, %v", cookie, err)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				tt.check(t, r)
				w.WriteHeader(http.StatusNoContent)
			})
			c := newTestClient(t, srv.URL, tt.opt)
			if err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"}, nil); err != nil {
				t.Fatalf("Do() error = %v", err)
			}
		})
	}
}

func TestAPIKeyCookieDoesNotDuplicate(t *testing.T) {
	var values []string
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		for _, cookie := range r.Cookies() {
			if cookie.Name == "api_key" {
				values = append(values, cookie.Value)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	})
	c := newTestClient(t, srv.URL, WithAPIKeyIn("cookie", "api_key", "configured"))
	err := c.Do(context.Background(), Request{
		Method:  http.MethodGet,
		Path:    "/",
		Cookies: []*http.Cookie{{Name: "api_key", Value: "explicit"}},
	}, nil)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	if len(values) != 1 || values[0] != "explicit" {
		t.Fatalf("api_key cookies = %v, want [explicit]", values)
	}
}

func TestCookieAuth(t *testing.T) {
	var set atomic.Bool
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/set":
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "abc", Path: "/"})
			w.WriteHeader(http.StatusNoContent)
		case "/get":
			cookie, err := r.Cookie("session")
			if err != nil || cookie.Value != "abc" {
				t.Errorf("session cookie = %v, %v", cookie, err)
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		set.Store(true)
	})

	c := newTestClient(t, srv.URL, WithCookieAuth())
	if err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/set"}, nil); err != nil {
		t.Fatalf("set: %v", err)
	}
	if err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/get"}, nil); err != nil {
		t.Fatalf("get: %v", err)
	}
	if !set.Load() {
		t.Fatal("server not called")
	}
}

func TestRequestEditor(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Editor"); got != "yes" {
			t.Errorf("X-Editor = %q", got)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	c := newTestClient(t, srv.URL, WithRequestEditor(func(_ context.Context, req *http.Request) error {
		req.Header.Set("X-Editor", "yes")

		return nil
	}))
	if err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"}, nil); err != nil {
		t.Fatalf("Do() error = %v", err)
	}
}

func TestRequestEditorError(t *testing.T) {
	var calls atomic.Int32
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})

	c := newTestClient(t, srv.URL, WithRequestEditor(func(context.Context, *http.Request) error {
		return errors.New("editor stop")
	}))
	err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"}, nil)
	if err == nil || !strings.Contains(err.Error(), "editor stop") {
		t.Fatalf("Do() error = %v", err)
	}
	if calls.Load() != 0 {
		t.Errorf("server calls = %d", calls.Load())
	}
}

func TestResponseEditor(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	})

	var seen atomic.Int32
	c := newTestClient(t, srv.URL, WithResponseEditor(func(_ context.Context, resp *http.Response) error {
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return err
		}
		if string(body) != `{"ok":true}` {
			return fmt.Errorf("body = %q", body)
		}
		seen.Add(1)

		return nil
	}))
	var out struct {
		OK bool `json:"ok"`
	}
	if err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"}, &out); err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	if !out.OK {
		t.Error("decoded response is not ok")
	}
	if seen.Load() != 1 {
		t.Errorf("editor calls = %d", seen.Load())
	}
}

func TestRetryStatus(t *testing.T) {
	t.Run("idempotent", func(t *testing.T) {
		var calls atomic.Int32
		srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"ok":true}`)
		})
		c := newTestClient(t, srv.URL, WithRetry(RetryConfig{
			BaseDelay: time.Millisecond,
			MaxDelay:  time.Millisecond,
		}))
		var out struct {
			OK bool `json:"ok"`
		}
		if err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"}, &out); err != nil {
			t.Fatalf("Do() error = %v", err)
		}
		if !out.OK || calls.Load() != 2 {
			t.Fatalf("ok = %v, calls = %d", out.OK, calls.Load())
		}
	})

	t.Run("post not retried", func(t *testing.T) {
		var calls atomic.Int32
		srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
		})
		c := newTestClient(t, srv.URL, WithRetry(RetryConfig{
			BaseDelay: time.Millisecond,
			MaxDelay:  time.Millisecond,
		}))
		err := c.Do(context.Background(), Request{Method: http.MethodPost, Path: "/"}, nil)
		if err == nil {
			t.Fatal("Do() error = nil")
		}
		if calls.Load() != 1 {
			t.Fatalf("calls = %d, want 1", calls.Load())
		}
	})

	t.Run("post with idempotency key", func(t *testing.T) {
		var calls atomic.Int32
		srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		c := newTestClient(t, srv.URL, WithRetry(RetryConfig{
			BaseDelay: time.Millisecond,
			MaxDelay:  time.Millisecond,
		}))
		err := c.Do(context.Background(), Request{
			Method: http.MethodPost,
			Path:   "/",
			Header: http.Header{"Idempotency-Key": {"key-1"}},
		}, nil)
		if err != nil {
			t.Fatalf("Do() error = %v", err)
		}
		if calls.Load() != 2 {
			t.Fatalf("calls = %d, want 2", calls.Load())
		}
	})
}

func TestRetryEditorErrorNotRetried(t *testing.T) {
	editorErr := errors.New("editor rejected the request")

	t.Run("request editor", func(t *testing.T) {
		var editorCalls atomic.Int32
		c := newTestClient(t, "http://example.invalid",
			WithRetry(RetryConfig{BaseDelay: time.Millisecond, MaxDelay: time.Millisecond}),
			WithRequestEditor(func(context.Context, *http.Request) error {
				editorCalls.Add(1)
				return editorErr
			}),
		)
		err := c.Do(context.Background(), Request{
			Method: http.MethodPost,
			Path:   "/",
			Header: http.Header{"Idempotency-Key": {"key-1"}},
		}, nil)
		if !errors.Is(err, editorErr) {
			t.Fatalf("Do() error = %v, want the editor error", err)
		}
		if editorCalls.Load() != 1 {
			t.Fatalf("editor calls = %d, want 1", editorCalls.Load())
		}
	})

	t.Run("response editor", func(t *testing.T) {
		var calls atomic.Int32
		srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.WriteHeader(http.StatusNoContent)
		})
		c := newTestClient(t, srv.URL,
			WithRetry(RetryConfig{BaseDelay: time.Millisecond, MaxDelay: time.Millisecond}),
			WithResponseEditor(func(context.Context, *http.Response) error {
				return editorErr
			}),
		)
		err := c.Do(context.Background(), Request{
			Method: http.MethodPost,
			Path:   "/",
			Header: http.Header{"Idempotency-Key": {"key-1"}},
		}, nil)
		if !errors.Is(err, editorErr) {
			t.Fatalf("Do() error = %v, want the editor error", err)
		}
		if calls.Load() != 1 {
			t.Fatalf("server calls = %d, want 1", calls.Load())
		}
	})
}

func TestRetryTransportError(t *testing.T) {
	var calls atomic.Int32
	transport := roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			return nil, errors.New("temporary transport error")
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
			Request:    req,
		}, nil
	})

	c, err := New(
		WithBaseURL("http://example.invalid"),
		WithHTTPClient(&http.Client{Transport: transport}),
		WithRetry(RetryConfig{BaseDelay: time.Millisecond, MaxDelay: time.Millisecond}),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	var out struct {
		OK bool `json:"ok"`
	}
	if err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"}, &out); err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	if !out.OK || calls.Load() != 2 {
		t.Fatalf("ok = %v, calls = %d", out.OK, calls.Load())
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestErrorBodyLimit(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, strings.Repeat("x", 100))
	})

	c := newTestClient(t, srv.URL, WithMaxErrorBytes(10))
	err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"}, nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("error type = %T", err)
	}
	if len(apiErr.Body) != 10 {
		t.Errorf("body length = %d, want 10", len(apiErr.Body))
	}
	if len(apiErr.Problem.Detail) != 10 {
		t.Errorf("detail length = %d, want 10", len(apiErr.Problem.Detail))
	}
}

func TestProblemUnmarshal(t *testing.T) {
	t.Run("array errors", func(t *testing.T) {
		var p Problem
		if err := json.Unmarshal([]byte(`{"errors":[{"detail":"bad","field":"name"}]}`), &p); err != nil {
			t.Fatal(err)
		}
		if len(p.Errors) != 1 || p.Errors[0].Field != "name" {
			t.Fatalf("errors = %+v", p.Errors)
		}
	})

	t.Run("map errors", func(t *testing.T) {
		var p Problem
		if err := json.Unmarshal([]byte(`{"errors":{"b":["2"],"a":["1"]}}`), &p); err != nil {
			t.Fatal(err)
		}
		if len(p.Errors) != 2 || p.Errors[0].Field != "a" || p.Errors[1].Field != "b" {
			t.Fatalf("errors = %+v", p.Errors)
		}
	})

	t.Run("extensions", func(t *testing.T) {
		var p Problem
		if err := json.Unmarshal([]byte(`{"title":"x","trace":"abc","count":2}`), &p); err != nil {
			t.Fatal(err)
		}
		if p.Extensions["trace"] != "abc" || p.Extensions["count"] != float64(2) {
			t.Fatalf("extensions = %+v", p.Extensions)
		}
		if _, ok := p.Extensions["title"]; ok {
			t.Error("title leaked into extensions")
		}
	})

	t.Run("unknown errors shape", func(t *testing.T) {
		var p Problem
		if err := json.Unmarshal([]byte(`{"errors":"bad"}`), &p); err != nil {
			t.Fatal(err)
		}
		if p.Extensions["errors"] != "bad" {
			t.Fatalf("extensions = %+v", p.Extensions)
		}
	})

	t.Run("invalid", func(t *testing.T) {
		var p Problem
		if err := json.Unmarshal([]byte(`{`), &p); err == nil {
			t.Fatal("Unmarshal() error = nil")
		}
	})

	t.Run("round trip", func(t *testing.T) {
		input := `{
			"title": "Validation failed",
			"status": 422,
			"detail": "bad input",
			"trace": "abc",
			"errors": [{"detail": "is required", "field": "name"}]
		}`
		var p Problem
		if err := json.Unmarshal([]byte(input), &p); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		var decoded Problem
		if err := json.Unmarshal(data, &decoded); err != nil {
			t.Fatal(err)
		}
		if decoded.Title != p.Title || decoded.Status != p.Status || decoded.Detail != p.Detail {
			t.Fatalf("decoded = %+v", decoded)
		}
		if decoded.Extensions["trace"] != "abc" {
			t.Fatalf("extensions = %+v", decoded.Extensions)
		}
		if len(decoded.Errors) != 1 || decoded.Errors[0].Field != "name" {
			t.Fatalf("errors = %+v", decoded.Errors)
		}
	})
}

type textValue string

var _ encoding.TextMarshaler = textValue("")

func (v textValue) MarshalText() ([]byte, error) {
	return []byte("text:" + string(v)), nil
}

type stringerValue struct{}

func (stringerValue) String() string { return "stringer" }

type pointerStringerValue struct{}

func (*pointerStringerValue) String() string { return "pointer-stringer" }

type (
	namedString string
	namedTime   time.Time
	namedBytes  []byte
)

func TestValue(t *testing.T) {
	when := time.Date(2026, 12, 24, 10, 30, 0, 123, time.UTC)
	tests := []struct {
		name string
		in   any
		want string
	}{
		{name: "nil", in: nil, want: ""},
		{name: "nil pointer", in: (*int)(nil), want: ""},
		{name: "string", in: "hello", want: "hello"},
		{name: "int", in: 42, want: "42"},
		{name: "bool", in: true, want: "true"},
		{name: "float", in: 1.5, want: "1.5"},
		{name: "time", in: when, want: when.Format(time.RFC3339Nano)},
		{name: "time pointer", in: &when, want: when.Format(time.RFC3339Nano)},
		{name: "int pointer", in: new(42), want: "42"},
		{name: "text marshaler", in: textValue("x"), want: "text:x"},
		{name: "bytes", in: []byte("hello"), want: "aGVsbG8="},
		{name: "named bytes", in: namedBytes("hello"), want: "aGVsbG8="},
		{name: "named time", in: namedTime(when), want: when.Format(time.RFC3339Nano)},
		{name: "stringer", in: stringerValue{}, want: "stringer"},
		{name: "pointer stringer", in: &pointerStringerValue{}, want: "pointer-stringer"},
		{name: "named string", in: namedString("n"), want: "n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Value(tt.in); got != tt.want {
				t.Fatalf("Value() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPathParam(t *testing.T) {
	if got, want := PathParam("a/b c"), "a%2Fb%20c"; got != want {
		t.Fatalf("PathParam() = %q, want %q", got, want)
	}
	for _, value := range []string{".", ".."} {
		if got := PathParam(value); strings.Contains(got, ".") {
			t.Fatalf("PathParam(%q) = %q, want no literal dots", value, got)
		}
	}
	if got, want := PathParam("..."), "..."; got != want {
		t.Fatalf("PathParam(...) = %q, want %q", got, want)
	}
}

func TestJoinValues(t *testing.T) {
	if got, want := JoinValues([]string{"a", "b"}), "a,b"; got != want {
		t.Fatalf("JoinValues() = %q, want %q", got, want)
	}
	if got := JoinValues([]int{}); got != "" {
		t.Fatalf("JoinValues(empty) = %q", got)
	}
	var statuses statusValues = []string{"active", "pending"}
	if got, want := JoinValues(statuses), "active,pending"; got != want {
		t.Fatalf("JoinValues(named) = %q, want %q", got, want)
	}
}

type statusValues []string

func TestResolveURL(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got, want := r.URL.EscapedPath(), "/api/users/a%2Fb"; got != want {
			t.Errorf("escaped path = %q, want %q", got, want)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	c := newTestClient(t, srv.URL+"/api/")
	err := c.Do(context.Background(), Request{
		Method: http.MethodGet,
		Path:   "/users/" + PathParam("a/b"),
	}, nil)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
}

func TestBaseURLQueryPreserved(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if got := query.Get("api-version"); got != "2024-01-01" {
			t.Errorf("api-version = %q", got)
		}
		if got := query.Get("limit"); got != "5" {
			t.Errorf("limit = %q", got)
		}
		if got := query["tag"]; len(got) != 2 || got[0] != "base" || got[1] != "request" {
			t.Errorf("tag = %v", got)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	c := newTestClient(t, srv.URL+"?api-version=2024-01-01&tag=base")
	err := c.Do(context.Background(), Request{
		Method: http.MethodGet,
		Path:   "/users",
		Query:  url.Values{"limit": {"5"}, "tag": {"request"}},
	}, nil)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
}

func TestNewValidation(t *testing.T) {
	tests := []struct {
		name    string
		opts    []Option
		wantErr string
	}{
		{name: "missing base url", wantErr: "base URL is required"},
		{name: "bad scheme", opts: []Option{WithBaseURL("ftp://example.com")}, wantErr: "scheme"},
		{name: "missing host", opts: []Option{WithBaseURL("http://")}, wantErr: "host"},
		{
			name:    "bearer and basic",
			opts:    []Option{WithBaseURL("http://example.com"), WithBearerToken("x"), WithBasicAuth("a", "b")},
			wantErr: "mutually exclusive",
		},
		{
			name:    "csrf path",
			opts:    []Option{WithBaseURL("http://example.com"), WithCSRF(CSRFConfig{TokenPath: "csrf"})},
			wantErr: "must start with /",
		},
		{
			name:    "refresh path",
			opts:    []Option{WithBaseURL("http://example.com"), WithSessionRefresh(RefreshConfig{Path: "refresh"})},
			wantErr: "must start with /",
		},
		{
			name:    "max error bytes",
			opts:    []Option{WithBaseURL("http://example.com"), WithMaxErrorBytes(0)},
			wantErr: "must be positive",
		},
		{
			name:    "api key location",
			opts:    []Option{WithBaseURL("http://example.com"), WithAPIKeyIn("body", "key", "value")},
			wantErr: "location",
		},
		{
			name:    "nil request editor",
			opts:    []Option{WithBaseURL("http://example.com"), WithRequestEditor(nil)},
			wantErr: "cannot be nil",
		},
		{name: "nil http client", opts: []Option{WithHTTPClient(nil)}, wantErr: "cannot be nil"},
		{name: "nil cookie jar", opts: []Option{WithCookieJar(nil)}, wantErr: "cannot be nil"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New(tt.opts...)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("New() error = %v, want substring %q", err, tt.wantErr)
			}
		})
	}
}

func TestDefaults(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); !strings.HasPrefix(got, "zhclient/") {
			t.Errorf("User-Agent = %q", got)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	c := newTestClient(t, srv.URL)
	if got := c.BaseURL(); got != srv.URL {
		t.Errorf("BaseURL() = %q", got)
	}
	if c.HTTPClient() == nil {
		t.Error("HTTPClient() = nil")
	}
	if c.CSRFToken() != "" {
		t.Errorf("CSRFToken() = %q", c.CSRFToken())
	}
	if err := c.FetchCSRFToken(context.Background()); err == nil {
		t.Error("FetchCSRFToken() error = nil")
	}
	if err := c.Refresh(context.Background()); err == nil {
		t.Error("Refresh() error = nil")
	}
	if err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"}, nil); err != nil {
		t.Fatalf("Do() error = %v", err)
	}
}

func TestCustomUserAgent(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != "my-agent" {
			t.Errorf("User-Agent = %q", got)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	c := newTestClient(t, srv.URL, WithUserAgent("my-agent"))
	if err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"}, nil); err != nil {
		t.Fatalf("Do() error = %v", err)
	}
}

func TestHTTPClientCopy(t *testing.T) {
	original := &http.Client{}
	c, err := New(WithBaseURL("http://example.com"), WithHTTPClient(original), WithCookieAuth())
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if original.Jar != nil {
		t.Error("original HTTP client jar was modified")
	}
	if c.HTTPClient().Jar == nil {
		t.Error("client jar is nil")
	}
}

func TestDoRequestValidation(t *testing.T) {
	c, err := New(WithBaseURL("http://example.com"))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	tests := []struct {
		name string
		req  Request
	}{
		{name: "missing method", req: Request{Path: "/"}},
		{name: "missing path", req: Request{Method: http.MethodGet}},
		{name: "json and body", req: Request{Method: http.MethodPost, Path: "/", JSON: map[string]any{}, Body: []byte("x")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := c.Do(context.Background(), tt.req, nil); err == nil {
				t.Fatal("Do() error = nil")
			}
		})
	}
}

func TestDoRejectsAbsolutePath(t *testing.T) {
	var calls atomic.Int32
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})
	c := newTestClient(t, srv.URL, WithBearerToken("secret"))
	err := c.Do(context.Background(), Request{
		Method: http.MethodGet,
		Path:   "https://evil.example/steal",
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "relative to the base URL") {
		t.Fatalf("Do() error = %v, want a relative path error", err)
	}
	if calls.Load() != 0 {
		t.Errorf("server calls = %d, want 0", calls.Load())
	}
}

func TestRequestBodyRaw(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		if !bytes.Equal(body, []byte("raw-bytes")) {
			t.Errorf("body = %q", body)
		}
		if got := r.Header.Get("Content-Type"); got != "text/plain" {
			t.Errorf("Content-Type = %q", got)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	c := newTestClient(t, srv.URL)
	err := c.Do(context.Background(), Request{
		Method:      http.MethodPost,
		Path:        "/",
		Body:        []byte("raw-bytes"),
		ContentType: "text/plain",
	}, nil)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
}

func TestHostHeaderAndNilCookie(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Host; got != "api.example.test" {
			t.Errorf("Host = %q", got)
		}
		cookie, err := r.Cookie("session")
		if err != nil || cookie.Value != "abc" {
			t.Errorf("session cookie = %v, %v", cookie, err)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	c := newTestClient(t, srv.URL)
	err := c.Do(context.Background(), Request{
		Method: http.MethodGet,
		Path:   "/",
		Header: http.Header{"Host": {"api.example.test"}},
		Cookies: []*http.Cookie{
			nil,
			{Name: "session", Value: "abc"},
		},
	}, nil)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
}

func TestProblemNullErrors(t *testing.T) {
	var p Problem
	if err := json.Unmarshal([]byte(`{"title":"x","errors":null}`), &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("errors = %+v", p.Errors)
	}
	if _, ok := p.Extensions["errors"]; ok {
		t.Fatalf("null errors stored as an extension: %+v", p.Extensions)
	}
}

func TestRetryAfter(t *testing.T) {
	header := make(http.Header)

	header.Set("Retry-After", "2")
	if got := retryAfter(header); got != 2*time.Second {
		t.Errorf("seconds = %v", got)
	}

	header.Set("Retry-After", time.Now().Add(2*time.Second).UTC().Format(http.TimeFormat))
	if got := retryAfter(header); got <= 0 || got > 3*time.Second {
		t.Errorf("date = %v", got)
	}

	header.Set("Retry-After", "not-a-date")
	if got := retryAfter(header); got != 0 {
		t.Errorf("invalid = %v", got)
	}

	header.Set("Retry-After", "-5")
	if got := retryAfter(header); got != 0 {
		t.Errorf("negative = %v", got)
	}

	header.Set("Retry-After", "9223372037")
	if got := retryAfter(header); got != 0 {
		t.Errorf("overflow = %v", got)
	}
}
