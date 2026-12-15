package main

import (
	"bytes"
	"log"
	"net/http"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestSuccessfulRequestLogsSpan(t *testing.T) {
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)

	w := zhtest.Serve(newApp(&SimpleTracer{}), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "Hello!")

	if !strings.Contains(logs.String(), "[TRACE]") {
		t.Fatalf("expected trace log, got %q", logs.String())
	}
}

func TestErrorRoute(t *testing.T) {
	w := zhtest.Serve(newApp(&SimpleTracer{}), zhtest.NewRequest(http.MethodGet, "/error").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusInternalServerError).
		JSONPathEqual("error", "Something went wrong")
}
