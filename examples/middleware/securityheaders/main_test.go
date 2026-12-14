package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestDefaultSecurityHeaders(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header(httpx.HeaderXFrameOptions, "DENY").
		Header(httpx.HeaderXContentTypeOptions, "nosniff").
		Header(httpx.HeaderReferrerPolicy, "no-referrer").
		HeaderContains(httpx.HeaderContentSecurityPolicy, "default-src 'none'").
		HeaderContains(httpx.HeaderContentSecurityPolicy, "frame-ancestors 'none'").
		HeaderExists(httpx.HeaderPermissionsPolicy).
		HeaderNotExists(httpx.HeaderStrictTransportSecurity)
}

func TestRouteSpecificCSP(t *testing.T) {
	const policy = "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline';"
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/docs").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header(httpx.HeaderContentSecurityPolicy, policy)
}
