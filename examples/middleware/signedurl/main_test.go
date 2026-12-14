package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func signedLink(t *testing.T) *url.URL {
	t.Helper()
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/link").Build())
	zhtest.AssertWith(t, w).IsSuccess()

	var body struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode link response: %v", err)
	}
	u, err := url.Parse(body.URL)
	if err != nil {
		t.Fatalf("parse signed URL: %v", err)
	}
	return u
}

func TestSignedLinkGrantsAccess(t *testing.T) {
	u := signedLink(t)
	req := zhtest.NewRequest(http.MethodGet, u.RequestURI()).WithHost(u.Host).Build()
	w := zhtest.Serve(newApp(), req)
	zhtest.AssertWith(t, w).
		IsSuccess().
		Body("contents of report.pdf")
}

func TestSignedLinkRequiresSignature(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/files/report.pdf").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusForbidden).
		IsProblemDetail().
		ProblemDetailDetail("invalid or expired signature")
}

func TestTamperedSignedLinkRejected(t *testing.T) {
	u := signedLink(t)
	q := u.Query()
	q.Set("download", "2")
	u.RawQuery = q.Encode()

	req := zhtest.NewRequest(http.MethodGet, u.RequestURI()).WithHost(u.Host).Build()
	w := zhtest.Serve(newApp(), req)
	zhtest.AssertWith(t, w).
		Status(http.StatusForbidden).
		ProblemDetailDetail("invalid or expired signature")
}

func TestSignedLinkBoundToHost(t *testing.T) {
	u := signedLink(t)
	req := zhtest.NewRequest(http.MethodGet, u.RequestURI()).WithHost("evil.example.com").Build()
	w := zhtest.Serve(newApp(), req)
	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
}
