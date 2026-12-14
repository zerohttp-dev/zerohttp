package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestHealthyRoute(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/healthy").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("status", "ok")
}

func TestPanicsRecovered(t *testing.T) {
	paths := []string{"/panic/nil", "/panic/explicit", "/panic/error"}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, path).Build())
			zhtest.AssertWith(t, w).
				Status(http.StatusInternalServerError).
				IsProblemDetail().
				ProblemDetailDetail("Internal server error")
		})
	}
}
