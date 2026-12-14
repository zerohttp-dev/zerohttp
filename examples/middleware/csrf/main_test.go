package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func csrfTokenFrom(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == "csrf_token" {
			if c.Value == "" {
				t.Fatal("empty csrf_token cookie")
			}
			return c.Value
		}
	}
	t.Fatal("missing csrf_token cookie")
	return ""
}

func TestSafeRequestIssuesToken(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/form").Build())
	token := csrfTokenFrom(t, w)
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains("CSRF Protected Form").
		BodyContains(token)
}

func TestPostWithoutTokenRejected(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodPost, "/submit").
		WithForm(url.Values{"message": {"hello"}}).
		Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusForbidden).
		IsProblemDetail().
		ProblemDetailDetail("CSRF token is missing or invalid")
}

func TestPostWithValidTokenAccepted(t *testing.T) {
	formPage := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/form").Build())
	token := csrfTokenFrom(t, formPage)

	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodPost, "/submit").
		WithCookie(&http.Cookie{Name: "csrf_token", Value: token}).
		WithForm(url.Values{
			"csrf_token": {token},
			"name":       {"Alice"},
			"email":      {"alice@example.com"},
			"message":    {"hello"},
		}).
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("success", true).
		JSONPathEqual("data.name", "Alice")
}

func TestPostWithWrongTokenRejected(t *testing.T) {
	formPage := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/form").Build())
	token := csrfTokenFrom(t, formPage)

	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodPost, "/submit").
		WithCookie(&http.Cookie{Name: "csrf_token", Value: token}).
		WithForm(url.Values{
			"csrf_token": {"wrong-token"},
			"message":    {"hello"},
		}).
		Build())
	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
}

func TestPostWithoutCookieRejected(t *testing.T) {
	formPage := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/form").Build())
	token := csrfTokenFrom(t, formPage)

	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodPost, "/submit").
		WithForm(url.Values{
			"csrf_token": {token},
			"message":    {"hello"},
		}).
		Build())
	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
}

func TestAPIUpdateWithValidToken(t *testing.T) {
	apiPage := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api").Build())
	token := csrfTokenFrom(t, apiPage)
	zhtest.AssertWith(t, apiPage).IsSuccess().BodyContains(token)

	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodPost, "/api/update").
		WithCookie(&http.Cookie{Name: "csrf_token", Value: token}).
		WithForm(url.Values{
			"csrf_token": {token},
			"message":    {"hello from AJAX"},
		}).
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("success", true).
		JSONPathEqual("data.received", "hello from AJAX")
}

func TestAPIUpdateWithoutTokenRejected(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodPost, "/api/update").
		WithForm(url.Values{"message": {"hello"}}).
		Build())
	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
}
