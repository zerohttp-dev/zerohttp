package golang_test

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/openapi"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/clienttest"
)

type rateLimitTestItem struct {
	ID string `json:"id"`
}

func TestGeneratedRateLimitInfo(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/items", openapi.Handler[openapi.NoBody, rateLimitTestItem](
		openapi.Endpoint{OperationID: "getItem", RateLimited: true},
		func(w http.ResponseWriter, r *http.Request, req *openapi.NoBody) (*rateLimitTestItem, error) {
			return &rateLimitTestItem{}, nil
		},
	))
	doc, err := openapi.Collect(router, openapi.Config{
		Info: openapi.Info{Title: "Rate Limit API", Version: "1.0.0"},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "ratelimitapi",
		Module:  "example.com/sdk/ratelimitapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	const source = `package ratelimitapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	zhclient "go.zerohttp.dev/client/v2"
)

func TestRateLimitInfo(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("RateLimit-Policy", ` + "`" + `"default";q=100;w=60` + "`" + `)
		w.Header().Set("RateLimit", ` + "`" + `"default";a=42;w=60` + "`" + `)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(` + "`" + `{"id":"1"}` + "`" + `))
	}))
	defer server.Close()

	c, err := NewClient(zhclient.WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	result, err := c.GetItem(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	info, ok := result.RateLimitInfo()
	if !ok {
		t.Fatal("RateLimitInfo() ok = false")
	}
	if info.Policy != "default" || info.Limit != 100 || info.Remaining != 42 || info.Window != time.Minute {
		t.Fatalf("RateLimitInfo() = %+v", info)
	}
}

func TestRateLimitInfoOnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("RateLimit-Policy", ` + "`" + `"default";q=100;w=60` + "`" + `)
		w.Header().Set("RateLimit", ` + "`" + `"default";a=0;w=60` + "`" + `)
		w.Header().Set("Retry-After", "5")
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(` + "`" + `{"type":"about:blank","title":"Too Many Requests","status":429}` + "`" + `))
	}))
	defer server.Close()

	c, err := NewClient(zhclient.WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.GetItem(context.Background())
	var apiErr *GetItemError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %v, want *GetItemError", err)
	}
	info, ok := apiErr.RateLimitInfo()
	if !ok || info.Policy != "default" || info.Remaining != 0 || info.RetryAfter != 5*time.Second {
		t.Fatalf("RateLimitInfo() = %+v, %v", info, ok)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "ratelimit_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	clienttest.CompileGenerated(t, dir)
	vetGenerated(t, dir)
	clienttest.TestGenerated(t, dir)
}
