package hmacauth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

const lowTestSecret = "test-secret-key-that-is-32-bytes-long!"

func lowTestHandler(t *testing.T, cfg Config) http.Handler {
	t.Helper()

	if cfg.CredentialStore == nil {
		cfg.CredentialStore = func(string) []string { return []string{lowTestSecret} }
	}
	return New(cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
}

func serveHMACRequest(handler http.Handler, req *http.Request) int {
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr.Code
}

func TestHMACAuth_RepeatedSignedHeaderValues(t *testing.T) {
	handler := lowTestHandler(t, Config{})

	signer := NewSigner("test-key", lowTestSecret)
	signer.SetHeadersToSign([]string{"host", "x-timestamp", "x-custom"})

	req := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	req.Header.Add("X-Custom", "first")
	req.Header.Add("X-Custom", "second")
	zhtest.AssertNoError(t, signer.SignRequest(req))

	zhtest.AssertEqual(t, http.StatusOK, serveHMACRequest(handler, req))

	tests := []struct {
		name   string
		values []string
	}{
		{name: "second value changed", values: []string{"first", "changed"}},
		{name: "value injected", values: []string{"first", "second", "injected"}},
		{name: "value removed", values: []string{"first"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tampered := req.Clone(req.Context())
			tampered.Header["X-Custom"] = tt.values
			zhtest.AssertEqual(t, http.StatusUnauthorized, serveHMACRequest(handler, tampered))
		})
	}
}

func TestHMACAuth_EmptyFirstHeaderValueIsSigned(t *testing.T) {
	handler := lowTestHandler(t, Config{})

	signer := NewSigner("test-key", lowTestSecret)
	signer.SetHeadersToSign([]string{"host", "x-timestamp", "x-empty"})

	req := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	req.Header.Add("X-Empty", "")
	req.Header.Add("X-Empty", "hidden")

	signedHeaders := signer.buildSignedHeadersList(req, false)
	zhtest.AssertTrue(t, slices.Contains(signedHeaders, "x-empty"))

	zhtest.AssertNoError(t, signer.SignRequest(req))
	zhtest.AssertEqual(t, http.StatusOK, serveHMACRequest(handler, req))

	tampered := req.Clone(req.Context())
	tampered.Header["X-Empty"] = []string{"", "changed"}
	zhtest.AssertEqual(t, http.StatusUnauthorized, serveHMACRequest(handler, tampered))
}

func TestHMACAuth_HeaderValueWhitespaceCanonicalization(t *testing.T) {
	handler := lowTestHandler(t, Config{})
	signer := NewSigner("test-key", lowTestSecret)
	signer.SetHeadersToSign([]string{"host", "x-timestamp", "x-custom"})

	// Optional whitespace is trimmed, so a value net/http transports as
	// "padded" verifies whether the signer saw it padded or unpadded.
	padded := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	padded.Header.Add("X-Custom", "  padded  ")
	zhtest.AssertNoError(t, signer.SignRequest(padded))
	zhtest.AssertEqual(t, http.StatusOK, serveHMACRequest(handler, padded))

	equivalent := padded.Clone(padded.Context())
	equivalent.Header.Set("X-Custom", "padded")
	zhtest.AssertEqual(t, http.StatusOK, serveHMACRequest(handler, equivalent))

	tampered := padded.Clone(padded.Context())
	tampered.Header.Set("X-Custom", "pad ded")
	zhtest.AssertEqual(t, http.StatusUnauthorized, serveHMACRequest(handler, tampered))

	// The same signature must verify through a real HTTP server, where the
	// transport trims the value before the verifier sees it.
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	wire, err := http.NewRequest(http.MethodGet, server.URL+"/api/data", nil)
	zhtest.AssertNoError(t, err)
	wire.Header.Set("X-Custom", "  padded  ")
	zhtest.AssertNoError(t, signer.SignRequest(wire))
	resp, err := http.DefaultClient.Do(wire)
	zhtest.AssertNoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	zhtest.AssertEqual(t, http.StatusOK, resp.StatusCode)
}

func TestHMACAuth_BindsAPIVersionHeader(t *testing.T) {
	handler := lowTestHandler(t, Config{})

	signer := NewSigner("test-key", lowTestSecret)
	req := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	req.Header.Set(DefaultVersionHeader, "v1")
	zhtest.AssertNoError(t, signer.SignRequest(req))
	zhtest.AssertEqual(t, http.StatusOK, serveHMACRequest(handler, req))

	tampered := req.Clone(req.Context())
	tampered.Header.Set(DefaultVersionHeader, "v2")
	zhtest.AssertEqual(t, http.StatusUnauthorized, serveHMACRequest(handler, tampered))
}

func TestHMACAuth_BindsAcceptMediaType(t *testing.T) {
	handler := lowTestHandler(t, Config{})

	signer := NewSigner("test-key", lowTestSecret)
	req := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	req.Header.Set(httpx.HeaderAccept, "application/vnd.example.v1+json")
	zhtest.AssertNoError(t, signer.SignRequest(req))
	zhtest.AssertEqual(t, http.StatusOK, serveHMACRequest(handler, req))

	tampered := req.Clone(req.Context())
	tampered.Header.Set(httpx.HeaderAccept, "application/vnd.example.v2+json")
	zhtest.AssertEqual(t, http.StatusUnauthorized, serveHMACRequest(handler, tampered))
}

func TestHMACAuth_BindsCustomVersionHeader(t *testing.T) {
	handler := lowTestHandler(t, Config{VersionHeader: "X-API-Version"})

	signer := NewSigner("test-key", lowTestSecret)
	signer.SetVersionHeader("X-API-Version")

	req := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	req.Header.Set("X-API-Version", "v1")
	zhtest.AssertNoError(t, signer.SignRequest(req))
	zhtest.AssertEqual(t, http.StatusOK, serveHMACRequest(handler, req))

	tampered := req.Clone(req.Context())
	tampered.Header.Set("X-API-Version", "v2")
	zhtest.AssertEqual(t, http.StatusUnauthorized, serveHMACRequest(handler, tampered))
}

func TestHMACAuth_RejectsNonCanonicalHeaderSignature(t *testing.T) {
	handler := lowTestHandler(t, Config{})

	signer := NewSigner("test-key", lowTestSecret)
	req := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	zhtest.AssertNoError(t, signer.SignRequest(req))

	auth := req.Header.Get(httpx.HeaderAuthorization)
	const marker = "Signature="
	i := strings.Index(auth, marker)
	zhtest.AssertTrue(t, i >= 0)
	signature := auth[i+len(marker):]
	zhtest.AssertTrue(t, len(signature) > 4)

	t.Run("line break", func(t *testing.T) {
		tampered := req.Clone(req.Context())
		tampered.Header.Set(httpx.HeaderAuthorization, auth[:i+len(marker)]+signature[:4]+"\n"+signature[4:])
		zhtest.AssertEqual(t, http.StatusUnauthorized, serveHMACRequest(handler, tampered))
	})

	t.Run("nonzero trailing bits", func(t *testing.T) {
		tampered := req.Clone(req.Context())
		altered := flipLastStdBase64Bit(signature)
		tampered.Header.Set(httpx.HeaderAuthorization, auth[:i+len(marker)]+altered)
		zhtest.AssertEqual(t, http.StatusUnauthorized, serveHMACRequest(handler, tampered))
	})
}

const stdBase64Alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

// flipLastStdBase64Bit changes only the padding bits of the final base64 data
// character before the padding. A non-strict decoder returns the same
// signature bytes, so the signature used to be accepted.
func flipLastStdBase64Bit(value string) string {
	i := len(value) - 1
	for i >= 0 && value[i] == '=' {
		i--
	}
	pos := strings.IndexByte(stdBase64Alphabet, value[i])
	return value[:i] + string(stdBase64Alphabet[pos^1]) + value[i+1:]
}

func TestHMACAuth_RejectsNonCanonicalPresignedSignature(t *testing.T) {
	handler := lowTestHandler(t, Config{AllowPresignedURLs: true})

	signer := NewSigner("test-key", lowTestSecret)
	req := httptest.NewRequest(http.MethodGet, "http://example.com/files/report", nil)
	presigned, err := signer.PresignURL(req, time.Hour)
	zhtest.AssertNoError(t, err)

	u, err := url.Parse(presigned)
	zhtest.AssertNoError(t, err)
	q := u.Query()
	signature := q.Get(QuerySignature)
	zhtest.AssertTrue(t, len(signature) > 4)
	q.Set(QuerySignature, signature[:4]+"\n"+signature[4:])
	u.RawQuery = q.Encode()

	tampered := httptest.NewRequest(http.MethodGet, u.String(), nil)
	zhtest.AssertEqual(t, http.StatusUnauthorized, serveHMACRequest(handler, tampered))
}
