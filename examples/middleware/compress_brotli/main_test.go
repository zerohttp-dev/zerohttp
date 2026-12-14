package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"testing"

	"github.com/andybalholm/brotli"
	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestBrotliCompression(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").
		WithHeader(httpx.HeaderAcceptEncoding, "br").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header(httpx.HeaderContentEncoding, "br").
		HeaderContains(httpx.HeaderVary, httpx.HeaderAcceptEncoding)

	body, err := io.ReadAll(brotli.NewReader(bytes.NewReader(w.Body.Bytes())))
	if err != nil {
		t.Fatalf("read brotli body: %v", err)
	}
	zhtest.AssertContains(t, string(body), "Hello, Brotli Compressed World!")
}

func TestBrotliPreferredWhenEqual(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").
		WithHeader(httpx.HeaderAcceptEncoding, "gzip, br").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header(httpx.HeaderContentEncoding, "br")
}

func TestGzipStillAvailable(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").
		WithHeader(httpx.HeaderAcceptEncoding, "gzip").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header(httpx.HeaderContentEncoding, "gzip")

	r, err := gzip.NewReader(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatalf("open gzip reader: %v", err)
	}
	defer func() { _ = r.Close() }()
	body, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read gzip body: %v", err)
	}
	zhtest.AssertContains(t, string(body), "Hello, Brotli Compressed World!")
}
