package golang_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/openapi"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/clienttest"
)

type idempotencyTestItem struct {
	ID string `json:"id"`
}

func TestGeneratedIdempotency(t *testing.T) {
	router := zh.NewRouter()
	router.POST("/items", openapi.Handler[openapi.NoBody, idempotencyTestItem](
		openapi.Endpoint{OperationID: "createItem", Idempotent: true, Status: http.StatusCreated},
		func(w http.ResponseWriter, r *http.Request, req *openapi.NoBody) (*idempotencyTestItem, error) {
			return &idempotencyTestItem{}, nil
		},
	))
	doc, err := openapi.Collect(router, openapi.Config{
		Info: openapi.Info{Title: "Idempotent API", Version: "1.0.0"},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "idempotentapi",
		Module:  "example.com/sdk/idempotentapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	source, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled generated path
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`header.Set("Idempotency-Key", zhclient.NewIdempotencyKey())`} {
		if !strings.Contains(string(source), want) {
			t.Fatalf("client.gen.go missing %q\n%s", want, source)
		}
	}

	const testSource = `package idempotentapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	zhclient "go.zerohttp.dev/client/v2"
)

func TestIdempotencyKey(t *testing.T) {
	var mu sync.Mutex
	var keys []string
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		attempts++
		attempt := attempts
		mu.Unlock()
		if attempt == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("X-Idempotency-Replay", "true")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(` + "`" + `{"id":"1"}` + "`" + `))
	}))
	defer server.Close()

	c, err := NewClient(
		zhclient.WithBaseURL(server.URL),
		zhclient.WithRetry(zhclient.RetryConfig{
			MaxAttempts: 2,
			BaseDelay:   time.Millisecond,
			Statuses:    []int{http.StatusServiceUnavailable},
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	result, err := c.CreateItem(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !result.XIdempotencyReplay || result.Status201 == nil {
		t.Fatalf("result = %+v", result)
	}
	if _, err := c.CreateItem(ctx, nil); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	got := append([]string(nil), keys...)
	mu.Unlock()
	if len(got) != 3 {
		t.Fatalf("requests = %d", len(got))
	}
	if got[0] == "" || got[0] != got[1] {
		t.Fatalf("retry keys = %q", got[:2])
	}
	if got[2] == got[1] {
		t.Fatalf("second call reused key %q", got[2])
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "idempotency_test.go"), []byte(testSource), 0o600); err != nil {
		t.Fatal(err)
	}
	clienttest.CompileGenerated(t, dir)
	vetGenerated(t, dir)
	clienttest.TestGenerated(t, dir)
}
