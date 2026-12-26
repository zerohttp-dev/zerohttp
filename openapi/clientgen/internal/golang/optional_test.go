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

func TestGenerateOptionalFields(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Optional API", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"Tags": {
				Type:  openapi.Type{openapi.TypeArray},
				Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
			},
			"Item": {
				Type:     openapi.Type{openapi.TypeObject},
				Required: []string{"requiredValue", "requiredNull"},
				Properties: map[string]*openapi.Schema{
					"requiredValue": {Type: openapi.Type{openapi.TypeString}},
					"requiredNull": {
						Type: openapi.Type{openapi.TypeString, openapi.TypeNull},
					},
					"optionalValue": {Type: openapi.Type{openapi.TypeString}},
					"optionalNull": {
						Type: openapi.Type{openapi.TypeString, openapi.TypeNull},
					},
					"optionalArray": {
						Type: openapi.Type{openapi.TypeArray, openapi.TypeNull},
						Items: &openapi.Schema{
							Type: openapi.Type{openapi.TypeString},
						},
					},
					"optionalTags": {
						Type:  openapi.Type{openapi.TypeArray},
						Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
					},
					"optionalMeta": {
						Type:                 openapi.Type{openapi.TypeObject},
						AdditionalProperties: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
					},
					"optionalRefTags": {Ref: "#/components/schemas/Tags"},
					"optionalAllOfNull": {AllOf: []*openapi.Schema{{
						Type: openapi.Type{openapi.TypeString, openapi.TypeNull},
					}}},
					"optionalAllOfArray": {AllOf: []*openapi.Schema{{
						Type:  openapi.Type{openapi.TypeArray, openapi.TypeNull},
						Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
					}}},
				},
			},
		}},
		Paths: openapi.Paths{
			"/items": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getItem",
				Responses: openapi.Responses{
					"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/Item"}),
				},
			}},
		},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "optionalapi",
		Module:  "example.com/sdk/optionalapi",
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
		"RequiredNull *string",
		"OptionalValue *string",
		"OptionalNull zhclient.Optional[string]",
		"OptionalArray zhclient.Optional[[]string]",
		"OptionalTags zhclient.Optional[[]string]",
		"OptionalMeta zhclient.Optional[map[string]string]",
		"OptionalRefTags zhclient.Optional[Tags]",
		"OptionalAllOfNull zhclient.Optional[string]",
		"OptionalAllOfArray zhclient.Optional[[]string]",
		"func (m Item) MarshalJSON()",
		`delete(members, "optionalNull")`,
		`delete(members, "optionalArray")`,
		`delete(members, "optionalAllOfNull")`,
		`delete(members, "optionalAllOfArray")`,
	} {
		if !strings.Contains(normalized, want) {
			t.Errorf("models are missing %q:\n%s", want, models)
		}
	}

	const source = `package optionalapi

import (
	"encoding/json"
	"testing"

	zhclient "go.zerohttp.dev/client/v2"
)

func ptr[T any](v T) *T { return &v }

func TestOptionalFields(t *testing.T) {
	value := "present"
	item := Item{
		RequiredValue: "required",
		RequiredNull:  ptr(value),
		OptionalValue: ptr("value"),
		OptionalNull:  zhclient.Some("set"),
		OptionalArray: zhclient.Some([]string{"a"}),
		OptionalTags:  zhclient.Some([]string{}),
		OptionalMeta:  zhclient.Some(map[string]string{}),
		OptionalRefTags: zhclient.Some(Tags{}),
	}
	data, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(data, &members); err != nil {
		t.Fatal(err)
	}
	if _, ok := members["optionalNull"]; !ok {
		t.Fatalf("optionalNull was omitted: %s", data)
	}
	if string(members["optionalTags"]) != "[]" || string(members["optionalMeta"]) != "{}" {
		t.Fatalf("empty optionals = %s, %s", members["optionalTags"], members["optionalMeta"])
	}

	item.OptionalNull.SetNull()
	item.OptionalArray.Clear()
	item.OptionalTags.Clear()
	item.OptionalMeta.Clear()
	item.OptionalRefTags.Clear()
	data, err = json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	members = nil
	if err := json.Unmarshal(data, &members); err != nil {
		t.Fatal(err)
	}
	if string(members["optionalNull"]) != "null" {
		t.Fatalf("optionalNull = %s, want null", members["optionalNull"])
	}
	if _, ok := members["optionalArray"]; ok {
		t.Fatalf("optionalArray was not omitted: %s", data)
	}
	if _, ok := members["optionalTags"]; ok {
		t.Fatalf("optionalTags was not omitted: %s", data)
	}
	if _, ok := members["optionalMeta"]; ok {
		t.Fatalf("optionalMeta was not omitted: %s", data)
	}
	if _, ok := members["optionalRefTags"]; ok {
		t.Fatalf("optionalRefTags was not omitted: %s", data)
	}

	var decoded Item
	if err := json.Unmarshal([]byte(` + "`" + `{"requiredValue":"r","requiredNull":null}` + "`" + `), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.OptionalNull.IsSet() || decoded.OptionalArray.IsSet() ||
		decoded.OptionalTags.IsSet() || decoded.OptionalMeta.IsSet() ||
		decoded.OptionalRefTags.IsSet() {
		t.Fatalf("absent fields were marked set: %+v", decoded)
	}
	if decoded.RequiredNull != nil {
		t.Fatal("requiredNull should be a nil pointer")
	}

	if err := json.Unmarshal([]byte(` + "`" + `{"requiredValue":"r","requiredNull":"n","optionalNull":null,"optionalArray":["x"],"optionalTags":[],"optionalMeta":{}}` + "`" + `), &decoded); err != nil {
		t.Fatal(err)
	}
	if !decoded.OptionalNull.IsSet() || !decoded.OptionalNull.IsNull() {
		t.Fatalf("optionalNull = %+v, want explicit null", decoded.OptionalNull)
	}
	if got, ok := decoded.OptionalArray.Get(); !ok || len(got) != 1 || got[0] != "x" {
		t.Fatalf("optionalArray = %v, %v", got, ok)
	}
	if got, ok := decoded.OptionalTags.Get(); !ok || got == nil || len(got) != 0 {
		t.Fatalf("optionalTags = %v, %v", got, ok)
	}
	if got, ok := decoded.OptionalMeta.Get(); !ok || got == nil || len(got) != 0 {
		t.Fatalf("optionalMeta = %v, %v", got, ok)
	}
}
`
	// RequiredNull is *string, so compare it directly.
	if err := os.WriteFile(filepath.Join(dir, "optional_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}

	clienttest.CompileGenerated(t, dir)
	clienttest.TestGenerated(t, dir)
}
