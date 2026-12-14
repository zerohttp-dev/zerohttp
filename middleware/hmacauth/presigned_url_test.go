package hmacauth

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

// TestPresignedURL_WorksForIndependentConsumers pins the consumer contract of
// a presigned URL: the link is minted by a server and opened by a client whose
// Accept header the server cannot know.
func TestPresignedURL_WorksForIndependentConsumers(t *testing.T) {
	server := httptest.NewServer(lowTestHandler(t, Config{AllowPresignedURLs: true}))
	t.Cleanup(server.Close)

	signer := NewSigner("test-key", lowTestSecret)

	mint := func(accept string) string {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, server.URL+"/api/data", nil)
		zhtest.AssertNoError(t, err)
		if accept != "" {
			req.Header.Set(httpx.HeaderAccept, accept)
		}
		link, err := signer.PresignURL(req, 5*time.Minute)
		zhtest.AssertNoError(t, err)
		return link
	}

	fetch := func(link, accept string) int {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, link, nil)
		zhtest.AssertNoError(t, err)
		if accept != "" {
			req.Header.Set(httpx.HeaderAccept, accept)
		}
		resp, err := http.DefaultClient.Do(req)
		zhtest.AssertNoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			body := make([]byte, 4096)
			n, _ := resp.Body.Read(body)
			t.Logf("status=%d body=%s link=%s", resp.StatusCode, body[:n], link)
		}
		return resp.StatusCode
	}

	withoutAccept := mint("")
	withAccept := mint("application/vnd.example.v1+json")

	zhtest.AssertEqual(t, http.StatusOK, fetch(withoutAccept, ""))
	zhtest.AssertEqual(t, http.StatusOK, fetch(withoutAccept, "*/*"))
	zhtest.AssertEqual(t, http.StatusOK, fetch(withAccept, ""))
	zhtest.AssertEqual(t, http.StatusOK, fetch(withAccept, "text/html"))
}

// TestPresignedURL_SignedHeadersExcludeSelectors pins that the presigning
// request's version selector and Accept do not leak into the signed header
// list, which would bind the consumer to values it never saw.
func TestPresignedURL_SignedHeadersExcludeSelectors(t *testing.T) {
	signer := NewSigner("test-key", lowTestSecret)
	req := httptest.NewRequest(http.MethodGet, "https://api.example.com/data", nil)
	req.Header.Set(httpx.HeaderAccept, "application/vnd.example.v1+json")
	req.Header.Set(DefaultVersionHeader, "v1")

	link, err := signer.PresignURL(req, 5*time.Minute)
	zhtest.AssertNoError(t, err)

	zhtest.AssertTrue(t, strings.Contains(link, QuerySignedHeaders+"=host%3Bx-timestamp"))
	zhtest.AssertFalse(t, strings.Contains(link, "accept"))
	zhtest.AssertFalse(t, strings.Contains(strings.ToLower(link), "api-version"))
}

// TestHMACAuth_HeaderSignatureWithoutSelectorsStillVerifies pins compatibility
// with hand-written signers that sign only the headers they list in
// SignedHeaders, as the format documents.
func TestHMACAuth_HeaderSignatureWithoutSelectorsStillVerifies(t *testing.T) {
	handler := lowTestHandler(t, Config{AllowUnsignedPayload: true})
	timestamp := time.Now().UTC()

	req := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	req.Header.Set(httpx.HeaderAccept, "application/json")
	signOnly(t, req, timestamp, []string{"host", "x-timestamp"})

	zhtest.AssertEqual(t, http.StatusOK, serveHMACRequest(handler, req))
}

// TestHMACAuth_UnsignedVersionSelectorRejected pins that a header-mode request
// cannot select an API version without covering the selector.
func TestHMACAuth_UnsignedVersionSelectorRejected(t *testing.T) {
	handler := lowTestHandler(t, Config{AllowUnsignedPayload: true})
	timestamp := time.Now().UTC()

	req := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	req.Header.Set(DefaultVersionHeader, "v1")
	signOnly(t, req, timestamp, []string{"host", "x-timestamp"})

	zhtest.AssertEqual(t, http.StatusUnauthorized, serveHMACRequest(handler, req))

	signed := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	signed.Header.Set(DefaultVersionHeader, "v1")
	signOnly(t, signed, timestamp, []string{"host", "x-timestamp", "api-version"})

	zhtest.AssertEqual(t, http.StatusOK, serveHMACRequest(handler, signed))
}

// TestHMACSigner_ListsVersionSelectorAndAccept pins that the default signer
// advertises the selectors it covers, so SignedHeaders remains the complete
// description of the signature.
func TestHMACSigner_ListsVersionSelectorAndAccept(t *testing.T) {
	signer := NewSigner("test-key", lowTestSecret)
	req := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	req.Header.Set(DefaultVersionHeader, "v1")
	req.Header.Set(httpx.HeaderAccept, "application/vnd.example.v1+json")

	zhtest.AssertNoError(t, signer.SignRequest(req))

	authorization := req.Header.Get(httpx.HeaderAuthorization)
	zhtest.AssertTrue(t, strings.Contains(authorization, "SignedHeaders=host;x-timestamp;api-version;accept"))
}

// signOnly adds a header-authentication signature that covers exactly the
// listed headers, the way a hand-written client builds it.
func signOnly(t *testing.T, req *http.Request, timestamp time.Time, signedHeaders []string) {
	t.Helper()

	req.Header.Set(httpx.HeaderXTimestamp, timestamp.Format(time.RFC3339))
	headers := canonicalHeaders(req, signedHeaders, httpx.HeaderXTimestamp, time.Time{})
	credential := credentialString("test-key", timestamp)
	canonical := buildCanonicalRequest(req, req.URL.Query(), credential, headers, "UNSIGNED-PAYLOAD", false)
	signature := base64.StdEncoding.EncodeToString(computeHMACSignature(lowTestSecret, canonical, SHA256))

	req.Header.Set(httpx.HeaderAuthorization, "HMAC-SHA256 Credential="+credential+
		", SignedHeaders="+strings.Join(signedHeaders, ";")+", Signature="+signature)
}
