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

type conditionalTestItem struct {
	ID string `json:"id" validate:"required"`
}

func TestGeneratedConditionalRequest(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/items", openapi.Handler[openapi.NoBody, conditionalTestItem](
		openapi.Endpoint{OperationID: "getItem", Conditional: true},
		func(w http.ResponseWriter, r *http.Request, req *openapi.NoBody) (*conditionalTestItem, error) {
			return &conditionalTestItem{}, nil
		},
	))
	doc, err := openapi.Collect(router, openapi.Config{
		Info: openapi.Info{Title: "Conditional API", Version: "1.0.0"},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "conditionalapi",
		Module:  "example.com/sdk/conditionalapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	const source = `package conditionalapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	zhclient "go.zerohttp.dev/client/v2"
)

func TestConditional(t *testing.T) {
	const etag = ` + "`" + `"v1"` + "`" + `
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", etag)
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(` + "`" + `{"id":"1"}` + "`" + `))
	}))
	defer server.Close()

	c, err := NewClient(zhclient.WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	first, err := c.GetItem(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.NotModified || first.ETag != etag || first.Status200 == nil || first.Status200.ID != "1" {
		t.Fatalf("first result = %+v", first)
	}

	second, err := c.GetItem(ctx, &GetItemParams{IfNoneMatch: &first.ETag})
	if err != nil {
		t.Fatal(err)
	}
	if !second.NotModified || second.ETag != etag || second.Status200 != nil {
		t.Fatalf("second result = %+v", second)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "conditional_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	clienttest.CompileGenerated(t, dir)
	vetGenerated(t, dir)
	clienttest.TestGenerated(t, dir)
}

func TestGeneratedDocumented304(t *testing.T) {
	item := matrixObject([]string{"id"}, map[string]*openapi.Schema{"id": matrixString()})
	doc := matrixDocument(nil, openapi.Paths{"/items": {
		Get: &openapi.Operation{
			OperationID: "getItem",
			Parameters: []*openapi.Parameter{{
				Name:   "If-None-Match",
				In:     "header",
				Schema: matrixString(),
			}},
			Responses: openapi.Responses{
				"200": matrixJSONResponse(item),
				"304": {
					Description: "Not modified",
					Headers: map[string]*openapi.Header{
						"ETag": {Description: "Entity tag", Schema: matrixString()},
					},
					Content: matrixJSON(item),
				},
			},
		},
	}})

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "conditionalapi",
		Module:  "example.com/sdk/conditionalapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	const source = `package conditionalapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	zhclient "go.zerohttp.dev/client/v2"
)

func TestDocumented304(t *testing.T) {
	const etag = ` + "`" + `"v1"` + "`" + `
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", etag)
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(` + "`" + `{"id":"1"}` + "`" + `))
	}))
	defer server.Close()

	c, err := NewClient(zhclient.WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	first, err := c.GetItem(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := c.GetItem(ctx, &GetItemParams{IfNoneMatch: &first.ETag})
	if err != nil {
		t.Fatal(err)
	}
	if !second.NotModified || second.Status200 != nil || second.ETag != etag {
		t.Fatalf("second result = %+v", second)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "conditional_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	clienttest.CompileGenerated(t, dir)
	vetGenerated(t, dir)
	clienttest.TestGenerated(t, dir)
}
