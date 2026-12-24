package clientgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func sseDocument(schema *openapi.Schema) *openapi.Document {
	return matrixDocument(nil, openapi.Paths{"/events": {Get: &openapi.Operation{
		OperationID: "watchEvents",
		Responses: openapi.Responses{
			"200": matrixResponse(matrixContent("text/event-stream", schema)),
		},
	}}})
}

func TestGeneratedSSE(t *testing.T) {
	tests := []struct {
		name   string
		schema *openapi.Schema
		want   []string
		absent []string
	}{
		{
			name:   "json event",
			schema: matrixObject([]string{"seq"}, map[string]*openapi.Schema{"seq": {Type: openapi.Type{openapi.TypeInteger}}}),
			want:   []string{"*zhsse.Stream[WatchEventsEvent]", "zhsse.NewStream", "zhsse.JSON[WatchEventsEvent]", "zhsse.LastEventIDHeader"},
		},
		{
			name:   "string event",
			schema: matrixString(),
			want:   []string{"*zhsse.Stream[string]", "zhsse.String"},
		},
		{
			name:   "untyped stream",
			schema: nil,
			want:   []string{"*zhclient.Stream"},
			absent: []string{"zhsse."},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := Generate(sseDocument(tt.schema), Options{
				Out:     dir,
				Package: "sseapi",
				Module:  "example.com/sdk/sseapi",
			}); err != nil {
				t.Fatalf("Generate() error = %v", err)
			}
			data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled generated path
			if err != nil {
				t.Fatal(err)
			}
			source := string(data)
			for _, want := range tt.want {
				if !strings.Contains(source, want) {
					t.Fatalf("client.gen.go missing %q\n%s", want, source)
				}
			}
			for _, absent := range tt.absent {
				if strings.Contains(source, absent) {
					t.Fatalf("client.gen.go contains %q\n%s", absent, source)
				}
			}
			compileGenerated(t, dir)
			vetGenerated(t, dir)
		})
	}
}

func TestGeneratedSSEStream(t *testing.T) {
	dir := t.TempDir()
	doc := sseDocument(matrixObject([]string{"seq"}, map[string]*openapi.Schema{
		"seq": {Type: openapi.Type{openapi.TypeInteger}},
	}))
	if err := Generate(doc, Options{
		Out:     dir,
		Package: "sseapi",
		Module:  "example.com/sdk/sseapi",
	}); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	const source = `package sseapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	zhclient "go.zerohttp.dev/client/v2"
)

func TestSSEEvents(t *testing.T) {
	var mu sync.Mutex
	lastIDs := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastID := r.Header.Get("Last-Event-ID")
		mu.Lock()
		lastIDs = append(lastIDs, lastID)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Error("response writer does not support flushing")
			return
		}
		switch lastID {
		case "":
			_, _ = fmt.Fprint(w, "id: 1\nevent: tick\nretry: 1\ndata: {\"seq\":1}\n\n")
		case "1":
			_, _ = fmt.Fprint(w, "id: 2\nevent: tick\ndata: {\"seq\":2}\n\n")
		default:
			<-r.Context().Done()
			return
		}
		flusher.Flush()
	}))
	defer server.Close()

	c, err := NewClient(zhclient.WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	stream, err := c.WatchEvents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	var events []WatchEventsEvent
	var names []string
	for event, err := range stream.Events() {
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, event.Data)
		names = append(names, event.Name)
		if len(events) == 2 {
			cancel()
		}
	}
	if len(events) != 2 || events[0].Seq != 1 || events[1].Seq != 2 {
		t.Fatalf("events = %+v", events)
	}
	if names[0] != "tick" || names[1] != "tick" {
		t.Fatalf("event names = %v", names)
	}
	mu.Lock()
	got := append([]string(nil), lastIDs...)
	mu.Unlock()
	if len(got) < 2 || got[0] != "" || got[1] != "1" {
		t.Fatalf("Last-Event-ID values = %v", got)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "sse_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	testGenerated(t, dir)
}
