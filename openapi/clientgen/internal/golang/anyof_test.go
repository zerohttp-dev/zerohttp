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

func TestGeneratedGeneralUnions(t *testing.T) {
	doc := matrixDocument(
		map[string]*openapi.Schema{
			"Value": {
				AnyOf: []*openapi.Schema{
					{Type: openapi.Type{openapi.TypeString}},
					{Type: openapi.Type{openapi.TypeInteger}},
				},
			},
			"Mixed": {
				Type: openapi.Type{openapi.TypeString, openapi.TypeInteger},
			},
		},
		openapi.Paths{
			"/value": {Get: &openapi.Operation{
				OperationID: "getValue",
				Responses: openapi.Responses{
					"200": matrixJSONResponse(&openapi.Schema{Ref: openapi.Ref("Value")}),
				},
			}},
			"/mixed": {Get: &openapi.Operation{
				OperationID: "getMixed",
				Responses: openapi.Responses{
					"200": matrixJSONResponse(&openapi.Schema{Ref: openapi.Ref("Mixed")}),
				},
			}},
		},
	)

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "unionapi",
		Module:  "example.com/sdk/unionapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	models, err := os.ReadFile(filepath.Join(dir, "models.gen.go")) //nolint:gosec // test-controlled generated path
	if err != nil {
		t.Fatal(err)
	}
	source := strings.Join(strings.Fields(string(models)), " ")
	for _, want := range []string{
		"type Value struct { Value json.RawMessage }",
		"type Mixed struct { Value json.RawMessage }",
	} {
		if !strings.Contains(source, want) {
			t.Fatalf("models.gen.go missing %q\n%s", want, source)
		}
	}
	clienttest.CompileGenerated(t, dir)
	vetGenerated(t, dir)

	const testSource = `package unionapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	zhclient "go.zerohttp.dev/client/v2"
)

func TestGeneralUnions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/value":
			_, _ = w.Write([]byte(` + "`" + `"hello"` + "`" + `))
		case "/mixed":
			_, _ = w.Write([]byte(` + "`" + `7` + "`" + `))
		default:
			t.Errorf("path = %s", r.URL.Path)
		}
	}))
	defer server.Close()

	c, err := NewClient(zhclient.WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	value, err := c.GetValue(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if string(value.Value) != ` + "`" + `"hello"` + "`" + ` {
		t.Fatalf("value = %s", value.Value)
	}
	if !json.Valid(value.Value) {
		t.Fatalf("value is not JSON: %s", value.Value)
	}
	mixed, err := c.GetMixed(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if string(mixed.Value) != "7" {
		t.Fatalf("mixed = %s", mixed.Value)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "union_test.go"), []byte(testSource), 0o600); err != nil {
		t.Fatal(err)
	}
	clienttest.TestGenerated(t, dir)
}

func TestGeneratedNullableNestedUnion(t *testing.T) {
	doc := matrixDocument(
		map[string]*openapi.Schema{
			"Holder": {
				Type:     openapi.Type{openapi.TypeObject},
				Required: []string{"value"},
				Properties: map[string]*openapi.Schema{
					"value": {AnyOf: []*openapi.Schema{
						{AnyOf: []*openapi.Schema{
							{Type: openapi.Type{openapi.TypeString}},
							{Type: openapi.Type{openapi.TypeInteger}},
						}},
						{Type: openapi.Type{openapi.TypeNull}},
					}},
				},
			},
		},
		openapi.Paths{"/holder": {Get: &openapi.Operation{
			OperationID: "getHolder",
			Responses: openapi.Responses{
				"200": matrixJSONResponse(&openapi.Schema{Ref: openapi.Ref("Holder")}),
			},
		}}},
	)
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "unionapi",
		Module:  "example.com/sdk/unionapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	models, err := os.ReadFile(filepath.Join(dir, "models.gen.go")) //nolint:gosec // test-controlled generated path
	if err != nil {
		t.Fatal(err)
	}
	source := strings.Join(strings.Fields(string(models)), " ")
	for _, want := range []string{
		"type HolderValue struct { Value json.RawMessage }",
		"Value *HolderValue",
	} {
		if !strings.Contains(source, want) {
			t.Fatalf("models.gen.go missing %q\n%s", want, source)
		}
	}
	clienttest.CompileGenerated(t, dir)
	vetGenerated(t, dir)
}
