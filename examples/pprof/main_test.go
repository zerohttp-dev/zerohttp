package main

import (
	"encoding/base64"
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func basicAuth(user, password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password))
}

func localRequest(path string) *http.Request {
	return zhtest.NewRequest(http.MethodGet, path).
		WithRemoteAddr("127.0.0.1:12345").
		Build()
}

func TestRequiresAuth(t *testing.T) {
	w := zhtest.Serve(newApp("pprof", "secret"), localRequest("/debug/pprof/"))
	zhtest.AssertWith(t, w).
		Status(http.StatusUnauthorized).
		HeaderContains(httpx.HeaderWWWAuthenticate, "Basic")
}

func TestWrongPassword(t *testing.T) {
	w := zhtest.Serve(newApp("pprof", "secret"), zhtest.NewRequest(http.MethodGet, "/debug/pprof/").
		WithRemoteAddr("127.0.0.1:12345").
		WithHeader(httpx.HeaderAuthorization, basicAuth("pprof", "wrong")).
		Build())
	zhtest.AssertWith(t, w).Status(http.StatusUnauthorized)
}

func TestPprofIndex(t *testing.T) {
	w := zhtest.Serve(newApp("pprof", "secret"), zhtest.NewRequest(http.MethodGet, "/debug/pprof/").
		WithRemoteAddr("127.0.0.1:12345").
		WithHeader(httpx.HeaderAuthorization, basicAuth("pprof", "secret")).
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains("goroutine")
}

func TestCmdline(t *testing.T) {
	w := zhtest.Serve(newApp("pprof", "secret"), zhtest.NewRequest(http.MethodGet, "/debug/pprof/cmdline").
		WithRemoteAddr("127.0.0.1:12345").
		WithHeader(httpx.HeaderAuthorization, basicAuth("pprof", "secret")).
		Build())
	zhtest.AssertWith(t, w).IsSuccess().BodyNotEmpty()
}

func TestIPAllowlist(t *testing.T) {
	w := zhtest.Serve(newApp("pprof", "secret"), zhtest.NewRequest(http.MethodGet, "/debug/pprof/").
		WithRemoteAddr("192.0.2.1:12345").
		WithHeader(httpx.HeaderAuthorization, basicAuth("pprof", "secret")).
		Build())
	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
}
