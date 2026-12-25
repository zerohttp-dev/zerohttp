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

func TestGenerateParameterStyles(t *testing.T) {
	filter := &openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"role", "active"},
		Properties: map[string]*openapi.Schema{
			"role":   {Type: openapi.Type{openapi.TypeString}},
			"active": {Type: openapi.Type{openapi.TypeBoolean}},
		},
	}
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Params API", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"Filter": filter,
		}},
		Paths: openapi.Paths{
			"/items": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getItems",
				Parameters: []*openapi.Parameter{
					{
						Name: "ids", In: "query", Explode: new(false),
						Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
					},
					{
						Name: "tags", In: "query", Style: "spaceDelimited", Explode: new(false),
						Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
					},
					{
						Name: "names", In: "query", Style: "pipeDelimited", Explode: new(false),
						Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
					},
					{
						Name: "filter", In: "query", Style: "deepObject",
						Schema: &openapi.Schema{Ref: "#/components/schemas/Filter"},
					},
					{
						Name: "header_filter", In: "header", Style: "simple", Explode: new(true),
						Schema: &openapi.Schema{Ref: "#/components/schemas/Filter"},
					},
					{
						Name: "extra", In: "query", AllowReserved: true,
						Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
					},
				},
				Responses: openapi.Responses{"204": {Description: "No Content"}},
			}},
		},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "paramsapi",
		Module:  "example.com/sdk/paramsapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	client := string(data)
	normalized := strings.Join(strings.Fields(client), " ")
	for _, want := range []string{
		"zhclient.JoinValues(params.Ids)",
		`zhclient.JoinValuesSep(params.Tags, " ")`,
		`zhclient.JoinValuesSep(params.Names, "|")`,
		`zhclient.DeepObject("filter", *params.Filter)`,
		`zhclient.JoinObject(*params.HeaderFilter, true, ",")`,
		"zhclient.QueryValueReserved(*params.Extra)",
		"rawQuery += \"&extra=\"",
		"RawQuery: rawQuery",
	} {
		if !strings.Contains(normalized, want) {
			t.Errorf("client is missing %q:\n%s", want, client)
		}
	}

	const source = `package paramsapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	zhclient "go.zerohttp.dev/client/v2"
)

func TestParameterStyles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if got := query.Get("ids"); got != "1,2" {
			t.Errorf("ids = %q", got)
		}
		if got := query.Get("tags"); got != "a b" {
			t.Errorf("tags = %q", got)
		}
		if got := query.Get("names"); got != "a|b" {
			t.Errorf("names = %q", got)
		}
		if got := query.Get("filter[role]"); got != "admin" {
			t.Errorf("filter[role] = %q", got)
		}
		if got := query.Get("filter[active]"); got != "true" {
			t.Errorf("filter[active] = %q", got)
		}
		if got := r.Header.Get("header_filter"); got != "active=true,role=admin" {
			t.Errorf("header_filter = %q", got)
		}
		if got := query.Get("extra"); got != "a/b:c" {
			t.Errorf("extra = %q", got)
		}
		if !strings.Contains(r.URL.RawQuery, "extra=a/b:c") {
			t.Errorf("raw query = %q", r.URL.RawQuery)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	c, err := NewClient(zhclient.WithBaseURL(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	filter := Filter{Role: "admin", Active: true}
	extra := "a/b:c"
	params := &GetItemsParams{
		Ids:          []string{"1", "2"},
		Tags:         []string{"a", "b"},
		Names:        []string{"a", "b"},
		Filter:       &filter,
		HeaderFilter: &filter,
		Extra:        &extra,
	}
	if err := c.GetItems(context.Background(), params); err != nil {
		t.Fatalf("GetItems() error = %v", err)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "params_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}

	clienttest.CompileGenerated(t, dir)
	clienttest.TestGenerated(t, dir)
}
