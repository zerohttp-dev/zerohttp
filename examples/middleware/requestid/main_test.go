package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestGeneratesRequestID(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	requestID := w.Header().Get(httpx.HeaderXRequestId)
	if requestID == "" {
		t.Fatal("expected X-Request-Id response header")
	}
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("request_id", requestID)
}

func TestHonorsIncomingRequestID(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").
		WithHeader(httpx.HeaderXRequestId, "client-request-123").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header(httpx.HeaderXRequestId, "client-request-123").
		JSONPathEqual("request_id", "client-request-123")
}

func TestHeaderMatchesContext(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/headers").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		HeaderExists(httpx.HeaderXRequestId).
		JSONPathEqual("request_id", w.Header().Get(httpx.HeaderXRequestId))
}

func TestCustomGenerator(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/custom").Build())
	zhtest.AssertWith(t, w).IsSuccess()

	var body struct {
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !strings.HasPrefix(body.RequestID, "custom-") {
		t.Fatalf("expected custom request ID, got %q", body.RequestID)
	}
	if got := w.Header().Get("X-Custom-Request-Id"); got != body.RequestID {
		t.Fatalf("expected header %q to match body %q", got, body.RequestID)
	}
}
