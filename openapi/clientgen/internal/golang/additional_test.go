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

func TestGenerateAdditionalProperties(t *testing.T) {
	envelope := &openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"id"},
		Properties: map[string]*openapi.Schema{
			"id": {Type: openapi.Type{openapi.TypeString}},
		},
		AdditionalProperties: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
	}
	freeForm := &openapi.Schema{
		Type: openapi.Type{openapi.TypeObject},
		Properties: map[string]*openapi.Schema{
			"name": {Type: openapi.Type{openapi.TypeString}},
		},
		AdditionalProperties: &openapi.Schema{},
	}
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Additional API", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"Envelope": envelope,
			"FreeForm": freeForm,
		}},
		Paths: openapi.Paths{
			"/envelope": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getEnvelope",
				Responses: openapi.Responses{
					"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/Envelope"}),
				},
			}},
			"/free-form": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getFreeForm",
				Responses: openapi.Responses{
					"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/FreeForm"}),
				},
			}},
		},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "additionalapi",
		Module:  "example.com/sdk/additionalapi",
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
		"AdditionalProperties map[string]string `json:\"-\"`",
		"AdditionalProperties map[string]json.RawMessage `json:\"-\"`",
		"func (m Envelope) MarshalJSON()",
		"func (m *Envelope) UnmarshalJSON(data []byte) error",
		"strings.EqualFold(name, \"id\")",
	} {
		if !strings.Contains(normalized, want) {
			t.Errorf("models are missing %q:\n%s", want, models)
		}
	}

	const source = `package additionalapi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAdditionalProperties(t *testing.T) {
	var envelope Envelope
	input := []byte(` + "`" + `{"ID":"x","EXTRA":"y","other":"z"}` + "`" + `)
	if err := json.Unmarshal(input, &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.ID != "x" {
		t.Fatalf("ID = %q", envelope.ID)
	}
	if envelope.AdditionalProperties["EXTRA"] != "y" || envelope.AdditionalProperties["other"] != "z" {
		t.Fatalf("additional = %+v", envelope.AdditionalProperties)
	}
	if _, exists := envelope.AdditionalProperties["ID"]; exists {
		t.Fatalf("known property leaked into additional: %+v", envelope.AdditionalProperties)
	}

	data, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), ` + "`" + `"EXTRA":"y"` + "`" + `) || !strings.Contains(string(data), ` + "`" + `"id":"x"` + "`" + `) {
		t.Fatalf("Marshal() = %s", data)
	}

	envelope.AdditionalProperties["id"] = "duplicate"
	if _, err := json.Marshal(envelope); err == nil {
		t.Fatal("Marshal() accepted an additional property that conflicts with a known field")
	}

	var freeForm FreeForm
	if err := json.Unmarshal([]byte(` + "`" + `{"name":"n","count":1}` + "`" + `), &freeForm); err != nil {
		t.Fatal(err)
	}
	if string(freeForm.AdditionalProperties["count"]) != "1" {
		t.Fatalf("free-form additional = %+v", freeForm.AdditionalProperties)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "additional_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}

	clienttest.CompileGenerated(t, dir)
	clienttest.TestGenerated(t, dir)
}
