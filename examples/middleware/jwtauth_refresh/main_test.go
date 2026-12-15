package main

import (
	"encoding/json"
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

var testSecret = []byte("0123456789abcdef0123456789abcdef")

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
}

func login(t *testing.T, app http.Handler) tokenResponse {
	t.Helper()
	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodPost, "/login").
		WithJSON(map[string]string{"username": "alice", "password": "secret"}).
		Build())
	if w.Code != http.StatusOK {
		t.Fatalf("login failed with status %d: %s", w.Code, w.Body.String())
	}
	var body tokenResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode login response: %v", err)
	}
	if body.AccessToken == "" || body.RefreshToken == "" {
		t.Fatal("missing tokens in login response")
	}
	return body
}

func TestProtectedRequiresToken(t *testing.T) {
	w := zhtest.Serve(newApp(testSecret), zhtest.NewRequest(http.MethodGet, "/api/profile").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusUnauthorized).
		IsProblemDetail()
}

func TestLoginRejectsBadCredentials(t *testing.T) {
	w := zhtest.Serve(newApp(testSecret), zhtest.NewRequest(http.MethodPost, "/login").
		WithJSON(map[string]string{"username": "alice", "password": "wrong"}).
		Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusUnauthorized).
		JSONPathEqual("error", "invalid credentials")
}

func TestLoginAndProfile(t *testing.T) {
	app := newApp(testSecret)
	tokens := login(t, app)

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/profile").
		WithHeader(httpx.HeaderAuthorization, "Bearer "+tokens.AccessToken).
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("subject", "alice").
		JSONPathEqual("message", "This is your profile")
}

func TestAdminScopeRequired(t *testing.T) {
	app := newApp(testSecret)
	tokens := login(t, app)

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/admin").
		WithHeader(httpx.HeaderAuthorization, "Bearer "+tokens.AccessToken).
		Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusForbidden).
		JSONPathEqual("error", "admin scope required")
}

func TestRefreshToken(t *testing.T) {
	app := newApp(testSecret)
	tokens := login(t, app)

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodPost, "/auth/refresh").
		WithJSON(map[string]string{"refresh_token": tokens.RefreshToken}).
		Build())
	if w.Code != http.StatusOK {
		t.Fatalf("refresh failed with status %d: %s", w.Code, w.Body.String())
	}
	var refreshed tokenResponse
	if err := json.Unmarshal(w.Body.Bytes(), &refreshed); err != nil {
		t.Fatalf("decode refresh response: %v", err)
	}
	if refreshed.AccessToken == "" {
		t.Fatal("empty refreshed access token")
	}

	profile := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/profile").
		WithHeader(httpx.HeaderAuthorization, "Bearer "+refreshed.AccessToken).
		Build())
	zhtest.AssertWith(t, profile).
		IsSuccess().
		JSONPathEqual("subject", "alice")
}

func TestLogoutRevokesRefreshToken(t *testing.T) {
	app := newApp(testSecret)
	tokens := login(t, app)

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodPost, "/logout").
		WithJSON(map[string]string{"refresh_token": tokens.RefreshToken}).
		Build())
	zhtest.AssertWith(t, w).Status(http.StatusNoContent)

	w = zhtest.Serve(app, zhtest.NewRequest(http.MethodPost, "/auth/refresh").
		WithJSON(map[string]string{"refresh_token": tokens.RefreshToken}).
		Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusUnauthorized).
		IsProblemDetail().
		ProblemDetailDetail("token has been revoked")
}
