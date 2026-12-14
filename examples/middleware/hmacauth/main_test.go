package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/middleware/hmacauth"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

const (
	serviceASecret = "super-secret-key-at-least-32-bytes-long!!"
	serviceBSecret = "another-secret-key-for-service-b-abc123"
)

func signForTest(t *testing.T, req *http.Request, accessKeyID, secret string) {
	t.Helper()
	signer := hmacauth.NewSigner(accessKeyID, secret)
	if err := signer.SignRequest(req); err != nil {
		t.Fatalf("sign request: %v", err)
	}
}

func TestHealthIsPublic(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/health").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("status", "healthy")
}

func TestProtectedRouteRequiresSignature(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/data").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusUnauthorized).
		IsProblemDetail().
		ProblemDetailStatus(http.StatusUnauthorized)
}

func TestSignedRequestAccepted(t *testing.T) {
	req := zhtest.NewRequest(http.MethodGet, "/api/data").Build()
	signForTest(t, req, "service-a", serviceASecret)

	w := zhtest.Serve(newApp(), req)
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "Hello from protected API").
		JSONPathEqual("authenticated_as", "service-a")
}

func TestSecondServiceCredentials(t *testing.T) {
	req := zhtest.NewRequest(http.MethodGet, "/api/data").Build()
	signForTest(t, req, "service-b", serviceBSecret)

	w := zhtest.Serve(newApp(), req)
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("authenticated_as", "service-b")
}

func TestWrongSecretRejected(t *testing.T) {
	req := zhtest.NewRequest(http.MethodGet, "/api/data").Build()
	signForTest(t, req, "service-a", serviceBSecret)

	w := zhtest.Serve(newApp(), req)
	zhtest.AssertWith(t, w).Status(http.StatusUnauthorized)
}

func TestUnknownAccessKeyRejected(t *testing.T) {
	req := zhtest.NewRequest(http.MethodGet, "/api/data").Build()
	signForTest(t, req, "unknown-service", serviceASecret)

	w := zhtest.Serve(newApp(), req)
	zhtest.AssertWith(t, w).Status(http.StatusUnauthorized)
}

func TestPresignedURLAccepted(t *testing.T) {
	signer := hmacauth.NewSigner("service-a", serviceASecret)
	raw := httptest.NewRequest(http.MethodGet, "http://example.com/api/download", nil)
	link, err := signer.PresignURL(raw, time.Minute)
	if err != nil {
		t.Fatalf("presign URL: %v", err)
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatalf("parse presigned URL: %v", err)
	}

	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, u.RequestURI()).Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "Download access granted").
		JSONPathEqual("authenticated_as", "service-a")
}

func TestPresignedURLTamperingRejected(t *testing.T) {
	signer := hmacauth.NewSigner("service-a", serviceASecret)
	raw := httptest.NewRequest(http.MethodGet, "http://example.com/api/download", nil)
	link, err := signer.PresignURL(raw, time.Minute)
	if err != nil {
		t.Fatalf("presign URL: %v", err)
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatalf("parse presigned URL: %v", err)
	}
	q := u.Query()
	q.Set("extra", "1")
	u.RawQuery = q.Encode()

	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, u.RequestURI()).Build())
	zhtest.AssertWith(t, w).Status(http.StatusUnauthorized)
}

func TestPresignedURLNotAllowedOnAPI(t *testing.T) {
	signer := hmacauth.NewSigner("service-a", serviceASecret)
	raw := httptest.NewRequest(http.MethodGet, "http://example.com/api/data", nil)
	link, err := signer.PresignURL(raw, time.Minute)
	if err != nil {
		t.Fatalf("presign URL: %v", err)
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatalf("parse presigned URL: %v", err)
	}

	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, u.RequestURI()).Build())
	zhtest.AssertWith(t, w).Status(http.StatusUnauthorized)
}
