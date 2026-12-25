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

type preferTestItem struct {
	ID string `json:"id"`
}

func TestGeneratedPrefer(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/items", openapi.Handler[openapi.NoBody, preferTestItem](
		openapi.Endpoint{OperationID: "getItem", Prefer: true},
		func(w http.ResponseWriter, r *http.Request, req *openapi.NoBody) (*preferTestItem, error) {
			return &preferTestItem{}, nil
		},
	))
	doc, err := openapi.Collect(router, openapi.Config{
		Info: openapi.Info{Title: "Prefer API", Version: "1.0.0"},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "preferapi",
		Module:  "example.com/sdk/preferapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	const source = `package preferapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	zhclient "go.zerohttp.dev/client/v2"
	zhprefer "go.zerohttp.dev/client/v2/prefer"
)

func TestPrefer(t *testing.T) {
	preference, err := zhprefer.Preferences{
		RespondAsync: true,
		HasWait:      true,
		Wait:         10 * time.Second,
	}.Header()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Prefer") != preference {
			t.Errorf("Prefer = %q, want %q", r.Header.Get("Prefer"), preference)
		}
		w.Header().Set("Preference-Applied", "respond-async, wait=10")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(` + "`" + `{"id":"1"}` + "`" + `))
	}))
	defer server.Close()

	c, err := NewClient(zhclient.WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	result, err := c.GetItem(context.Background(), &GetItemParams{Prefer: &preference})
	if err != nil {
		t.Fatal(err)
	}
	if result.PreferenceApplied != "respond-async, wait=10" {
		t.Fatalf("Preference-Applied = %q", result.PreferenceApplied)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "prefer_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	clienttest.CompileGenerated(t, dir)
	vetGenerated(t, dir)
	clienttest.TestGenerated(t, dir)
}
