package typescript

import (
	"encoding/json"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

func boolSchema(value bool) *openapi.Schema {
	return &openapi.Schema{Boolean: &value}
}

func TestMultiTypeExpr(t *testing.T) {
	b := newTSBuilder(nil)
	expr, err := b.multiTypeExpr(&openapi.Schema{
		Type: openapi.Type{openapi.TypeString, openapi.TypeInteger, openapi.TypeNull},
	}, openapi.Type{openapi.TypeString, openapi.TypeInteger, openapi.TypeNull}, "schema")
	if err != nil {
		t.Fatal(err)
	}
	if expr != "null | number | string" {
		t.Fatalf("multiTypeExpr() = %q", expr)
	}
}

func TestEffectiveTypes(t *testing.T) {
	tests := []struct {
		name   string
		schema *openapi.Schema
		want   openapi.Type
	}{
		{"explicit", &openapi.Schema{Type: openapi.Type{openapi.TypeBoolean}}, openapi.Type{openapi.TypeBoolean}},
		{"properties", &openapi.Schema{Properties: map[string]*openapi.Schema{}}, openapi.Type{openapi.TypeObject}},
		{"additional properties", &openapi.Schema{AdditionalProperties: &openapi.Schema{}}, openapi.Type{openapi.TypeObject}},
		{"items", &openapi.Schema{Items: &openapi.Schema{}}, openapi.Type{openapi.TypeArray}},
		{"unknown", &openapi.Schema{}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := effectiveTypes(tt.schema); len(got) != len(tt.want) ||
				(len(got) > 0 && !strings.EqualFold(strings.Join(got, ","), strings.Join(tt.want, ","))) {
				t.Fatalf("effectiveTypes() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBaseExpr(t *testing.T) {
	b := newTSBuilder(nil)
	if got, err := b.baseExpr(&openapi.Schema{
		Type: openapi.Type{openapi.TypeString}, Enum: []any{"a", "b"},
	}, "Status", "ptr"); err != nil || got != `"a" | "b"` {
		t.Fatalf("baseExpr(enum) = %q, %v", got, err)
	}
	if got, err := b.baseExpr(&openapi.Schema{Type: openapi.Type{openapi.TypeString}}, "Text", "ptr"); err != nil || got != "string" {
		t.Fatalf("baseExpr(string) = %q, %v", got, err)
	}
	if _, err := b.baseExpr(&openapi.Schema{
		Type:  openapi.Type{openapi.TypeArray},
		Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
		Enum:  []any{"a"},
	}, "Tags", "ptr"); err == nil {
		t.Fatal("baseExpr(array enum) = nil error")
	}
}

func TestTSUnwrapNullable(t *testing.T) {
	null := &openapi.Schema{Type: openapi.Type{openapi.TypeNull}}
	text := &openapi.Schema{Type: openapi.Type{openapi.TypeString}}

	base, nullable, err := tsUnwrapNullable(&openapi.Schema{
		AnyOf: []*openapi.Schema{null, text},
	}, "ptr")
	if err != nil || !nullable || base != text {
		t.Fatalf("tsUnwrapNullable(anyOf) = %+v, %v, %v", base, err, nullable)
	}

	base, nullable, err = tsUnwrapNullable(&openapi.Schema{
		Type: openapi.Type{openapi.TypeString, openapi.TypeNull},
	}, "ptr")
	if err != nil || !nullable || len(base.Type) != 1 || base.Type[0] != openapi.TypeString {
		t.Fatalf("tsUnwrapNullable(type) = %+v, %v, %v", base, nullable, err)
	}

	base, nullable, err = tsUnwrapNullable(&openapi.Schema{
		Type: openapi.Type{openapi.TypeNull},
	}, "ptr")
	if err != nil || nullable || len(base.Type) != 1 || base.Type[0] != openapi.TypeNull {
		t.Fatalf("tsUnwrapNullable(null) = %+v, %v, %v", base, nullable, err)
	}

	if _, _, err := tsUnwrapNullable(&openapi.Schema{
		AnyOf: []*openapi.Schema{text, text},
	}, "ptr"); err == nil {
		t.Fatal("tsUnwrapNullable(non-nullable anyOf) = nil error")
	}

	if _, _, err := tsUnwrapNullable(&openapi.Schema{
		AnyOf: []*openapi.Schema{null, {Type: openapi.Type{openapi.TypeString}, Enum: []any{"a"}}},
		Enum:  []any{"b"},
	}, "ptr"); err == nil {
		t.Fatal("tsUnwrapNullable(enum conflict) = nil error")
	}

	base, nullable, err = tsUnwrapNullable(&openapi.Schema{
		AnyOf: []*openapi.Schema{null, {Type: openapi.Type{openapi.TypeString}}},
		Enum:  []any{"a"},
	}, "ptr")
	if err != nil || !nullable || len(base.Enum) != 1 || base.Enum[0] != "a" {
		t.Fatalf("tsUnwrapNullable(enum wrapper) = %+v, %v, %v", base, nullable, err)
	}
}

func TestFillDeclBareBranches(t *testing.T) {
	b := newTSBuilder(map[string]*openapi.Schema{
		"Text": {Type: openapi.Type{openapi.TypeString}},
		"Kind": {Type: openapi.Type{openapi.TypeString}, Enum: []any{"a", "b"}},
	})
	tests := []struct {
		name    string
		schema  *openapi.Schema
		want    string
		wantErr bool
	}{
		{name: "ref", schema: &openapi.Schema{Ref: "#/components/schemas/Text"}, want: "Text"},
		{name: "boolean true", schema: boolSchema(true), want: "unknown"},
		{name: "boolean false", schema: boolSchema(false), wantErr: true},
		{name: "oneOf", schema: &openapi.Schema{OneOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeString}},
			{Type: openapi.Type{openapi.TypeInteger}},
		}}, want: "string | number"},
		{name: "anyOf", schema: &openapi.Schema{AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeString}},
			{Type: openapi.Type{openapi.TypeInteger}},
		}}, want: "string | number"},
		{name: "nullable ref", schema: &openapi.Schema{AnyOf: []*openapi.Schema{
			{Ref: "#/components/schemas/Text"},
			{Type: openapi.Type{openapi.TypeNull}},
		}}, want: "Text | null"},
		{name: "nullable ref enum", schema: &openapi.Schema{
			AnyOf: []*openapi.Schema{
				{Ref: "#/components/schemas/Kind"},
				{Type: openapi.Type{openapi.TypeNull}},
			},
			Enum: []any{"a"},
		}, want: `"a" | null`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			decl := &tsDecl{Name: "X"}
			err := b.fillDeclBare(decl, tt.schema, "ptr")
			if tt.wantErr {
				if err == nil {
					t.Fatal("fillDeclBare() error = nil")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if decl.Alias != tt.want {
				t.Fatalf("fillDeclBare() = %q, want %q", decl.Alias, tt.want)
			}
		})
	}
}

func TestOneOfDiscriminatorNarrowsVariants(t *testing.T) {
	b := newTSBuilder(map[string]*openapi.Schema{
		"Cat": {
			Type: openapi.Type{openapi.TypeObject},
			Properties: map[string]*openapi.Schema{
				"kind": {Type: openapi.Type{openapi.TypeString}, Enum: []any{"cat"}},
				"name": {Type: openapi.Type{openapi.TypeString}},
			},
		},
		"Dog": {
			Type: openapi.Type{openapi.TypeObject},
			Properties: map[string]*openapi.Schema{
				"kind": {Type: openapi.Type{openapi.TypeString}, Const: "dog"},
			},
		},
	})
	decl := &tsDecl{Name: "Pet"}
	schema := &openapi.Schema{
		OneOf: []*openapi.Schema{
			{Ref: "#/components/schemas/Cat"},
			{Ref: "#/components/schemas/Dog"},
		},
		Discriminator: &openapi.Discriminator{PropertyName: "kind"},
	}
	if err := b.fillDeclBare(decl, schema, "ptr"); err != nil {
		t.Fatal(err)
	}
	want := `((Cat) & { kind: "cat" }) | ((Dog) & { kind: "dog" })`
	if decl.Alias != want {
		t.Fatalf("fillDeclBare() = %q, want %q", decl.Alias, want)
	}
}

func TestOneOfDiscriminatorParenthesizesUnionVariant(t *testing.T) {
	b := newTSBuilder(nil)
	schema := &openapi.Schema{
		OneOf: []*openapi.Schema{{
			Type: openapi.Type{openapi.TypeObject, openapi.TypeNull},
			Properties: map[string]*openapi.Schema{
				"kind": {Type: openapi.Type{openapi.TypeString}, Const: "ghost"},
			},
		}},
		Discriminator: &openapi.Discriminator{PropertyName: "kind"},
	}
	decl := &tsDecl{Name: "Pet"}
	if err := b.fillDeclBare(decl, schema, "ptr"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(decl.Alias, "| null) & { kind: \"ghost\" }") ||
		!strings.HasPrefix(decl.Alias, "((") {
		t.Fatalf("fillDeclBare() = %q, want a parenthesized union variant", decl.Alias)
	}
}

func TestFillDeclTypeBranches(t *testing.T) {
	b := newTSBuilder(nil)
	tests := []struct {
		name     string
		schema   *openapi.Schema
		nullable bool
		want     string
		wantErr  bool
	}{
		{"enum", &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Enum: []any{"a"}}, false, `"a"`, false},
		{"uint enum", &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}, Enum: []any{uint64(1), uint64(2)}}, false, "1 | 2", false},
		{"unknown", &openapi.Schema{}, false, "unknown", false},
		{"multi", &openapi.Schema{Type: openapi.Type{openapi.TypeString, openapi.TypeInteger}}, false, "number | string", false},
		{"object", &openapi.Schema{Type: openapi.Type{openapi.TypeObject}}, false, "Record<string, unknown>", false},
		{"array", &openapi.Schema{Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}}, false, "Array<string>", false},
		{"string", &openapi.Schema{Type: openapi.Type{openapi.TypeString}}, false, "string", false},
		{"string null", &openapi.Schema{Type: openapi.Type{openapi.TypeString}}, true, "string | null", false},
		{"number", &openapi.Schema{Type: openapi.Type{openapi.TypeNumber}}, false, "number", false},
		{"boolean", &openapi.Schema{Type: openapi.Type{openapi.TypeBoolean}}, false, "boolean", false},
		{"null", &openapi.Schema{Type: openapi.Type{openapi.TypeNull}}, false, "null", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			decl := &tsDecl{Name: "X"}
			err := b.fillDeclType(decl, tt.schema, tt.nullable, "ptr")
			if tt.wantErr {
				if err == nil {
					t.Fatal("fillDeclType() error = nil")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if decl.Alias != tt.want {
				t.Fatalf("fillDeclType() = %q, want %q", decl.Alias, tt.want)
			}
		})
	}
	if err := b.fillDeclType(&tsDecl{Name: "X"}, &openapi.Schema{Type: openapi.Type{"date"}}, false, "ptr"); err == nil {
		t.Fatal("fillDeclType(unsupported) = nil error")
	}
	for _, schema := range []*openapi.Schema{
		{Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}, Enum: []any{"a"}},
		{Type: openapi.Type{openapi.TypeObject}, Enum: []any{"a"}},
		{Type: openapi.Type{openapi.TypeInteger}, Enum: []any{"a"}},
		{Type: openapi.Type{openapi.TypeString}, Enum: []any{uint64(1)}},
	} {
		if err := b.fillDeclType(&tsDecl{Name: "X"}, schema, false, "ptr"); err == nil {
			t.Errorf("fillDeclType(%v, enum %v) = nil, want an enum type error", schema.Type, schema.Enum)
		}
	}
}

func TestFillObjectDeclAndLiteral(t *testing.T) {
	b := newTSBuilder(nil)
	decl := &tsDecl{Name: "Map"}
	if err := b.fillObjectDecl(decl, &openapi.Schema{
		Type:                 openapi.Type{openapi.TypeObject},
		AdditionalProperties: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
	}, false, "ptr"); err != nil {
		t.Fatal(err)
	}
	if decl.Alias != "Record<string, string>" {
		t.Fatalf("fillObjectDecl(map) = %q", decl.Alias)
	}

	decl = &tsDecl{Name: "Closed"}
	if err := b.fillObjectDecl(decl, &openapi.Schema{
		Type:                 openapi.Type{openapi.TypeObject},
		AdditionalProperties: boolSchema(false),
	}, false, "ptr"); err != nil {
		t.Fatal(err)
	}
	if decl.Alias != "Record<string, never>" {
		t.Fatalf("fillObjectDecl(closed) = %q", decl.Alias)
	}

	literal, err := b.objectLiteral(&openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"name"},
		Properties: map[string]*openapi.Schema{
			"name": {Type: openapi.Type{openapi.TypeString}},
			"note": {Type: openapi.Type{openapi.TypeString}},
		},
		AdditionalProperties: &openapi.Schema{},
	}, "Inline", "ptr")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"name: string", "note?: string", "[key: string]: unknown"} {
		if !strings.Contains(literal, want) {
			t.Fatalf("objectLiteral() missing %q:\n%s", want, literal)
		}
	}
}

func TestArrayExprAndEnums(t *testing.T) {
	b := newTSBuilder(nil)
	if got, err := b.arrayExpr(&openapi.Schema{Type: openapi.Type{openapi.TypeArray}}, "ptr"); err != nil || got != "unknown[]" {
		t.Fatalf("arrayExpr(no items) = %q, %v", got, err)
	}
	if got, err := b.arrayExpr(&openapi.Schema{Items: &openapi.Schema{
		Type: openapi.Type{openapi.TypeString},
	}}, "ptr"); err != nil || got != "Array<string>" {
		t.Fatalf("arrayExpr(items) = %q, %v", got, err)
	}

	values, err := tsEnumValues(&openapi.Schema{Enum: []any{"a", true, nil, json.Number("2"), 3, int64(4), uint64(5), 1.5}}, "ptr")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(values, ",") != `"a",true,null,2,3,4,5,1.5` {
		t.Fatalf("tsEnumValues() = %v", values)
	}
	if _, err := tsEnumValues(&openapi.Schema{Enum: []any{}}, "ptr"); err == nil {
		t.Fatal("tsEnumValues(empty) = nil error")
	}
	if _, err := tsEnumValues(&openapi.Schema{Enum: []any{map[string]any{"a": 1}}}, "ptr"); err == nil {
		t.Fatal("tsEnumValues(object) = nil error")
	}
}

func TestNullAndUnionHelpers(t *testing.T) {
	if tsNullable("string", false) != "string" || tsNullable("string", true) != "string | null" {
		t.Fatal("tsNullable mismatch")
	}
	if tsWithNull("null") != "null" || tsWithNull("string") != "string | null" {
		t.Fatal("tsWithNull mismatch")
	}
	if got := tsUnionParts([]string{"string", "string", "number"}); got != "string | number" {
		t.Fatalf("tsUnionParts() = %q", got)
	}
	if got := tsLiteralUnion([]string{`"a"`, `"b"`}, true); got != `"a" | "b" | null` {
		t.Fatalf("tsLiteralUnion() = %q", got)
	}
}

func TestTypeExpr(t *testing.T) {
	b := newTSBuilder(map[string]*openapi.Schema{
		"Text":    {Type: openapi.Type{openapi.TypeString}},
		"Numbers": {Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeNumber}}},
	})
	tests := []struct {
		name    string
		schema  *openapi.Schema
		want    string
		wantErr bool
	}{
		{"nil", nil, "unknown", false},
		{"true", boolSchema(true), "unknown", false},
		{"false", boolSchema(false), "", true},
		{"ref", &openapi.Schema{Ref: "#/components/schemas/Text"}, "Text", false},
		{"missing ref", &openapi.Schema{Ref: "#/components/schemas/Missing"}, "", true},
		{"bad ref", &openapi.Schema{Ref: "nope"}, "", true},
		{"allOf", &openapi.Schema{AllOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeBoolean}},
		}}, "boolean", false},
		{"oneOf", &openapi.Schema{OneOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeString}},
			{Ref: "#/components/schemas/Numbers"},
		}}, "string | Numbers", false},
		{"anyOf", &openapi.Schema{AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeString}},
			{Type: openapi.Type{openapi.TypeBoolean}},
		}}, "string | boolean", false},
		{"nullable anyOf", &openapi.Schema{AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeNull}},
			{Type: openapi.Type{openapi.TypeString}},
		}}, "string | null", false},
		{"enum", &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Enum: []any{"a"}}, `"a"`, false},
		{"unknown", &openapi.Schema{}, "unknown", false},
		{"object", &openapi.Schema{Type: openapi.Type{openapi.TypeObject}}, "Record<string, unknown>", false},
		{"array", &openapi.Schema{Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}}, "Array<string>", false},
		{"number", &openapi.Schema{Type: openapi.Type{openapi.TypeNumber}}, "number", false},
		{"boolean", &openapi.Schema{Type: openapi.Type{openapi.TypeBoolean}}, "boolean", false},
		{"null", &openapi.Schema{Type: openapi.Type{openapi.TypeNull}}, "null", false},
		{"unsupported", &openapi.Schema{Type: openapi.Type{"date"}}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := b.typeExpr(tt.schema, "Inline", "ptr")
			if tt.wantErr {
				if err == nil {
					t.Fatal("typeExpr() error = nil")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("typeExpr() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMethodTypeExprQualifiesModels(t *testing.T) {
	b := newTSBuilder(map[string]*openapi.Schema{
		"Text": {Type: openapi.Type{openapi.TypeString}},
	})
	got, err := b.methodTypeExpr(&openapi.Schema{Ref: "#/components/schemas/Text"}, "Inline", "ptr", engine.DirInput)
	if err != nil {
		t.Fatal(err)
	}
	if got != "Models.Text" {
		t.Fatalf("methodTypeExpr() = %q, want Models.Text", got)
	}
}
