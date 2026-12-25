package golang

import (
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

func unionObject(kind string) *openapi.Schema {
	return &openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"kind"},
		Properties: map[string]*openapi.Schema{
			"kind": {Type: openapi.Type{openapi.TypeString}, Const: kind},
		},
	}
}

func TestUnionInline(t *testing.T) {
	tb := newTypeBuilder(nil, false)
	name, err := tb.goTypeDir(&openapi.Schema{OneOf: []*openapi.Schema{
		unionObject("a"),
		unionObject("b"),
	}}, "Choice", "schema", engine.DirNone)
	if err != nil {
		t.Fatal(err)
	}
	def := tb.types[name]
	if def == nil || def.Union == nil || !def.Union.Raw {
		t.Fatalf("raw union = %+v", def)
	}

	tb = newTypeBuilder(nil, false)
	name, err = tb.goTypeDir(&openapi.Schema{
		OneOf: []*openapi.Schema{
			unionObject("a"),
			{
				AllOf: []*openapi.Schema{
					{Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
						"kind": {Type: openapi.Type{openapi.TypeString}, Const: "b"},
					}},
				},
			},
		},
		Discriminator: &openapi.Discriminator{PropertyName: "kind"},
	}, "Choice", "schema", engine.DirNone)
	if err != nil {
		t.Fatal(err)
	}
	def = tb.types[name]
	if def == nil || def.Union == nil || def.Union.Raw || len(def.Union.Variants) != 2 {
		t.Fatalf("inline discriminated union = %+v", def)
	}
}

func TestUnionDiscriminatorValues(t *testing.T) {
	tests := []struct {
		name   string
		schema *openapi.Schema
		want   string
	}{
		{
			name: "const",
			schema: &openapi.Schema{Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
				"kind": {Type: openapi.Type{openapi.TypeString}, Const: "const"},
			}},
			want: "const",
		},
		{
			name: "enum",
			schema: &openapi.Schema{Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
				"kind": {Type: openapi.Type{openapi.TypeString}, Enum: []any{"enum"}},
			}},
			want: "enum",
		},
		{
			name:   "component name",
			schema: &openapi.Schema{Type: openapi.Type{openapi.TypeObject}},
			want:   "Dog",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			components := map[string]*openapi.Schema{"Dog": tt.schema}
			value, err := discriminatorValue(
				tt.schema,
				"#/components/schemas/Dog",
				"Dog",
				&openapi.Discriminator{PropertyName: "kind"},
				components,
				"schema",
			)
			if err != nil || value != tt.want {
				t.Fatalf("discriminatorValue() = %q, %v", value, err)
			}
		})
	}
}

func TestUnionErrors(t *testing.T) {
	tests := []struct {
		name   string
		schema *openapi.Schema
		want   string
		setup  func(*typeBuilder)
	}{
		{
			name:   "no variants",
			schema: &openapi.Schema{},
			want:   "no variants",
		},
		{
			name: "invalid discriminator",
			schema: &openapi.Schema{
				OneOf:         []*openapi.Schema{unionObject("a")},
				Discriminator: &openapi.Discriminator{PropertyName: "bad,kind"},
			},
			want: "discriminator property",
		},
		{
			name: "nil variant",
			schema: &openapi.Schema{
				OneOf:         []*openapi.Schema{nil},
				Discriminator: &openapi.Discriminator{PropertyName: "kind"},
			},
			want: "variant is null",
		},
		{
			name: "invalid reference",
			schema: &openapi.Schema{
				OneOf:         []*openapi.Schema{{Ref: "other.json#/X"}},
				Discriminator: &openapi.Discriminator{PropertyName: "kind"},
			},
			want: "unsupported $ref",
		},
		{
			name: "missing reference",
			schema: &openapi.Schema{
				OneOf:         []*openapi.Schema{{Ref: "#/components/schemas/Missing"}},
				Discriminator: &openapi.Discriminator{PropertyName: "kind"},
			},
			want: "missing component",
		},
		{
			name: "repeated variant",
			schema: &openapi.Schema{
				OneOf: []*openapi.Schema{
					{Ref: "#/components/schemas/Dog"},
					{Ref: "#/components/schemas/Dog"},
				},
				Discriminator: &openapi.Discriminator{PropertyName: "kind"},
			},
			want: "repeats variant",
			setup: func(tb *typeBuilder) {
				tb.components["Dog"] = unionObject("dog")
			},
		},
		{
			name: "recursive variant",
			schema: &openapi.Schema{
				OneOf:         []*openapi.Schema{{Ref: "#/components/schemas/Dog"}},
				Discriminator: &openapi.Discriminator{PropertyName: "kind"},
			},
			want: "is recursive",
			setup: func(tb *typeBuilder) {
				tb.components["Dog"] = unionObject("dog")
				tb.filling[goNameKey{component: "Dog", direction: engine.DirNone}] = true
			},
		},
		{
			name: "non-object variant",
			schema: &openapi.Schema{
				OneOf:         []*openapi.Schema{{Ref: "#/components/schemas/Scalar"}},
				Discriminator: &openapi.Discriminator{PropertyName: "kind"},
			},
			want: "must be an object",
			setup: func(tb *typeBuilder) {
				tb.components["Scalar"] = &openapi.Schema{Type: openapi.Type{openapi.TypeString}}
			},
		},
		{
			name: "duplicate mapping",
			schema: &openapi.Schema{
				OneOf: []*openapi.Schema{{Ref: "#/components/schemas/Dog"}},
				Discriminator: &openapi.Discriminator{
					PropertyName: "kind",
					Mapping: map[string]string{
						"a": "#/components/schemas/Dog",
						"b": "Dog",
					},
				},
			},
			want: "mapping has multiple values",
			setup: func(tb *typeBuilder) {
				tb.components["Dog"] = unionObject("dog")
			},
		},
		{
			name: "non-string const",
			schema: &openapi.Schema{
				OneOf: []*openapi.Schema{{Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
					"kind": {Type: openapi.Type{openapi.TypeInteger}, Const: 1},
				}}},
				Discriminator: &openapi.Discriminator{PropertyName: "kind"},
			},
			want: "const is not a string",
		},
		{
			name: "non-string enum",
			schema: &openapi.Schema{
				OneOf: []*openapi.Schema{{Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
					"kind": {Type: openapi.Type{openapi.TypeInteger}, Enum: []any{1}},
				}}},
				Discriminator: &openapi.Discriminator{PropertyName: "kind"},
			},
			want: "enum value is not a string",
		},
		{
			name: "inline without mapping",
			schema: &openapi.Schema{
				OneOf:         []*openapi.Schema{{Type: openapi.Type{openapi.TypeObject}}},
				Discriminator: &openapi.Discriminator{PropertyName: "kind"},
			},
			want: "cannot determine",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tb := newTypeBuilder(map[string]*openapi.Schema{}, false)
			if tt.setup != nil {
				tt.setup(tb)
			}
			err := tb.buildUnion(&typeIR{Name: "U"}, tt.schema, "schema", engine.DirNone)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("buildUnion() = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestMappingRefMatches(t *testing.T) {
	if !mappingRefMatches("Dog", "", "Dog") ||
		!mappingRefMatches("#/components/schemas/Dog", "", "Dog") ||
		mappingRefMatches("other", "", "Dog") {
		t.Fatal("mappingRefMatches returned the wrong result")
	}
}
