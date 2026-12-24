package clientgen

import (
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func TestTypeBuilderPrimitives(t *testing.T) {
	tests := []struct {
		name   string
		schema *openapi.Schema
		want   string
	}{
		{"string", &openapi.Schema{Type: openapi.Type{openapi.TypeString}}, "string"},
		{"date-time", &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "date-time"}, "time.Time"},
		{"byte", &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "byte"}, "[]byte"},
		{"integer", &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}, "int64"},
		{"int32", &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}, Format: "int32"}, "int32"},
		{"number", &openapi.Schema{Type: openapi.Type{openapi.TypeNumber}}, "float64"},
		{"float", &openapi.Schema{Type: openapi.Type{openapi.TypeNumber}, Format: "float"}, "float32"},
		{"boolean", &openapi.Schema{Type: openapi.Type{openapi.TypeBoolean}}, "bool"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newTypeBuilder(nil, false)
			got, err := b.goType(tt.schema, "Value", "#/test")
			if err != nil {
				t.Fatalf("goType() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("goType() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTypeBuilderNullable(t *testing.T) {
	tests := []struct {
		name   string
		schema *openapi.Schema
		want   string
	}{
		{
			name:   "nullable string",
			schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString, openapi.TypeNull}},
			want:   "*string",
		},
		{
			name: "nullable array",
			schema: &openapi.Schema{
				Type:  openapi.Type{openapi.TypeArray, openapi.TypeNull},
				Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
			},
			want: "[]string",
		},
		{
			name: "nullable map",
			schema: &openapi.Schema{
				Type:                 openapi.Type{openapi.TypeObject, openapi.TypeNull},
				AdditionalProperties: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
			},
			want: "map[string]string",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newTypeBuilder(nil, false)
			got, err := b.goType(tt.schema, "Value", "#/test")
			if err != nil {
				t.Fatalf("goType() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("goType() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTypeBuilderNullableRef(t *testing.T) {
	b := newTypeBuilder(map[string]*openapi.Schema{
		"Thing": {
			Type: openapi.Type{openapi.TypeObject},
			Properties: map[string]*openapi.Schema{
				"name": {Type: openapi.Type{openapi.TypeString}},
			},
		},
	}, false)

	schema := &openapi.Schema{
		AnyOf: []*openapi.Schema{
			{Ref: "#/components/schemas/Thing"},
			{Type: openapi.Type{openapi.TypeNull}},
		},
	}
	got, err := b.goType(schema, "Value", "#/test")
	if err != nil {
		t.Fatalf("goType() error = %v", err)
	}
	if got != "*Thing" {
		t.Fatalf("goType() = %q, want *Thing", got)
	}
}

func TestTypeBuilderInlineObjects(t *testing.T) {
	b := newTypeBuilder(nil, false)
	schema := &openapi.Schema{
		Type: openapi.Type{openapi.TypeObject},
		Properties: map[string]*openapi.Schema{
			"address": {
				Type: openapi.Type{openapi.TypeObject},
				Properties: map[string]*openapi.Schema{
					"city": {Type: openapi.Type{openapi.TypeString}},
				},
			},
			"name": {Type: openapi.Type{openapi.TypeString}},
		},
	}

	got, err := b.goType(schema, "Thing", "#/test")
	if err != nil {
		t.Fatalf("goType() error = %v", err)
	}
	if got != "Thing" {
		t.Fatalf("goType() = %q, want Thing", got)
	}

	thing := b.types["Thing"]
	if thing == nil || len(thing.Fields) != 2 {
		t.Fatalf("thing type = %+v", thing)
	}
	address := b.types["ThingAddress"]
	if address == nil || len(address.Fields) != 1 || address.Fields[0].Name != "City" {
		t.Fatalf("address type = %+v", address)
	}
	if thing.Fields[0].Type != "*ThingAddress" {
		t.Fatalf("address field type = %q, want *ThingAddress", thing.Fields[0].Type)
	}
}

func TestTypeBuilderUnconstrained(t *testing.T) {
	schema := &openapi.Schema{}

	b := newTypeBuilder(nil, false)
	if _, err := b.goType(schema, "Value", "#/test"); err == nil {
		t.Fatal("goType() accepted an unconstrained schema")
	}

	b = newTypeBuilder(nil, true)
	got, err := b.goType(schema, "Value", "#/test")
	if err != nil {
		t.Fatalf("goType() error = %v", err)
	}
	if got != "json.RawMessage" {
		t.Fatalf("goType() = %q, want json.RawMessage", got)
	}
}

func TestTypeBuilderRejectsEmptyPropertyName(t *testing.T) {
	b := newTypeBuilder(nil, false)
	schema := &openapi.Schema{
		Type: openapi.Type{openapi.TypeObject},
		Properties: map[string]*openapi.Schema{
			"": {Type: openapi.Type{openapi.TypeString}},
		},
	}
	if _, err := b.goType(schema, "Thing", "#/test"); err == nil {
		t.Fatal("goType() accepted an empty property name")
	}
}

func TestTypeBuilderRejectsAliasCycle(t *testing.T) {
	b := newTypeBuilder(map[string]*openapi.Schema{
		"A": {Ref: "#/components/schemas/B"},
		"B": {Ref: "#/components/schemas/A"},
	}, false)

	_, err := b.goType(&openapi.Schema{Ref: "#/components/schemas/A"}, "A", "#/test")
	if err == nil || !strings.Contains(err.Error(), "alias cycle") {
		t.Fatalf("goType() = %v, want an alias cycle error", err)
	}
}

func TestTypeBuilderMixedObject(t *testing.T) {
	mixed := &openapi.Schema{
		Type: openapi.Type{openapi.TypeObject},
		Properties: map[string]*openapi.Schema{
			"name": {Type: openapi.Type{openapi.TypeString}},
		},
		AdditionalProperties: &openapi.Schema{},
	}

	check := func(t *testing.T, b *typeBuilder, name string) {
		t.Helper()
		def := b.types[name]
		if def == nil || def.AdditionalField == "" {
			t.Fatalf("type %q = %+v, want an additional-properties field", name, def)
		}
		if def.AdditionalType != "json.RawMessage" {
			t.Fatalf("additional type = %q, want json.RawMessage", def.AdditionalType)
		}
		var found bool
		for _, field := range def.Fields {
			if field.Name == def.AdditionalField {
				found = field.Type == "map[string]json.RawMessage" && field.JSONName == ""
			}
		}
		if !found {
			t.Fatalf("fields = %+v, want the additional map", def.Fields)
		}
	}

	t.Run("component", func(t *testing.T) {
		b := newTypeBuilder(map[string]*openapi.Schema{"Mixed": mixed}, false)
		if _, err := b.goType(&openapi.Schema{Ref: "#/components/schemas/Mixed"}, "Mixed", "#/test"); err != nil {
			t.Fatalf("goType() error = %v", err)
		}
		check(t, b, "Mixed")
	})

	t.Run("inline", func(t *testing.T) {
		b := newTypeBuilder(nil, false)
		name, err := b.goType(mixed, "Mixed", "#/test")
		if err != nil {
			t.Fatalf("goType() error = %v", err)
		}
		check(t, b, name)
	})
}

func TestStructTag(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		value   string
		want    string
		wantErr bool
	}{
		{"plain", "json", "name", "`json:\"name\"`", false},
		{"dash", "json", "-", "`json:\"-,\"`", false},
		{"query", "query", "limit", "`query:\"limit\"`", false},
		{"comma", "json", "a,b", "", true},
		{"backtick", "json", "a`b", "", true},
		{"control", "json", "a\nb", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := structTag(tt.key, tt.value)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("structTag() = %q, want an error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("structTag() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("structTag() = %q, want %q", got, tt.want)
			}
		})
	}
}
