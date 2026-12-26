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

func unionDocument(mapping bool) *openapi.Document {
	dog := &openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"kind", "name"},
		Properties: map[string]*openapi.Schema{
			"kind": {Type: openapi.Type{openapi.TypeString}, Const: "dog"},
			"name": {Type: openapi.Type{openapi.TypeString}},
		},
	}
	cat := &openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"kind", "lives"},
		Properties: map[string]*openapi.Schema{
			"kind":  {Type: openapi.Type{openapi.TypeString}, Const: "cat"},
			"lives": {Type: openapi.Type{openapi.TypeInteger}},
		},
	}
	pet := &openapi.Schema{
		OneOf: []*openapi.Schema{
			{Ref: "#/components/schemas/PetDog"},
			{Ref: "#/components/schemas/PetCat"},
		},
		Discriminator: &openapi.Discriminator{PropertyName: "kind"},
	}
	if mapping {
		pet.Discriminator.Mapping = map[string]string{
			"canine": "#/components/schemas/PetDog",
			"feline": "PetCat",
		}
	}
	return &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Union API", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"PetDog": dog,
			"PetCat": cat,
			"Pet":    pet,
		}},
		Paths: openapi.Paths{
			"/pet": &openapi.PathItem{
				Get: &openapi.Operation{
					OperationID: "getPet",
					Responses: openapi.Responses{
						"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/Pet"}),
					},
				},
				Post: &openapi.Operation{
					OperationID: "createPet",
					RequestBody: &openapi.RequestBody{
						Required: true,
						Content: map[string]*openapi.MediaType{
							"application/json": {Schema: &openapi.Schema{Ref: "#/components/schemas/Pet"}},
						},
					},
					Responses: openapi.Responses{"204": {Description: "No Content"}},
				},
			},
		},
	}
}

func TestGenerateDiscriminatedUnion(t *testing.T) {
	for _, mapping := range []bool{false, true} {
		dir := t.TempDir()
		if err := clientgen.Generate(unionDocument(mapping), clientgen.Options{
			Out:     dir,
			Package: "unionapi",
			Module:  "example.com/sdk/unionapi",
		}); err != nil {
			t.Fatalf("clientgen.Generate(mapping=%v) error = %v", mapping, err)
		}

		data, err := os.ReadFile(filepath.Join(dir, "models.gen.go")) //nolint:gosec // test-controlled path
		if err != nil {
			t.Fatal(err)
		}
		models := string(data)
		normalized := strings.Join(strings.Fields(models), " ")
		for _, want := range []string{
			"type Pet struct { Value PetVariant }",
			"type PetVariant interface { isPetVariant() }",
			"func (PetDog) isPetVariant()",
			"func (PetCat) isPetVariant()",
			"func (u Pet) MarshalJSON()",
			"func (u *Pet) UnmarshalJSON(data []byte) error",
		} {
			if !strings.Contains(normalized, want) {
				t.Errorf("models are missing %q:\n%s", want, models)
			}
		}

		dogValue, catValue := "dog", "cat"
		if mapping {
			dogValue, catValue = "canine", "feline"
		}
		if !strings.Contains(normalized, `case "`+dogValue+`":`) ||
			!strings.Contains(normalized, `case "`+catValue+`":`) {
			t.Errorf("models are missing discriminator cases:\n%s", models)
		}

		source := `package unionapi

import (
	"encoding/json"
	"testing"
)

func TestPetUnion(t *testing.T) {
	var pet Pet
	input := []byte(` + "`" + `{"kind":"VALUE","name":"Rex"}` + "`" + `)
	if err := json.Unmarshal(input, &pet); err != nil {
		t.Fatal(err)
	}
	dog, ok := pet.Value.(PetDog)
	if !ok || dog.Name != "Rex" {
		t.Fatalf("value = %#v", pet.Value)
	}

	data, err := json.Marshal(pet)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(input) {
		t.Fatalf("Marshal() = %s, want %s", data, input)
	}

	if err := json.Unmarshal([]byte("null"), &pet); err != nil {
		t.Fatal(err)
	}
	if pet.Value != nil {
		t.Fatalf("null union = %#v", pet.Value)
	}

	var nilDog *PetDog
	data, err = json.Marshal(Pet{Value: nilDog})
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "null" {
		t.Fatalf("typed nil Marshal() = %s, want null", data)
	}

	if err := json.Unmarshal([]byte(` + "`" + `{"kind":"unknown"}` + "`" + `), &pet); err == nil {
		t.Fatal("Unmarshal() accepted an unknown discriminator")
	}

	direct, err := json.Marshal(Pet{Value: PetDog{Name: "Rex"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []byte(` + "`" + `{"kind":"VALUE","name":"Rex"}` + "`" + `)
	if string(direct) != string(want) {
		t.Fatalf("direct Marshal() = %s, want %s", direct, want)
	}

	mismatch := Pet{Value: PetDog{Kind: "WRONG", Name: "Rex"}}
	if _, err := json.Marshal(mismatch); err == nil {
		t.Fatal("Marshal() accepted a mismatched discriminator")
	}
}
`
		source = strings.ReplaceAll(source, "VALUE", dogValue)
		source = strings.ReplaceAll(source, "WRONG", catValue)
		if err := os.WriteFile(filepath.Join(dir, "union_test.go"), []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}

		clienttest.CompileGenerated(t, dir)
		clienttest.TestGenerated(t, dir)
	}
}

func TestGenerateRawUnion(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Union API", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"Value": {OneOf: []*openapi.Schema{
				{Type: openapi.Type{openapi.TypeString}},
				{Type: openapi.Type{openapi.TypeInteger}},
			}},
		}},
		Paths: openapi.Paths{
			"/value": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getValue",
				Responses: openapi.Responses{
					"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/Value"}),
				},
			}},
		},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "unionapi",
		Module:  "example.com/sdk/unionapi",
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
		"type Value struct { Value json.RawMessage }",
		"func (u Value) MarshalJSON()",
		"func (u *Value) UnmarshalJSON(data []byte) error",
	} {
		if !strings.Contains(normalized, want) {
			t.Errorf("models are missing %q:\n%s", want, models)
		}
	}
	clienttest.CompileGenerated(t, dir)
}

func TestGenerateUnionErrors(t *testing.T) {
	tests := []struct {
		name   string
		schema *openapi.Schema
		want   string
	}{
		{
			name: "variant not object",
			schema: &openapi.Schema{
				OneOf: []*openapi.Schema{
					{Type: openapi.Type{openapi.TypeString}},
				},
				Discriminator: &openapi.Discriminator{PropertyName: "kind"},
			},
			want: "must be an object",
		},
		{
			name: "duplicate discriminator",
			schema: &openapi.Schema{
				OneOf: []*openapi.Schema{
					{Ref: "#/components/schemas/Dog"},
					{Ref: "#/components/schemas/Cat"},
				},
				Discriminator: &openapi.Discriminator{PropertyName: "kind"},
			},
			want: "duplicate discriminator value",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := &openapi.Document{
				OpenAPI: "3.1.0",
				Info:    openapi.Info{Title: "Union API", Version: "1.0.0"},
				Components: openapi.Components{Schemas: map[string]*openapi.Schema{
					"Dog": {
						Type: openapi.Type{openapi.TypeObject},
						Properties: map[string]*openapi.Schema{
							"kind": {Type: openapi.Type{openapi.TypeString}, Const: "same"},
						},
					},
					"Cat": {
						Type: openapi.Type{openapi.TypeObject},
						Properties: map[string]*openapi.Schema{
							"kind": {Type: openapi.Type{openapi.TypeString}, Const: "same"},
						},
					},
					"Bad": tt.schema,
				}},
				Paths: openapi.Paths{
					"/bad": &openapi.PathItem{Get: &openapi.Operation{
						OperationID: "getBad",
						Responses: openapi.Responses{
							"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/Bad"}),
						},
					}},
				},
			}
			err := clientgen.Generate(doc, clientgen.Options{
				Out:     t.TempDir(),
				Package: "unionapi",
				Module:  "example.com/sdk/unionapi",
			})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("clientgen.Generate() = %v, want %q", err, tt.want)
			}
		})
	}
}
