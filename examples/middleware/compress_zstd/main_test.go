package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"testing"

	"github.com/klauspost/compress/zstd"
	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func zstdBody(t *testing.T, data []byte) string {
	t.Helper()
	decoder, err := zstd.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("open zstd reader: %v", err)
	}
	defer decoder.Close()
	body, err := io.ReadAll(decoder)
	if err != nil {
		t.Fatalf("read zstd body: %v", err)
	}
	return string(body)
}

func TestZstdCompression(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").
		WithHeader(httpx.HeaderAcceptEncoding, "zstd").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header(httpx.HeaderContentEncoding, "zstd").
		HeaderContains(httpx.HeaderVary, httpx.HeaderAcceptEncoding)
	zhtest.AssertContains(t, zstdBody(t, w.Body.Bytes()), "Hello, Zstd Compressed World!")
}

func TestZstdPreferredWhenEqual(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").
		WithHeader(httpx.HeaderAcceptEncoding, "gzip, zstd").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header(httpx.HeaderContentEncoding, "zstd")
}

func TestGzipFallback(t *testing.T) {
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
	zhtest.AssertContains(t, string(body), "Hello, Zstd Compressed World!")
}
