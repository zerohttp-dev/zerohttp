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

func nullableRef(name string) *openapi.Schema {
	return &openapi.Schema{AnyOf: []*openapi.Schema{
		{Ref: "#/components/schemas/" + name},
		{Type: openapi.Type{openapi.TypeNull}},
	}}
}

func TestGenerateOptionalRecursiveFields(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Recursive API", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"Node": {
				Type: openapi.Type{openapi.TypeObject},
				Properties: map[string]*openapi.Schema{
					"parent": nullableRef("Node"),
				},
			},
			"A": {
				Type: openapi.Type{openapi.TypeObject},
				Properties: map[string]*openapi.Schema{
					"b": nullableRef("B"),
				},
			},
			"B": {
				Type: openapi.Type{openapi.TypeObject},
				Properties: map[string]*openapi.Schema{
					"a": nullableRef("A"),
				},
			},
		}},
		Paths: openapi.Paths{
			"/nodes": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getNode",
				Responses:   openapi.Responses{"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/Node"})},
			}},
			"/pairs": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getPair",
				Responses:   openapi.Responses{"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/A"})},
			}},
		},
	}
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "recursiveapi",
		Module:  "example.com/sdk/recursiveapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "models.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	models := string(data)
	normalized := strings.Join(strings.Fields(models), " ")
	for _, want := range []string{
		"Parent zhclient.Optional[*Node]",
		"B zhclient.Optional[B]",
		"A zhclient.Optional[*A]",
	} {
		if !strings.Contains(normalized, want) {
			t.Errorf("models are missing %q:\n%s", want, models)
		}
	}

	const source = `package recursiveapi

import (
	"encoding/json"
	"testing"
)

func TestRecursiveOptional(t *testing.T) {
	var node Node
	if err := json.Unmarshal([]byte(` + "`" + `{"parent":{"parent":null}}` + "`" + `), &node); err != nil {
		t.Fatal(err)
	}
	parent, ok := node.Parent.Get()
	if !ok || parent == nil {
		t.Fatalf("parent = %v, %v", parent, ok)
	}
	if !parent.Parent.IsSet() || !parent.Parent.IsNull() {
		t.Fatalf("grandparent = %+v", parent.Parent)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "recursive_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	clienttest.CompileGenerated(t, dir)
	clienttest.TestGenerated(t, dir)
}
