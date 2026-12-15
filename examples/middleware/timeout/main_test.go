package main

import (
	"net/http"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestFastResponse(t *testing.T) {
	w := zhtest.Serve(newApp(500*time.Millisecond), zhtest.NewRequest(http.MethodGet, "/fast").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "Fast response")
}

func TestSlowResponseTimesOut(t *testing.T) {
	w := zhtest.Serve(newApp(50*time.Millisecond), zhtest.NewRequest(http.MethodGet, "/slow").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusGatewayTimeout).
		IsProblemDetail().
		ProblemDetailDetail("Request timeout")
}
