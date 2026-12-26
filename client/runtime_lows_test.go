package client

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

type nilResponseDecoder struct{}

func (*nilResponseDecoder) DecodeResponse(int, http.Header, []byte) error {
	panic("DecodeResponse called on a nil decoder")
}

type nilErrorDecoder struct{}

func (*nilErrorDecoder) Error() string { return "nil decoder" }

func (*nilErrorDecoder) DecodeError(*Error) error {
	panic("DecodeError called on a nil decoder")
}

func TestTypedNilDecoders(t *testing.T) {
	resp := &response{status: 200, contentType: "application/json", body: []byte("{}")}
	var out *nilResponseDecoder
	err := decodeResponse(resp, out)
	var decodeErr *DecodeError
	if !errors.As(err, &decodeErr) {
		t.Fatalf("decodeResponse() error = %v, want a DecodeError", err)
	}

	var decoder *nilErrorDecoder
	apiErr := &Error{StatusCode: http.StatusBadRequest}
	if got := decodeError(Request{ErrorDecoder: decoder}, apiErr); !errors.Is(got, apiErr) {
		t.Fatalf("decodeError() = %v, want the base error", got)
	}
}

func TestIsCSRFProblemExtensions(t *testing.T) {
	for _, member := range []string{"message", "error"} {
		problem := &Problem{Extensions: map[string]any{member: "invalid CSRF token"}}
		if !isCSRFProblem(problem) {
			t.Fatalf("isCSRFProblem(%s) = false, want true", member)
		}
	}
}

func TestCredentialRedirectsAreRefused(t *testing.T) {
	var foreignHits atomic.Int32
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		foreignHits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(foreign.Close)

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, foreign.URL, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirector.Close)

	check := func(t *testing.T, c *Client, req Request) {
		t.Helper()
		err := c.Do(context.Background(), req, nil)
		if err == nil || !errors.Is(err, errCrossOriginRedirect) {
			t.Fatalf("Do() error = %v, want a cross-origin redirect error", err)
		}
	}

	t.Run("named security", func(t *testing.T) {
		c, err := New(
			WithBaseURL(redirector.URL),
			WithSecurityBearerToken("bearer", "secret"),
		)
		if err != nil {
			t.Fatal(err)
		}
		check(t, c, Request{
			Method:   http.MethodGet,
			Path:     "/",
			Security: [][]SecurityScheme{{{Name: "bearer"}}},
		})
	})

	t.Run("request cookies", func(t *testing.T) {
		c, err := New(WithBaseURL(redirector.URL))
		if err != nil {
			t.Fatal(err)
		}
		check(t, c, Request{
			Method:  http.MethodGet,
			Path:    "/",
			Cookies: []*http.Cookie{{Name: "session", Value: "secret"}},
		})
	})

	t.Run("custom jar", func(t *testing.T) {
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		c, err := New(
			WithBaseURL(redirector.URL),
			WithHTTPClient(&http.Client{Jar: jar}),
		)
		if err != nil {
			t.Fatal(err)
		}
		check(t, c, Request{Method: http.MethodGet, Path: "/"})
	})

	if got := foreignHits.Load(); got != 0 {
		t.Fatalf("redirect target received %d requests, want 0", got)
	}
}

func TestCSRFTokenFromForeignOriginRefused(t *testing.T) {
	foreign, err := url.Parse("https://evil.example/token")
	if err != nil {
		t.Fatal(err)
	}
	httpClient := &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"X-Csrf-Token": {"foreign"}},
			Body:       io.NopCloser(strings.NewReader(`{"token":"foreign"}`)),
			Request:    &http.Request{URL: foreign},
		}, nil
	})}
	c, err := New(
		WithBaseURL("https://api.example.com"),
		WithCSRF(CSRFConfig{TokenPath: "/token"}),
		WithHTTPClient(httpClient),
	)
	if err != nil {
		t.Fatal(err)
	}
	err = c.Do(context.Background(), Request{
		Method: http.MethodPost,
		Path:   "/notes",
		JSON:   map[string]string{"title": "note"},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "another origin") {
		t.Fatalf("Do() error = %v, want a foreign origin error", err)
	}
	if got := c.CSRFToken(); got != "" {
		t.Fatalf("CSRF token = %q, want empty", got)
	}
}

func TestCSRFRetryUsesRotatedToken(t *testing.T) {
	var tokenFetches, noteAttempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			tokenFetches.Add(1)
			w.Header().Set("X-CSRF-Token", "old")
			w.WriteHeader(http.StatusOK)
		case "/notes":
			noteAttempts.Add(1)
			if r.Header.Get("X-CSRF-Token") != "new" {
				w.Header().Set("X-CSRF-Token", "new")
				writeProblem(w, http.StatusForbidden, "Forbidden", "CSRF token is missing or invalid")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	c, err := New(
		WithBaseURL(srv.URL),
		WithCSRF(CSRFConfig{TokenPath: "/token"}),
	)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		OK bool `json:"ok"`
	}
	if err := c.Do(context.Background(), Request{
		Method: http.MethodPost,
		Path:   "/notes",
		JSON:   map[string]string{"title": "note"},
	}, &out); err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	if !out.OK {
		t.Fatalf("response = %+v", out)
	}
	if got := tokenFetches.Load(); got != 1 {
		t.Errorf("token fetches = %d, want 1", got)
	}
	if got := noteAttempts.Load(); got != 2 {
		t.Errorf("note attempts = %d, want 2", got)
	}
	if got := c.CSRFToken(); got != "new" {
		t.Errorf("CSRF token = %q, want new", got)
	}
}
