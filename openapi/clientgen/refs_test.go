package clientgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func TestResolveParameter(t *testing.T) {
	components := map[string]*openapi.Parameter{
		"Limit": {Name: "limit", In: "query", Schema: matrixString()},
		"Alias": {Ref: "#/components/parameters/Limit"},
		"Cycle": {Ref: "#/components/parameters/Cycle"},
	}
	target, err := resolveParameter(components, &openapi.Parameter{
		Ref: "#/components/parameters/Alias",
	})
	if err != nil {
		t.Fatalf("resolveParameter() error = %v", err)
	}
	if target.Name != "limit" || target.In != "query" {
		t.Fatalf("resolveParameter() = %+v", target)
	}
	for _, tt := range []struct {
		ref  string
		want string
	}{
		{ref: "#/components/parameters/Cycle", want: "cyclic parameter reference"},
		{ref: "other.yaml#/components/parameters/Limit", want: "unsupported parameter reference"},
		{ref: "#/components/parameters/Missing", want: `parameter component "Missing" is missing`},
	} {
		_, err := resolveParameter(components, &openapi.Parameter{Ref: tt.ref})
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Fatalf("resolveParameter(%q) = %v, want %q", tt.ref, err, tt.want)
		}
	}
}

func TestResolveRequestBodyAndHeader(t *testing.T) {
	bodies := map[string]*openapi.RequestBody{
		"Create": {Content: matrixJSON(matrixString())},
	}
	body, err := resolveRequestBody(bodies, &openapi.RequestBody{
		Ref: "#/components/requestBodies/Create",
	})
	if err != nil || body.Content == nil {
		t.Fatalf("resolveRequestBody() = %+v, %v", body, err)
	}

	headers := map[string]*openapi.Header{
		"Rate":  {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}},
		"Alias": {Ref: "#/components/headers/Rate"},
	}
	header, err := resolveHeader(headers, &openapi.Header{
		Ref: "#/components/headers/Alias",
	})
	if err != nil || header.Schema == nil {
		t.Fatalf("resolveHeader() = %+v, %v", header, err)
	}
	if _, err := resolveHeader(headers, &openapi.Header{
		Ref: "#/components/headers/Missing",
	}); err == nil {
		t.Fatal("resolveHeader(missing) error = nil")
	}
}

func TestGeneratedComponentRefs(t *testing.T) {
	item := matrixObject([]string{"id"}, map[string]*openapi.Schema{"id": matrixString()})
	create := matrixObject([]string{"name"}, map[string]*openapi.Schema{"name": matrixString()})
	doc := matrixDocument(
		map[string]*openapi.Schema{
			"Item":   item,
			"Create": create,
		},
		openapi.Paths{"/items/{id}": &openapi.PathItem{
			Parameters: []*openapi.Parameter{
				{Ref: "#/components/parameters/ItemID"},
			},
			Get: &openapi.Operation{
				OperationID: "getItem",
				Parameters: []*openapi.Parameter{
					{Ref: "#/components/parameters/LimitAlias"},
				},
				Responses: openapi.Responses{
					"200": {
						Description: "Item",
						Headers: map[string]*openapi.Header{
							"X-Rate": {Ref: "#/components/headers/RateAlias"},
						},
						Content: matrixJSON(&openapi.Schema{Ref: openapi.Ref("Item")}),
					},
				},
			},
			Post: &openapi.Operation{
				OperationID: "createItem",
				RequestBody: &openapi.RequestBody{Ref: "#/components/requestBodies/Create"},
				Responses: openapi.Responses{
					"201": matrixJSONResponse(&openapi.Schema{Ref: openapi.Ref("Item")}),
				},
			},
		}},
	)
	doc.Components.Parameters = map[string]*openapi.Parameter{
		"ItemID": {
			Name:     "id",
			In:       "path",
			Required: true,
			Schema:   matrixString(),
		},
		"Limit": {
			Name:   "limit",
			In:     "query",
			Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}},
		},
		"LimitAlias": {Ref: "#/components/parameters/Limit"},
	}
	doc.Components.RequestBodies = map[string]*openapi.RequestBody{
		"Create": {
			Required: true,
			Content:  matrixJSON(&openapi.Schema{Ref: openapi.Ref("Create")}),
		},
	}
	doc.Components.Headers = map[string]*openapi.Header{
		"Rate":      {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}},
		"RateAlias": {Ref: "#/components/headers/Rate"},
	}

	dir := t.TempDir()
	if err := Generate(doc, Options{
		Out:     dir,
		Package: "refapi",
		Module:  "example.com/sdk/refapi",
	}); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled generated path
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	for _, want := range []string{
		`query.Set("limit"`,
		`req.JSON = body`,
	} {
		if !strings.Contains(source, want) {
			t.Fatalf("client.gen.go missing %q\n%s", want, source)
		}
	}
	compileGenerated(t, dir)
	vetGenerated(t, dir)

	const testSource = `package refapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	zhclient "go.zerohttp.dev/client/v2"
)

func ptr[T any](v T) *T { return &v }

func TestComponentRefs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			if r.URL.Path != "/items/42" || r.URL.Query().Get("limit") != "5" {
				t.Errorf("request = %s?%s", r.URL.Path, r.URL.RawQuery)
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Rate", "7")
			_, _ = w.Write([]byte(` + "`" + `{"id":"42"}` + "`" + `))
		case http.MethodPost:
			var body Create
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body.Name != "new" {
				t.Errorf("body = %+v", body)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(` + "`" + `{"id":"1"}` + "`" + `))
		default:
			t.Errorf("method = %s", r.Method)
		}
	}))
	defer server.Close()

	c, err := NewClient(zhclient.WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	result, err := c.GetItem(ctx, "42", &GetItemParams{Limit: ptr(int64(5))})
	if err != nil {
		t.Fatal(err)
	}
	if result.XRate != 7 || result.Status200 == nil || result.Status200.ID != "42" {
		t.Fatalf("result = %+v", result)
	}
	created, err := c.CreateItem(ctx, "42", &Create{Name: "new"})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "1" {
		t.Fatalf("created = %+v", created)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "refs_test.go"), []byte(testSource), 0o600); err != nil {
		t.Fatal(err)
	}
	testGenerated(t, dir)
}
