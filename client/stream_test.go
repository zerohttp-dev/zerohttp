package client

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDoStream(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Stream", "yes")
		_, _ = io.WriteString(w, "streamed body")
	})

	c := newTestClient(t, srv.URL, WithResponseEditor(func(context.Context, *http.Response) error {
		t.Error("response editor ran for a streamed response")
		return nil
	}))
	stream, err := c.DoStream(context.Background(), Request{Method: http.MethodGet, Path: "/download"})
	if err != nil {
		t.Fatalf("DoStream() error = %v", err)
	}
	defer func() { _ = stream.Close() }()
	if stream.StatusCode != http.StatusOK || stream.Header.Get("X-Stream") != "yes" {
		t.Fatalf("stream = %+v", stream)
	}
	if stream.ContentType != "application/octet-stream" {
		t.Fatalf("ContentType = %q", stream.ContentType)
	}
	data, err := io.ReadAll(stream.Body)
	if err != nil || string(data) != "streamed body" {
		t.Fatalf("ReadAll() = %q, %v", data, err)
	}
}

func TestDoStreamErrorResponse(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"title":"bad","detail":"nope"}`)
	})

	c := newTestClient(t, srv.URL)
	_, err := c.DoStream(context.Background(), Request{Method: http.MethodGet, Path: "/bad"})
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusBadRequest || apiErr.Problem.Detail != "nope" {
		t.Fatalf("DoStream() error = %v", err)
	}
}

func TestRequestBodyReader(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if got := r.Header.Get("Content-Type"); got != "application/octet-stream" {
			t.Errorf("Content-Type = %q", got)
		}
		w.WriteHeader(http.StatusNoContent)
		if string(data) != "payload" {
			t.Errorf("body = %q", data)
		}
	})

	c := newTestClient(t, srv.URL)
	if err := c.Do(context.Background(), Request{
		Method:      http.MethodPost,
		Path:        "/upload",
		BodyReader:  strings.NewReader("payload"),
		ContentType: "application/octet-stream",
	}, nil); err != nil {
		t.Fatalf("Do() error = %v", err)
	}
}

func TestRequestBodyReaderBootstrapsCSRF(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/csrf" {
			w.Header().Set("X-CSRF-Token", "token")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if got := r.Header.Get("X-CSRF-Token"); got != "token" {
			t.Errorf("X-CSRF-Token = %q", got)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	c := newTestClient(t, srv.URL, WithCSRF(CSRFConfig{TokenPath: "/csrf"}))
	err := c.Do(context.Background(), Request{
		Method:     http.MethodPost,
		Path:       "/upload",
		BodyReader: strings.NewReader("payload"),
	}, nil)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
}

func TestRequestBodyReaderDisablesRetry(t *testing.T) {
	var attempts atomic.Int32
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	})

	c := newTestClient(t, srv.URL, WithRetry(RetryConfig{MaxAttempts: 3}))
	err := c.Do(context.Background(), Request{
		Method:     http.MethodPost,
		Path:       "/upload",
		BodyReader: bytes.NewReader([]byte("payload")),
	}, nil)
	if err == nil {
		t.Fatal("Do() succeeded")
	}
	if got := attempts.Load(); got != 1 {
		t.Fatalf("attempts = %d, want 1", got)
	}
}

func TestStreamValidation(t *testing.T) {
	c := newTestClient(t, "http://example.com")
	_, err := c.DoStream(context.Background(), Request{
		Method:     http.MethodPost,
		Path:       "/x",
		Body:       []byte("a"),
		BodyReader: strings.NewReader("b"),
	})
	if err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
		t.Fatalf("DoStream() error = %v", err)
	}
	var nilStream *Stream
	if err := nilStream.Close(); err != nil {
		t.Fatalf("nil Stream.Close() = %v", err)
	}
}
