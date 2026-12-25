package golang_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/clienttest"
)

func sseDocument(schema *openapi.Schema) *openapi.Document {
	return sseDocumentWith(schema, nil)
}

func sseDocumentWith(
	schema *openapi.Schema,
	components map[string]*openapi.Schema,
) *openapi.Document {
	return matrixDocument(components, openapi.Paths{"/events": {Get: &openapi.Operation{
		OperationID: "watchEvents",
		Responses: openapi.Responses{
			"200": matrixResponse(matrixContent("text/event-stream", schema)),
		},
	}}})
}

func TestGeneratedSSE(t *testing.T) {
	tests := []struct {
		name       string
		schema     *openapi.Schema
		components map[string]*openapi.Schema
		want       []string
		absent     []string
	}{
		{
			name:   "json event",
			schema: matrixObject([]string{"seq"}, map[string]*openapi.Schema{"seq": {Type: openapi.Type{openapi.TypeInteger}}}),
			want:   []string{"*zhsse.Stream[WatchEventsEvent]", "zhsse.NewStream", "zhsse.JSON[WatchEventsEvent]", "zhsse.LastEventIDHeader", `if lastEventID != ""`},
		},
		{
			name:   "string event",
			schema: matrixString(),
			want:   []string{"*zhsse.Stream[string]", "zhsse.String"},
		},
		{
			name:   "ref string event",
			schema: &openapi.Schema{Ref: openapi.Ref("Tick")},
			components: map[string]*openapi.Schema{
				"Tick": matrixString(),
			},
			want: []string{"*zhsse.Stream[Tick]", "zhsse.Text[Tick]"},
		},
		{
			name:   "date-time event",
			schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "date-time"},
			want:   []string{"*zhsse.Stream[time.Time]", "zhsse.Time"},
		},
		{
			name:   "ref date-time event",
			schema: &openapi.Schema{Ref: openapi.Ref("Stamped")},
			components: map[string]*openapi.Schema{
				"Stamped": {Type: openapi.Type{openapi.TypeString}, Format: "date-time"},
			},
			want: []string{"*zhsse.Stream[Stamped]", "zhsse.Time"},
		},
		{
			name:   "nullable string event",
			schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString, openapi.TypeNull}},
			want:   []string{"*zhsse.Stream[*string]", "zhsse.Ptr(zhsse.String)"},
		},
		{
			name: "union event",
			schema: &openapi.Schema{AnyOf: []*openapi.Schema{
				{Type: openapi.Type{openapi.TypeString}},
				{Type: openapi.Type{openapi.TypeInteger}},
			}},
			want: []string{"*zhsse.Stream[WatchEventsEvent]", "zhsse.JSON[WatchEventsEvent]"},
		},
		{
			name: "nullable ref string event",
			schema: &openapi.Schema{AnyOf: []*openapi.Schema{
				{Ref: openapi.Ref("Tick")},
				{Type: openapi.Type{openapi.TypeNull}},
			}},
			components: map[string]*openapi.Schema{
				"Tick": matrixString(),
			},
			want: []string{"*zhsse.Stream[*Tick]", "zhsse.Ptr(zhsse.Text[Tick])"},
		},
		{
			name: "nullable ref date-time event",
			schema: &openapi.Schema{AnyOf: []*openapi.Schema{
				{Ref: openapi.Ref("Stamped")},
				{Type: openapi.Type{openapi.TypeNull}},
			}},
			components: map[string]*openapi.Schema{
				"Stamped": {Type: openapi.Type{openapi.TypeString}, Format: "date-time"},
			},
			want: []string{"*zhsse.Stream[*Stamped]", "zhsse.Ptr(zhsse.Time)"},
		},
		{
			name: "nullable ref byte event",
			schema: &openapi.Schema{AnyOf: []*openapi.Schema{
				{Ref: openapi.Ref("Blob")},
				{Type: openapi.Type{openapi.TypeNull}},
			}},
			components: map[string]*openapi.Schema{
				"Blob": {Type: openapi.Type{openapi.TypeString}, Format: "byte"},
			},
			want: []string{"*zhsse.Stream[*Blob]", "zhsse.Ptr(zhsse.Raw[Blob])"},
		},
		{
			name:   "ref byte event",
			schema: &openapi.Schema{Ref: openapi.Ref("Blob")},
			components: map[string]*openapi.Schema{
				"Blob": {Type: openapi.Type{openapi.TypeString}, Format: "byte"},
			},
			want: []string{"*zhsse.Stream[Blob]", "zhsse.Raw[Blob]"},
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
			if err := clientgen.Generate(sseDocumentWith(tt.schema, tt.components), clientgen.Options{
				Out:     dir,
				Package: "sseapi",
				Module:  "example.com/sdk/sseapi",
			}); err != nil {
				t.Fatalf("clientgen.Generate() error = %v", err)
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
			clienttest.CompileGenerated(t, dir)
			vetGenerated(t, dir)
		})
	}
}

func TestGeneratedSSERawEvents(t *testing.T) {
	dir := t.TempDir()
	doc := sseDocumentWith(&openapi.Schema{Ref: openapi.Ref("Tick")}, map[string]*openapi.Schema{
		"Tick": matrixString(),
	})
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "sseapi",
		Module:  "example.com/sdk/sseapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	const source = `package sseapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	zhclient "go.zerohttp.dev/client/v2"
)

func TestRawEvents(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Error("response writer does not support flushing")
			return
		}
		_, _ = fmt.Fprint(w, "data: hello\n\n")
		flusher.Flush()
		<-r.Context().Done()
	}))
	defer server.Close()

	c, err := NewClient(zhclient.WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream, err := c.WatchEvents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	seen := false
	for event, err := range stream.Events() {
		if err != nil {
			t.Fatal(err)
		}
		if event.Data != Tick("hello") {
			t.Fatalf("event data = %q", event.Data)
		}
		if event.Name != "message" {
			t.Fatalf("event name = %q", event.Name)
		}
		seen = true
		cancel()
	}
	if !seen {
		t.Fatal("no events received")
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "sse_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	clienttest.TestGenerated(t, dir)
}

func TestGeneratedSSEStream(t *testing.T) {
	dir := t.TempDir()
	doc := sseDocument(matrixObject([]string{"seq"}, map[string]*openapi.Schema{
		"seq": {Type: openapi.Type{openapi.TypeInteger}},
	}))
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "sseapi",
		Module:  "example.com/sdk/sseapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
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
	clienttest.TestGenerated(t, dir)
}

func TestGeneratedSSEReconnectWithoutID(t *testing.T) {
	dir := t.TempDir()
	doc := sseDocument(matrixObject([]string{"seq"}, map[string]*openapi.Schema{
		"seq": {Type: openapi.Type{openapi.TypeInteger}},
	}))
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "sseapi",
		Module:  "example.com/sdk/sseapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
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

func TestReconnectWithoutID(t *testing.T) {
	var mu sync.Mutex
	var ids []string
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		call := calls
		if values := r.Header.Values("Last-Event-ID"); len(values) > 0 {
			ids = append(ids, values[0])
		} else {
			ids = append(ids, "absent")
		}
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Error("response writer does not support flushing")
			return
		}
		if call == 1 {
			_, _ = fmt.Fprint(w, ": keepalive\nretry: 1\n\n")
			flusher.Flush()
			return
		}
		_, _ = fmt.Fprint(w, "data: {\"seq\":1}\n\n")
		flusher.Flush()
		<-r.Context().Done()
	}))
	defer server.Close()

	c, err := NewClient(zhclient.WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream, err := c.WatchEvents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	seen := false
	for event, err := range stream.Events() {
		if err != nil {
			t.Fatal(err)
		}
		if event.Data.Seq != 1 {
			t.Fatalf("event data = %+v", event.Data)
		}
		seen = true
		cancel()
	}
	if !seen {
		t.Fatal("no events received")
	}
	mu.Lock()
	got := append([]string(nil), ids...)
	mu.Unlock()
	if len(got) < 2 || got[0] != "absent" || got[1] != "absent" {
		t.Fatalf("Last-Event-ID values = %v", got)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "sse_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	clienttest.TestGenerated(t, dir)
}
