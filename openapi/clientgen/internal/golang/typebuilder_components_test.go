package golang

import (
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func objectWith(properties map[string]*openapi.Schema) *openapi.Schema {
	return &openapi.Schema{
		Type:       openapi.Type{openapi.TypeObject},
		Properties: properties,
	}
}

func TestTypeBuilderComponentKinds(t *testing.T) {
	components := map[string]*openapi.Schema{
		"Name":     {Type: openapi.Type{openapi.TypeString}},
		"Names":    {Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
		"Counts":   {Type: openapi.Type{openapi.TypeObject}, AdditionalProperties: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}},
		"Anything": {Type: openapi.Type{openapi.TypeObject}},
		"Record":   {Type: openapi.Type{openapi.TypeObject}, AdditionalProperties: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
		"Alias":    {Ref: "#/components/schemas/Name"},
		"Nullable": {Type: openapi.Type{openapi.TypeString, openapi.TypeNull}},
		"Union":    {Type: openapi.Type{openapi.TypeString, openapi.TypeInteger}},
		"Odd":      {Type: openapi.Type{"weird"}},
		"Empty":    {},
		"Client":   {Type: openapi.Type{openapi.TypeString}},
	}

	tests := []struct {
		name      string
		component string
		allowAny  bool
		wantKind  typeKind
		wantType  string
		wantErr   string
	}{
		{name: "primitive", component: "Name", wantKind: typeDefined, wantType: "string"},
		{name: "array", component: "Names", wantKind: typeDefined, wantType: "[]string"},
		{name: "map", component: "Counts", wantKind: typeDefined, wantType: "map[string]int64"},
		{name: "empty object", component: "Anything", wantKind: typeDefined, wantType: "map[string]any"},
		{name: "map object", component: "Record", wantKind: typeDefined, wantType: "map[string]string"},
		{name: "alias", component: "Alias", wantKind: typeAlias, wantType: "Name"},
		{name: "nullable", component: "Nullable", wantErr: "nullable component"},
		{name: "union", component: "Union", wantKind: typeUnion},
		{name: "unsupported", component: "Odd", wantErr: "unsupported type"},
		{name: "unconstrained", component: "Empty", wantErr: "unconstrained"},
		{name: "unconstrained allow any", component: "Empty", allowAny: true, wantKind: typeAlias, wantType: "json.RawMessage"},
		{name: "reserved", component: "Client", wantErr: "already used"},
		{name: "missing", component: "Missing", wantErr: "missing component"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newTypeBuilder(components, tt.allowAny)
			got, err := b.goType(&openapi.Schema{Ref: "#/components/schemas/" + tt.component}, tt.component, "#/test")
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("goType() = %q, %v, want error %q", got, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("goType() error = %v", err)
			}
			def := b.types[got]
			if def == nil {
				t.Fatalf("type %q was not generated", got)
			}
			if def.Kind != tt.wantKind || def.Underlying != tt.wantType {
				t.Fatalf("type %q = %+v, want kind %v underlying %q", got, def, tt.wantKind, tt.wantType)
			}
		})
	}
}

func TestTypeBuilderComponentNameCollision(t *testing.T) {
	components := map[string]*openapi.Schema{
		"user-id": {Type: openapi.Type{openapi.TypeString}},
		"user_id": {Type: openapi.Type{openapi.TypeString}},
	}
	b := newTypeBuilder(components, false)
	if _, err := b.goType(&openapi.Schema{Ref: "#/components/schemas/user-id"}, "User", "#/test"); err != nil {
		t.Fatal(err)
	}
	_, err := b.goType(&openapi.Schema{Ref: "#/components/schemas/user_id"}, "User", "#/test")
	if err == nil || !strings.Contains(err.Error(), "already used") {
		t.Fatalf("goType() = %v, want a name collision error", err)
	}
}

func TestTypeBuilderExternalRef(t *testing.T) {
	b := newTypeBuilder(nil, false)
	_, err := b.goType(&openapi.Schema{Ref: "https://example.com/schema.json"}, "External", "#/test")
	if err == nil || !strings.Contains(err.Error(), "external or unsupported $ref") {
		t.Fatalf("goType() = %v, want an external ref error", err)
	}
}

func TestTypeBuilderGoTypeBase(t *testing.T) {
	tests := []struct {
		name    string
		schema  *openapi.Schema
		want    string
		wantErr string
	}{
		{name: "object", schema: objectWith(map[string]*openapi.Schema{"name": {Type: openapi.Type{openapi.TypeString}}}), want: "Inline"},
		{name: "empty object", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeObject}}, wantErr: "unconstrained"},
		{name: "map", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeObject}, AdditionalProperties: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}}, want: "map[string]string"},
		{name: "array without items", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeArray}}, wantErr: "unconstrained"},
		{name: "array", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}}, want: "[]string"},
		{name: "primitive", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}, want: "string"},
		{name: "union", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString, openapi.TypeInteger}}, want: "Inline"},
		{name: "unsupported", schema: &openapi.Schema{Type: openapi.Type{"weird"}}, wantErr: "unsupported type"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newTypeBuilder(nil, false)
			got, err := b.goTypeBase(tt.schema, "Inline", "#/test")
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("goTypeBase() = %q, %v, want error %q", got, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("goTypeBase() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("goTypeBase() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTypeBuilderInlineNameCollision(t *testing.T) {
	b := newTypeBuilder(nil, false)
	schema := objectWith(map[string]*openapi.Schema{"name": {Type: openapi.Type{openapi.TypeString}}})

	first, err := b.goType(schema, "Duplicate", "#/first")
	if err != nil {
		t.Fatal(err)
	}
	second, err := b.goType(schema, "Duplicate", "#/second")
	if err != nil {
		t.Fatal(err)
	}
	if first != "Duplicate" || second != "Duplicate2" {
		t.Fatalf("inline names = %q, %q", first, second)
	}

	if got := b.uniqueInlineName("", "#/empty"); got != "Value" {
		t.Fatalf("uniqueInlineName() = %q, want Value", got)
	}
	if got := b.uniqueInlineName("", "#/empty2"); got != "Value2" {
		t.Fatalf("uniqueInlineName() = %q, want Value2", got)
	}
}

func TestTypeBuilderEffectiveTypes(t *testing.T) {
	tests := []struct {
		name   string
		schema *openapi.Schema
		want   openapi.Type
	}{
		{name: "declared", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeBoolean}}, want: openapi.Type{openapi.TypeBoolean}},
		{name: "properties", schema: &openapi.Schema{Properties: map[string]*openapi.Schema{}}, want: openapi.Type{openapi.TypeObject}},
		{name: "additional properties", schema: &openapi.Schema{AdditionalProperties: &openapi.Schema{}}, want: openapi.Type{openapi.TypeObject}},
		{name: "items", schema: &openapi.Schema{Items: &openapi.Schema{}}, want: openapi.Type{openapi.TypeArray}},
		{name: "none", schema: &openapi.Schema{}, want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newTypeBuilder(nil, false)
			got := b.effectiveTypes(tt.schema)
			if len(got) != len(tt.want) {
				t.Fatalf("effectiveTypes() = %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("effectiveTypes() = %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestTypeBuilderStructFieldErrors(t *testing.T) {
	tests := []struct {
		name       string
		properties map[string]*openapi.Schema
		wantErr    string
	}{
		{
			name:       "nil property",
			properties: map[string]*openapi.Schema{"name": nil},
			wantErr:    "property has no schema",
		},
		{
			name: "duplicate field",
			properties: map[string]*openapi.Schema{
				"a-b": {Type: openapi.Type{openapi.TypeString}},
				"a_b": {Type: openapi.Type{openapi.TypeString}},
			},
			wantErr: "both map to field",
		},
		{
			name:       "comma in name",
			properties: map[string]*openapi.Schema{"a,b": {Type: openapi.Type{openapi.TypeString}}},
			wantErr:    "comma",
		},
		{
			name:       "backtick in name",
			properties: map[string]*openapi.Schema{"a`b": {Type: openapi.Type{openapi.TypeString}}},
			wantErr:    "backtick",
		},
		{
			name:       "control in name",
			properties: map[string]*openapi.Schema{"a\nb": {Type: openapi.Type{openapi.TypeString}}},
			wantErr:    "control",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newTypeBuilder(nil, false)
			_, err := b.buildStructFields(objectWith(tt.properties), "Thing", "#/test")
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("buildStructFields() = %v, want error %q", err, tt.wantErr)
			}
		})
	}
}

func TestTypeBuilderStructFieldOrderAndDocs(t *testing.T) {
	b := newTypeBuilder(nil, false)
	fields, err := b.buildStructFields(objectWith(map[string]*openapi.Schema{
		"zeta":  {Type: openapi.Type{openapi.TypeString}, Description: "last"},
		"alpha": {Type: openapi.Type{openapi.TypeInteger}, Description: "first"},
	}), "Thing", "#/test")
	if err != nil {
		t.Fatal(err)
	}
	if len(fields) != 2 || fields[0].Name != "Alpha" || fields[1].Name != "Zeta" {
		t.Fatalf("fields = %+v", fields)
	}
	if fields[0].Doc != "first" || fields[1].Doc != "last" {
		t.Fatalf("docs = %+v", fields)
	}
}

func TestTypeBuilderPrimitiveUnsupported(t *testing.T) {
	b := newTypeBuilder(nil, false)
	_, err := b.primitiveType(&openapi.Schema{Type: openapi.Type{openapi.TypeNull}}, "#/test")
	if err == nil || !strings.Contains(err.Error(), "unsupported primitive type") {
		t.Fatalf("primitiveType() = %v, want an unsupported primitive type error", err)
	}
}

func TestTypeBuilderUnwrapNullableErrors(t *testing.T) {
	tests := []struct {
		name    string
		schema  *openapi.Schema
		wantErr string
	}{
		{name: "oneOf", schema: &openapi.Schema{OneOf: []*openapi.Schema{{Type: openapi.Type{openapi.TypeString}}}}, wantErr: "oneOf"},
		{name: "allOf", schema: &openapi.Schema{AllOf: []*openapi.Schema{{Type: openapi.Type{openapi.TypeString}}}}, wantErr: "allOf"},
		{name: "not", schema: &openapi.Schema{Not: &openapi.Schema{}}, wantErr: "not"},
		{name: "short anyOf", schema: &openapi.Schema{AnyOf: []*openapi.Schema{{Type: openapi.Type{openapi.TypeString}}}}, wantErr: "anyOf"},
		{name: "non-null anyOf", schema: &openapi.Schema{AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeString}},
			{Type: openapi.Type{openapi.TypeInteger}},
		}}, wantErr: "anyOf"},
		{name: "null only", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeNull}}, wantErr: "null-only"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newTypeBuilder(nil, false)
			_, _, err := b.unwrapNullable(tt.schema, "#/test")
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("unwrapNullable() = %v, want error %q", err, tt.wantErr)
			}
		})
	}
}

func TestTypeBuilderNullableAnyOf(t *testing.T) {
	tests := []struct {
		name  string
		anyOf []*openapi.Schema
		want  string
	}{
		{name: "left null", anyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeNull}},
			{Type: openapi.Type{openapi.TypeString}},
		}, want: "string"},
		{name: "right null", anyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeString}},
			{Type: openapi.Type{openapi.TypeNull}},
		}, want: "string"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newTypeBuilder(nil, false)
			got, nullable, err := b.unwrapNullable(&openapi.Schema{AnyOf: tt.anyOf}, "#/test")
			if err != nil {
				t.Fatal(err)
			}
			if !nullable || got == nil || got.Type[0] != tt.want {
				t.Fatalf("unwrapNullable() = %+v, %v", got, nullable)
			}
		})
	}
}
