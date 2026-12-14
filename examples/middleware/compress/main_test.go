package main

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"io"
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func gunzip(t *testing.T, data []byte) string {
	t.Helper()
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("open gzip reader: %v", err)
	}
	defer func() { _ = r.Close() }()
	body, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read gzip body: %v", err)
	}
	return string(body)
}

func TestGzipCompression(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").
		WithHeader(httpx.HeaderAcceptEncoding, "gzip").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header(httpx.HeaderContentEncoding, "gzip").
		HeaderContains(httpx.HeaderVary, httpx.HeaderAcceptEncoding)
	zhtest.AssertContains(t, gunzip(t, w.Body.Bytes()), "Hello, Compressed World!")
}

func TestDeflateCompression(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").
		WithHeader(httpx.HeaderAcceptEncoding, "deflate").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header(httpx.HeaderContentEncoding, "deflate")

	r, err := zlib.NewReader(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatalf("open zlib reader: %v", err)
	}
	defer func() { _ = r.Close() }()
	body, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read deflate body: %v", err)
	}
	zhtest.AssertContains(t, string(body), "Hello, Compressed World!")
}

func TestNoCompressionWithoutAcceptEncoding(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		HeaderNotExists(httpx.HeaderContentEncoding).
		BodyContains("Hello, Compressed World!")
}

func TestJSONCompressed(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/data").
		WithHeader(httpx.HeaderAcceptEncoding, "gzip").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header(httpx.HeaderContentEncoding, "gzip")
	zhtest.AssertContains(t, gunzip(t, w.Body.Bytes()), "This JSON response is compressed")
}
