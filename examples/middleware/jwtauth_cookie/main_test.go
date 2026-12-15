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

func loginCookies(t *testing.T, app http.Handler) (*http.Cookie, *http.Cookie) {
	t.Helper()
	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodPost, "/login").
		WithJSON(map[string]string{"username": "alice", "password": "secret"}).
		Build())
	zhtest.AssertWith(t, w).IsSuccess()

	var access, refresh *http.Cookie
	for _, c := range w.Result().Cookies() {
		switch c.Name {
		case "access_token":
			access = c
		case "refresh_token":
			refresh = c
		}
	}
	if access == nil || access.Value == "" {
		t.Fatal("missing access_token cookie")
	}
	if refresh == nil || refresh.Value == "" {
		t.Fatal("missing refresh_token cookie")
	}
	return access, refresh
}

func TestLoginSetsCookies(t *testing.T) {
	app := newApp(testSecret)
	access, refresh := loginCookies(t, app)

	if !access.HttpOnly || !refresh.HttpOnly {
		t.Fatal("expected HttpOnly cookies")
	}
	if access.Path != "/" || refresh.Path != "/auth" {
		t.Fatalf("unexpected cookie paths: %q and %q", access.Path, refresh.Path)
	}
}

func TestProfileWithCookie(t *testing.T) {
	app := newApp(testSecret)
	access, _ := loginCookies(t, app)

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/profile").
		WithCookie(access).
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("subject", "alice")
}

func TestProtectedRequiresCookie(t *testing.T) {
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

func TestRefreshWithCookie(t *testing.T) {
	app := newApp(testSecret)
	_, refresh := loginCookies(t, app)

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodPost, "/auth/refresh").
		WithCookie(refresh).
		Build())
	if w.Code != http.StatusOK {
		t.Fatalf("refresh failed with status %d: %s", w.Code, w.Body.String())
	}
	var tokens tokenResponse
	if err := json.Unmarshal(w.Body.Bytes(), &tokens); err != nil {
		t.Fatalf("decode refresh response: %v", err)
	}
	if tokens.AccessToken == "" {
		t.Fatal("empty refreshed access token")
	}

	profile := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/api/profile").
		WithHeader(httpx.HeaderAuthorization, "Bearer "+tokens.AccessToken).
		Build())
	zhtest.AssertWith(t, profile).
		IsSuccess().
		JSONPathEqual("subject", "alice")
}

func TestLogoutRevokesRefreshToken(t *testing.T) {
	app := newApp(testSecret)
	_, refresh := loginCookies(t, app)

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodPost, "/auth/logout").
		WithCookie(refresh).
		Build())
	zhtest.AssertWith(t, w).Status(http.StatusNoContent)

	w = zhtest.Serve(app, zhtest.NewRequest(http.MethodPost, "/auth/refresh").
		WithCookie(refresh).
		Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusUnauthorized).
		IsProblemDetail().
		ProblemDetailDetail("token has been revoked")
}
