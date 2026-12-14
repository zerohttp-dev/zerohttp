package main

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func deprecationValue(t time.Time) string {
	return "@" + strconv.FormatInt(t.Unix(), 10)
}

func TestRouteDeprecationHeaders(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/v1/users").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header("Deprecation", deprecationValue(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))).
		Header("Sunset", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).Format(http.TimeFormat)).
		Header("Link", `<https://example.com/deprecations/v1-users>; rel="deprecation"`)
}

func TestGroupDeprecationHeaders(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/v1/legacy").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header("Deprecation", deprecationValue(time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC))).
		Header("Sunset", time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC).Format(http.TimeFormat)).
		Header("Link", `<https://example.com/deprecations/v1>; rel="deprecation"`)
}

func TestRootHasNoDeprecationHeaders(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		HeaderNotExists("Deprecation").
		HeaderNotExists("Sunset")
}
