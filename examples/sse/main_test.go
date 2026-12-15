package main

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestIndexPage(t *testing.T) {
	app, _, _ := newApp()
	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains("SSE Example")
}

func TestNotifyStoresEvent(t *testing.T) {
	app, _, _ := newApp()
	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodPost, "/notify?msg=hello").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Body("Notification stored")
}

func TestBroadcastWithoutClients(t *testing.T) {
	app, _, _ := newApp()
	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodPost, "/broadcast?msg=hello").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Body("Broadcast sent to 0 clients")
}

func TestNotificationStream(t *testing.T) {
	app, _, _ := newApp()
	server := httptest.NewServer(app)
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/notifications", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unexpected status %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("unexpected content type %q", ct)
	}

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		if strings.Contains(scanner.Text(), "Connected!") {
			return
		}
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		t.Fatalf("read stream: %v", err)
	}
	t.Fatal("did not receive the connected event")
}
