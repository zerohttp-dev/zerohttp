package main

import (
	"net/http"
	"net/url"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func loginRequest(username, password string) *http.Request {
	return zhtest.NewRequest(http.MethodPost, "/login").
		WithForm(url.Values{
			"username": {username},
			"password": {password},
		}).
		Build()
}

func sessionCookie(t *testing.T, w interface {
	Result() *http.Response
},
) *http.Cookie {
	t.Helper()
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == "session_id" && cookie.Value != "" {
			return cookie
		}
	}
	t.Fatal("missing session_id cookie")
	return nil
}

func TestHomePage(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains("Session Demo")
}

func TestProfileRequiresLogin(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/profile").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusFound).
		Header("Location", "/login")
}

func TestLoginPage(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/login").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains("<form method=\"POST\">")
}

func TestLoginAndProfile(t *testing.T) {
	app := newApp()

	login := zhtest.Serve(app, loginRequest("admin", "password"))
	zhtest.AssertWith(t, login).
		Status(http.StatusFound).
		Header("Location", "/profile")
	cookie := sessionCookie(t, login)

	profile := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/profile").
		WithCookie(cookie).
		Build())
	zhtest.AssertWith(t, profile).
		IsSuccess().
		BodyContains("Welcome, admin!").
		BodyContains("<strong>Username:</strong> admin")
}

func TestLoginFailure(t *testing.T) {
	w := zhtest.Serve(newApp(), loginRequest("admin", "wrong"))
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains("Invalid credentials")
}

func TestLogout(t *testing.T) {
	app := newApp()

	login := zhtest.Serve(app, loginRequest("admin", "password"))
	cookie := sessionCookie(t, login)

	logout := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/logout").
		WithCookie(cookie).
		Build())
	zhtest.AssertWith(t, logout).
		Status(http.StatusFound).
		Header("Location", "/?message=Logged+out")

	profile := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/profile").
		WithCookie(cookie).
		Build())
	zhtest.AssertWith(t, profile).
		Status(http.StatusFound).
		Header("Location", "/login")
}
