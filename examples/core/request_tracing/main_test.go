package main

import (
	"encoding/json"
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestTraceEndpoint(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/trace").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "Request traced successfully")

	requestID := w.Header().Get("X-Request-ID")
	if requestID == "" {
		t.Fatal("missing X-Request-ID response header")
	}
	zhtest.AssertWith(t, w).JSONPathEqual("request_id", requestID)
}

func TestTraceEndpointUsesIncomingRequestID(t *testing.T) {
	req := zhtest.NewRequest(http.MethodGet, "/trace").
		WithHeader("X-Request-ID", "test-id-123").
		Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("request_id", "test-id-123")

	if got := w.Header().Get("X-Request-ID"); got != "test-id-123" {
		t.Fatalf("expected echoed request ID, got %q", got)
	}
}

func TestChainEndpoint(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/chain").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("chain", "complete")

	var response struct {
		RequestID    string `json:"request_id"`
		DownstreamID string `json:"downstream_id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.DownstreamID != response.RequestID+"-downstream" {
		t.Fatalf("downstream ID %q does not extend request ID %q", response.DownstreamID, response.RequestID)
	}
}
