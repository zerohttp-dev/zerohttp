package openapi

import (
	"reflect"
	"testing"
	"time"
)

type testRegisteredMoney struct {
	Cents int
}

type testRegisteredField struct {
	Amount testRegisteredMoney `json:"amount"`
}

type testSchemaProviderValue struct {
	Value int
}

func (testSchemaProviderValue) OpenAPISchema() *Schema {
	return &Schema{Type: Type{TypeString}, Format: "decimal"}
}

type testSchemaProviderPtr struct {
	Value int
}

func (*testSchemaProviderPtr) OpenAPISchema() *Schema {
	return &Schema{Type: Type{TypeInteger}, Format: "int32"}
}

type testNilSchemaProvider struct{}

func (testNilSchemaProvider) OpenAPISchema() *Schema { return nil }

type testProviderWins struct{}

func (testProviderWins) MarshalJSON() ([]byte, error) { return []byte(`"x"`), nil }

func (testProviderWins) OpenAPISchema() *Schema {
	return &Schema{Type: Type{TypeString}}
}

type testDocumentedFields struct {
	Name    string         `json:"name" doc:"Display name" example:"Alice"`
	Age     int            `json:"age" doc:"Age in years" example:"30"`
	Ratio   float64        `json:"ratio" example:"1.5"`
	Enabled bool           `json:"enabled" example:"true"`
	Tags    []string       `json:"tags" example:"[\"a\",\"b\"]"`
	Meta    map[string]int `json:"meta" example:"{\"x\":1}"`
	When    time.Time      `json:"when" example:"2026-12-24T00:00:00Z"`
	Wait    time.Duration  `json:"wait" example:"5s"`
	Data    []byte         `json:"data" example:"aGVsbG8="`
	Text    string         `json:"text" example:""`
	Count   int            `json:"count,string" example:"7"`
}

func TestSchemaSet_Register(t *testing.T) {
	set := NewSchemaSet()
	set.Register(reflect.TypeFor[testRegisteredMoney](), &Schema{
		Type:    Type{TypeString},
		Pattern: `^\d+\.\d{2}$`,
	})

	got := schemaOf(t, set, testRegisteredMoney{})
	if got.Ref != Ref("testRegisteredMoney") {
		t.Fatalf("ref = %q", got.Ref)
	}
	component := set.Schemas()["testRegisteredMoney"]
	if component == nil || component.Pattern != `^\d+\.\d{2}$` {
		t.Fatalf("component = %+v", component)
	}

	container := schemaOf(t, set, testRegisteredField{})
	if container.Ref != Ref("testRegisteredField") {
		t.Fatalf("container ref = %q", container.Ref)
	}
	field := set.Schemas()["testRegisteredField"].Properties["amount"]
	if field == nil || field.Ref != Ref("testRegisteredMoney") {
		t.Fatalf("amount schema = %+v", field)
	}

	pointer := schemaOf(t, set, &testRegisteredMoney{})
	if len(pointer.AnyOf) != 2 || pointer.AnyOf[0].Ref != Ref("testRegisteredMoney") {
		t.Fatalf("pointer schema = %+v", pointer)
	}
	if !reflect.DeepEqual(Type{TypeNull}, pointer.AnyOf[1].Type) {
		t.Fatalf("pointer null type = %+v", pointer.AnyOf[1].Type)
	}

	set.Register(reflect.TypeFor[testRegisteredMoney](), &Schema{Type: Type{TypeInteger}})
	if component := set.Schemas()["testRegisteredMoney"]; !reflect.DeepEqual(Type{TypeInteger}, component.Type) {
		t.Fatalf("re-registered component = %+v", component)
	}
}

func TestSchemaSet_RegisterPointerType(t *testing.T) {
	set := NewSchemaSet()
	set.Register(reflect.TypeFor[*testRegisteredMoney](), &Schema{Type: Type{TypeString}})

	got := schemaOf(t, set, &testRegisteredMoney{})
	if len(got.AnyOf) != 2 || got.AnyOf[0].Ref != Ref("testRegisteredMoney") {
		t.Fatalf("pointer schema = %+v", got)
	}
}

func TestSchemaSet_RegisterAnonymous(t *testing.T) {
	set := NewSchemaSet()
	set.Register(reflect.TypeFor[[]int](), &Schema{
		Type:  Type{TypeArray},
		Items: &Schema{Type: Type{TypeInteger}},
	})

	got, err := set.Schema(reflect.TypeFor[[]int]())
	if err != nil {
		t.Fatalf("Schema() error = %v", err)
	}
	if got.Ref != "" || !reflect.DeepEqual(Type{TypeArray}, got.Type) {
		t.Fatalf("anonymous schema = %+v", got)
	}
	if len(set.Schemas()) != 0 {
		t.Fatalf("anonymous registration created components: %+v", set.Schemas())
	}
}

func TestSchemaProvider_Value(t *testing.T) {
	set := NewSchemaSet()

	got := schemaOf(t, set, testSchemaProviderValue{})
	if got.Ref != Ref("testSchemaProviderValue") {
		t.Fatalf("ref = %q", got.Ref)
	}
	component := set.Schemas()["testSchemaProviderValue"]
	if component == nil || component.Format != "decimal" {
		t.Fatalf("component = %+v", component)
	}

	pointer := schemaOf(t, set, &testSchemaProviderValue{})
	if len(pointer.AnyOf) != 2 || pointer.AnyOf[0].Ref != Ref("testSchemaProviderValue") {
		t.Fatalf("pointer schema = %+v", pointer)
	}
}

func TestSchemaProvider_PointerReceiver(t *testing.T) {
	set := NewSchemaSet()

	got := schemaOf(t, set, testSchemaProviderPtr{})
	if got.Ref != Ref("testSchemaProviderPtr") {
		t.Fatalf("ref = %q", got.Ref)
	}
	component := set.Schemas()["testSchemaProviderPtr"]
	if component == nil || component.Format != "int32" {
		t.Fatalf("component = %+v", component)
	}
}

func TestSchemaProvider_Precedence(t *testing.T) {
	set := NewSchemaSet()
	got := schemaOf(t, set, testProviderWins{})
	if got.Ref != Ref("testProviderWins") {
		t.Fatalf("ref = %q", got.Ref)
	}
	if component := set.Schemas()["testProviderWins"]; !reflect.DeepEqual(Type{TypeString}, component.Type) {
		t.Fatalf("component = %+v, want provider schema", component)
	}
}

func TestSchemaProvider_NilResult(t *testing.T) {
	set := NewSchemaSet()
	if _, err := set.SchemaOf(testNilSchemaProvider{}); err == nil {
		t.Fatal("SchemaOf() accepted a provider that returned nil")
	}
}

func TestSchemaProvider_InterfaceSkipped(t *testing.T) {
	set := NewSchemaSet()
	got, err := set.Schema(reflect.TypeFor[SchemaProvider]())
	if err != nil {
		t.Fatalf("Schema() error = %v", err)
	}
	if !reflect.DeepEqual(Schema{}, *got) {
		t.Fatalf("interface schema = %+v, want unconstrained", *got)
	}
}

func TestSchema_DocAndExample(t *testing.T) {
	set := NewSchemaSet()
	schemaOf(t, set, testDocumentedFields{})
	props := set.Schemas()["testDocumentedFields"].Properties

	if got := props["name"].Description; got != "Display name" {
		t.Fatalf("name description = %q", got)
	}
	if got := props["age"].Description; got != "Age in years" {
		t.Fatalf("age description = %q", got)
	}

	examples := map[string]any{
		"name":    "Alice",
		"age":     int64(30),
		"ratio":   1.5,
		"enabled": true,
		"tags":    []any{"a", "b"},
		"meta":    map[string]any{"x": float64(1)},
		"when":    "2026-12-24T00:00:00Z",
		"wait":    int64(5 * time.Second),
		"data":    "aGVsbG8=",
		"text":    "",
		"count":   "7",
	}
	for name, want := range examples {
		got := props[name].Examples
		if !reflect.DeepEqual(got, []any{want}) {
			t.Errorf("%s examples = %#v, want %#v", name, got, []any{want})
		}
	}
	if !reflect.DeepEqual(Type{TypeString}, props["count"].Type) {
		t.Fatalf("count schema = %+v, want string", props["count"])
	}
}

func TestSchema_ExampleUsesRegisteredSchema(t *testing.T) {
	set := NewSchemaSet()
	set.Register(reflect.TypeFor[testRegisteredMoney](), &Schema{Type: Type{TypeString}})

	type documented struct {
		Amount testRegisteredMoney `json:"amount" example:"12.50"`
	}
	schemaOf(t, set, documented{})
	got := set.Schemas()["documented"].Properties["amount"].Examples
	if !reflect.DeepEqual(got, []any{"12.50"}) {
		t.Fatalf("registered example = %#v, want a string", got)
	}

	providerSchema := NewSchemaSet()
	type providerDocumented struct {
		Amount testSchemaProviderValue `json:"amount" example:"9.99"`
	}
	schemaOf(t, providerSchema, providerDocumented{})
	got = providerSchema.Schemas()["providerDocumented"].Properties["amount"].Examples
	if !reflect.DeepEqual(got, []any{"9.99"}) {
		t.Fatalf("provider example = %#v, want a string", got)
	}
}

func TestSchema_DocAndExample_BadExampleFallsBack(t *testing.T) {
	tests := []struct {
		name  string
		value any
		want  string
	}{
		{"integer", struct {
			Count int `json:"count" example:"many"`
		}{}, "many"},
		{"bool", struct {
			Enabled bool `json:"enabled" example:"maybe"`
		}{}, "maybe"},
		{"json", struct {
			Tags []string `json:"tags" example:"not-json"`
		}{}, "not-json"},
		{"duration", struct {
			Wait time.Duration `json:"wait" example:"soon"`
		}{}, "soon"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			schema, err := NewSchemaSet().SchemaOf(tt.value)
			if err != nil {
				t.Fatalf("SchemaOf() error = %v", err)
			}
			if len(schema.Properties) != 1 {
				t.Fatalf("properties = %+v", schema.Properties)
			}
			for name, prop := range schema.Properties {
				if !reflect.DeepEqual(prop.Examples, []any{tt.want}) {
					t.Fatalf("%s examples = %#v, want the raw tag %q", name, prop.Examples, tt.want)
				}
			}
		})
	}
}

func TestParameters_DocAndExample(t *testing.T) {
	type params struct {
		ID    int    `path:"id" json:"-" doc:"User ID" example:"42"`
		Limit int    `query:"limit" json:"-" doc:"Maximum results" example:"10"`
		Q     string `query:"q" json:"-" example:"hello"`
	}

	b := &builder{set: NewSchemaSet()}
	got, err := b.parameters(reflect.TypeFor[params](), "/users/{id}")
	if err != nil {
		t.Fatalf("parameters() error = %v", err)
	}

	byName := make(map[string]*Parameter, len(got))
	for _, param := range got {
		byName[param.Name] = param
	}

	if param := byName["id"]; param == nil || param.Description != "User ID" || param.Example != int64(42) {
		t.Fatalf("id parameter = %+v", byName["id"])
	}
	if param := byName["limit"]; param == nil || param.Description != "Maximum results" || param.Example != int64(10) {
		t.Fatalf("limit parameter = %+v", byName["limit"])
	}
	if param := byName["q"]; param == nil || param.Example != "hello" {
		t.Fatalf("q parameter = %+v", byName["q"])
	}
}

func TestParameters_BadExampleFallsBack(t *testing.T) {
	type params struct {
		Limit int `query:"limit" json:"-" example:"many"`
	}

	b := &builder{set: NewSchemaSet()}
	got, err := b.parameters(reflect.TypeFor[params](), "/users")
	if err != nil {
		t.Fatalf("parameters() error = %v", err)
	}
	if len(got) != 1 || got[0].Example != "many" {
		t.Fatalf("parameters = %+v, want the raw example", got)
	}
}
