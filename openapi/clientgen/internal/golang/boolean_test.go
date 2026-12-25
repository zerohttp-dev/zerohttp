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

func booleanSchema(value bool) *openapi.Schema {
	return &openapi.Schema{Boolean: &value}
}

func TestGeneratedBooleanSchemas(t *testing.T) {
	doc := matrixDocument(
		map[string]*openapi.Schema{
			"Thing": {
				Type: openapi.Type{openapi.TypeObject},
				Required: []string{
					"closed", "extra", "items", "anything", "metadata",
				},
				Properties: map[string]*openapi.Schema{
					"closed":   {Ref: openapi.Ref("Closed")},
					"extra":    {Ref: openapi.Ref("Extra")},
					"items":    {Type: openapi.Type{openapi.TypeArray}, Items: booleanSchema(true)},
					"anything": {Ref: openapi.Ref("Anything")},
					"metadata": {Ref: openapi.Ref("Metadata")},
				},
			},
			"Closed": {
				Type:     openapi.Type{openapi.TypeObject},
				Required: []string{"id"},
				Properties: map[string]*openapi.Schema{
					"id": matrixString(),
				},
				AdditionalProperties: booleanSchema(false),
			},
			"Extra": {
				Type:     openapi.Type{openapi.TypeObject},
				Required: []string{"id"},
				Properties: map[string]*openapi.Schema{
					"id": matrixString(),
				},
				AdditionalProperties: booleanSchema(true),
			},
			"Anything": booleanSchema(true),
			"Metadata": {
				Type:                 openapi.Type{openapi.TypeObject},
				AdditionalProperties: booleanSchema(true),
			},
		},
		openapi.Paths{"/thing": {Get: &openapi.Operation{
			OperationID: "getThing",
			Responses: openapi.Responses{
				"200": matrixJSONResponse(&openapi.Schema{Ref: openapi.Ref("Thing")}),
			},
		}}},
	)

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "boolapi",
		Module:  "example.com/sdk/boolapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	models, err := os.ReadFile(filepath.Join(dir, "models.gen.go")) //nolint:gosec // test-controlled generated path
	if err != nil {
		t.Fatal(err)
	}
	source := strings.Join(strings.Fields(string(models)), " ")
	for _, want := range []string{
		"type Anything = json.RawMessage",
		"type Metadata map[string]json.RawMessage",
		"type Closed struct { ID string `json:\"id\"` }",
		"Items []json.RawMessage",
		"Anything Anything",
		"AdditionalProperties map[string]json.RawMessage",
	} {
		if !strings.Contains(source, want) {
			t.Fatalf("models.gen.go missing %q\n%s", want, source)
		}
	}
	clienttest.CompileGenerated(t, dir)
	vetGenerated(t, dir)

	const testSource = `package boolapi

import (
	"encoding/json"
	"testing"
)

func TestBooleanSchemas(t *testing.T) {
	thing := Thing{
		Closed:   Closed{ID: "c"},
		Extra:    Extra{ID: "e", AdditionalProperties: map[string]json.RawMessage{"n": json.RawMessage("7")}},
		Items:    []json.RawMessage{json.RawMessage("\"x\""), json.RawMessage("1")},
		Anything: json.RawMessage("{\"free\":true}"),
		Metadata: Metadata{"k": json.RawMessage("\"v\"")},
	}
	data, err := json.Marshal(thing)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Thing
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Closed.ID != "c" || decoded.Extra.ID != "e" || len(decoded.Items) != 2 {
		t.Fatalf("decoded = %+v", decoded)
	}
	if string(decoded.Extra.AdditionalProperties["n"]) != "7" {
		t.Fatalf("extra properties = %+v", decoded.Extra.AdditionalProperties)
	}
	if string(decoded.Metadata["k"]) != "\"v\"" {
		t.Fatalf("metadata = %+v", decoded.Metadata)
	}
	if string(decoded.Anything) != "{\"free\":true}" {
		t.Fatalf("anything = %s", decoded.Anything)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "boolean_test.go"), []byte(testSource), 0o600); err != nil {
		t.Fatal(err)
	}
	clienttest.TestGenerated(t, dir)
}

func TestGeneratedFalseSchema(t *testing.T) {
	doc := matrixDocument(
		map[string]*openapi.Schema{"Never": booleanSchema(false)},
		openapi.Paths{"/never": {Get: &openapi.Operation{
			OperationID: "getNever",
			Responses: openapi.Responses{
				"200": matrixJSONResponse(&openapi.Schema{Ref: openapi.Ref("Never")}),
			},
		}}},
	)
	err := clientgen.Generate(doc, clientgen.Options{
		Out:     t.TempDir(),
		Package: "boolapi",
		Module:  "example.com/sdk/boolapi",
	})
	if err == nil || !strings.Contains(err.Error(), "false schemas are not supported") {
		t.Fatalf("clientgen.Generate() = %v", err)
	}
}

func TestGeneratedAllOfBooleanSchemas(t *testing.T) {
	closed := func(required string) *openapi.Schema {
		return &openapi.Schema{
			Type:     openapi.Type{openapi.TypeObject},
			Required: []string{required},
			Properties: map[string]*openapi.Schema{
				required: matrixString(),
			},
			AdditionalProperties: booleanSchema(false),
		}
	}
	doc := matrixDocument(
		map[string]*openapi.Schema{
			"Combined": {
				AllOf: []*openapi.Schema{closed("a"), closed("b")},
			},
			"Open": {
				AllOf: []*openapi.Schema{booleanSchema(true)},
			},
			"ClosedMixed": {
				AllOf: []*openapi.Schema{
					closed("a"),
					{
						Type:                 openapi.Type{openapi.TypeObject},
						AdditionalProperties: booleanSchema(true),
					},
				},
			},
			"ClosedEmpty": {
				Type:                 openapi.Type{openapi.TypeObject},
				AdditionalProperties: booleanSchema(false),
			},
		},
		openapi.Paths{
			"/combined": {Get: &openapi.Operation{
				OperationID: "getCombined",
				Responses: openapi.Responses{
					"200": matrixJSONResponse(&openapi.Schema{Ref: openapi.Ref("Combined")}),
				},
			}},
			"/open": {Get: &openapi.Operation{
				OperationID: "getOpen",
				Responses: openapi.Responses{
					"200": matrixJSONResponse(&openapi.Schema{Ref: openapi.Ref("Open")}),
				},
			}},
			"/closed-mixed": {Get: &openapi.Operation{
				OperationID: "getClosedMixed",
				Responses: openapi.Responses{
					"200": matrixJSONResponse(&openapi.Schema{Ref: openapi.Ref("ClosedMixed")}),
				},
			}},
			"/closed-empty": {Get: &openapi.Operation{
				OperationID: "getClosedEmpty",
				Responses: openapi.Responses{
					"200": matrixJSONResponse(&openapi.Schema{Ref: openapi.Ref("ClosedEmpty")}),
				},
			}},
		},
	)
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "boolapi",
		Module:  "example.com/sdk/boolapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	models, err := os.ReadFile(filepath.Join(dir, "models.gen.go")) //nolint:gosec // test-controlled generated path
	if err != nil {
		t.Fatal(err)
	}
	source := strings.Join(strings.Fields(string(models)), " ")
	for _, want := range []string{
		"type Combined struct { A string `json:\"a\"` B string `json:\"b\"` }",
		"type Open = json.RawMessage",
		"type ClosedMixed struct { A string `json:\"a\"` }",
		"type ClosedEmpty struct { }",
	} {
		if !strings.Contains(source, want) {
			t.Fatalf("models.gen.go missing %q\n%s", want, source)
		}
	}
	if strings.Contains(source, "AdditionalProperties") {
		t.Fatalf("closed allOf gained additional properties\n%s", source)
	}
	clienttest.CompileGenerated(t, dir)
	vetGenerated(t, dir)
}

func TestGeneratedAllOfFalseSchema(t *testing.T) {
	doc := matrixDocument(
		map[string]*openapi.Schema{
			"Never": {
				AllOf: []*openapi.Schema{
					{Type: openapi.Type{openapi.TypeString}},
					booleanSchema(false),
				},
			},
		},
		openapi.Paths{"/never": {Get: &openapi.Operation{
			OperationID: "getNever",
			Responses: openapi.Responses{
				"200": matrixJSONResponse(&openapi.Schema{Ref: openapi.Ref("Never")}),
			},
		}}},
	)
	err := clientgen.Generate(doc, clientgen.Options{
		Out:     t.TempDir(),
		Package: "boolapi",
		Module:  "example.com/sdk/boolapi",
	})
	if err == nil || !strings.Contains(err.Error(), "false schemas are not supported") {
		t.Fatalf("clientgen.Generate() = %v", err)
	}
}
