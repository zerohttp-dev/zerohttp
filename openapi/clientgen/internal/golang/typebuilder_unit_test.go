package golang

import (
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

func TestBuildDirection(t *testing.T) {
	tb := newTypeBuilder(nil, false)
	tb.variants = map[string]bool{"Variant": true}
	tb.usage = map[string]engine.ComponentUsage{
		"Variant": {Input: true, Output: true},
		"Input":   {Input: true},
		"Output":  {Output: true},
		"None":    {},
	}
	tests := map[string]engine.Direction{
		"Variant": engine.DirNone,
		"Input":   engine.DirInput,
		"Output":  engine.DirOutput,
		"None":    engine.DirNone,
	}
	for component, want := range tests {
		if got := tb.buildDirection(component); got != want {
			t.Errorf("buildDirection(%q) = %v, want %v", component, got, want)
		}
	}
}

func TestNameKey(t *testing.T) {
	tb := newTypeBuilder(nil, false)
	key, err := tb.nameKey("Plain", engine.DirNone)
	if err != nil || key != (goNameKey{component: "Plain", direction: engine.DirNone}) {
		t.Fatalf("plain key = %+v, %v", key, err)
	}
	tb.variants = map[string]bool{"Mixed": true}
	if _, err := tb.nameKey("Mixed", engine.DirNone); err == nil {
		t.Fatal("directionless variant key succeeded")
	}
	key, err = tb.nameKey("Mixed", engine.DirOutput)
	if err != nil || key.direction != engine.DirOutput {
		t.Fatalf("variant key = %+v, %v", key, err)
	}
}

func TestConfigureDirections(t *testing.T) {
	components := map[string]*openapi.Schema{
		"A": {Type: openapi.Type{openapi.TypeObject}},
		"B": {Type: openapi.Type{openapi.TypeObject}},
	}
	tb := newTypeBuilder(components, false)
	if err := tb.configureDirections(
		map[string]engine.ComponentUsage{"A": {Input: true, Output: true}},
		map[string]bool{"A": true},
	); err != nil {
		t.Fatal(err)
	}
	if tb.reserved[goNameKey{component: "A", direction: engine.DirInput}] != "AInput" ||
		tb.reserved[goNameKey{component: "A", direction: engine.DirOutput}] != "AOutput" ||
		tb.reserved[goNameKey{component: "B", direction: engine.DirNone}] != "B" {
		t.Fatalf("reserved = %+v", tb.reserved)
	}

	tb = newTypeBuilder(components, false)
	tb.names["AInput"] = "taken"
	if err := tb.configureDirections(nil, map[string]bool{"A": true}); err == nil {
		t.Fatal("input name collision succeeded")
	}

	tb = newTypeBuilder(components, false)
	tb.names["B"] = "taken"
	if err := tb.configureDirections(nil, nil); err == nil {
		t.Fatal("component name collision succeeded")
	}
}

func TestReserveComponents(t *testing.T) {
	tb := newTypeBuilder(map[string]*openapi.Schema{
		"Client": {Type: openapi.Type{openapi.TypeObject}},
	}, false)
	if err := tb.reserveComponents(); err == nil {
		t.Fatal("reserved name collision succeeded")
	}
	tb = newTypeBuilder(map[string]*openapi.Schema{
		"User": {Type: openapi.Type{openapi.TypeObject}},
	}, false)
	if err := tb.reserveComponents(); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureNamedDir(t *testing.T) {
	tb := newTypeBuilder(nil, false)
	if _, err := tb.ensureNamedDir("Missing", "schema", engine.DirNone); err == nil {
		t.Fatal("missing component succeeded")
	}

	tb = newTypeBuilder(map[string]*openapi.Schema{
		"Account": {Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
			"id": {Type: openapi.Type{openapi.TypeString}},
		}},
	}, false)
	tb.variants = map[string]bool{"Account": true}
	if _, err := tb.ensureNamedDir("Account", "schema", engine.DirNone); err == nil {
		t.Fatal("directionless variant succeeded")
	}
	name, err := tb.ensureNamedDir("Account", "schema", engine.DirInput)
	if err != nil || name != "AccountInput" {
		t.Fatalf("variant name = %q, %v", name, err)
	}
	if tb.types[name] == nil || tb.types[name].Kind != typeStruct {
		t.Fatalf("variant type = %+v", tb.types[name])
	}
}

func TestEnsureNamedDirAliasCycle(t *testing.T) {
	tb := newTypeBuilder(map[string]*openapi.Schema{
		"A": {Ref: "#/components/schemas/B"},
		"B": {Ref: "#/components/schemas/A"},
	}, false)
	if _, err := tb.ensureNamedDir("A", "schema", engine.DirNone); err == nil || !strings.Contains(err.Error(), "alias cycle") {
		t.Fatalf("alias cycle = %v", err)
	}
}

func TestGoTypeDirErrors(t *testing.T) {
	components := map[string]*openapi.Schema{
		"String": {Type: openapi.Type{openapi.TypeString}},
	}
	tests := []struct {
		name   string
		schema *openapi.Schema
		want   string
	}{
		{name: "allOf", schema: &openapi.Schema{AllOf: []*openapi.Schema{{Ref: "#/components/schemas/Missing"}}}, want: "missing component"},
		{name: "ref enum", schema: &openapi.Schema{Ref: "#/components/schemas/String", Enum: []any{"a"}}, want: "enums next to $ref"},
		{name: "unconstrained", schema: &openapi.Schema{}, want: "unconstrained"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tb := newTypeBuilder(components, false)
			if _, err := tb.goTypeDir(tt.schema, "Value", "schema", engine.DirNone); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("goTypeDir() = %v, want %q", err, tt.want)
			}
		})
	}

	tb := newTypeBuilder(nil, true)
	if got, err := tb.goTypeDir(nil, "Value", "schema", engine.DirNone); err != nil || got != "json.RawMessage" {
		t.Fatalf("allowAny = %q, %v", got, err)
	}
	tb = newTypeBuilder(nil, false)
	if _, err := tb.goTypeDir(nil, "Value", "schema", engine.DirNone); err == nil {
		t.Fatal("nil schema succeeded")
	}
}

func TestGoTypeBaseDir(t *testing.T) {
	tests := []struct {
		name   string
		schema *openapi.Schema
		want   string
	}{
		{name: "string", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}, want: "string"},
		{name: "bytes", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "byte"}, want: "[]byte"},
		{name: "date", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "date-time"}, want: "time.Time"},
		{name: "int32", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}, Format: "int32"}, want: "int32"},
		{name: "float", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeNumber}, Format: "float"}, want: "float32"},
		{name: "bool", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeBoolean}}, want: "bool"},
		{name: "array string", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}}, want: "[]string"},
		{
			name: "map typed",
			schema: &openapi.Schema{
				Type:                 openapi.Type{openapi.TypeObject},
				AdditionalProperties: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
			},
			want: "map[string]string",
		},
		{
			name: "object",
			schema: &openapi.Schema{Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
				"id": {Type: openapi.Type{openapi.TypeString}},
			}},
			want: "Value",
		},
		{
			name:   "enum string",
			schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Enum: []any{"a"}},
			want:   "Value",
		},
		{
			name:   "enum int32",
			schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}, Format: "int32", Enum: []any{1}},
			want:   "Value",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tb := newTypeBuilder(nil, false)
			got, err := tb.goTypeBaseDir(tt.schema, "Value", "schema", engine.DirNone)
			if err != nil || got != tt.want {
				t.Fatalf("goTypeBaseDir() = %q, %v, want %q", got, err, tt.want)
			}
		})
	}

	tb := newTypeBuilder(nil, true)
	if got, err := tb.goTypeBaseDir(
		&openapi.Schema{Type: openapi.Type{openapi.TypeArray}}, "Value", "schema", engine.DirNone,
	); err != nil || got != "[]json.RawMessage" {
		t.Fatalf("allowAny array = %q, %v", got, err)
	}
	if got, err := tb.goTypeBaseDir(
		&openapi.Schema{Type: openapi.Type{openapi.TypeObject}}, "Value", "schema", engine.DirNone,
	); err != nil || got != "map[string]json.RawMessage" {
		t.Fatalf("allowAny object = %q, %v", got, err)
	}

	tb = newTypeBuilder(nil, false)
	if _, err := tb.goTypeBaseDir(&openapi.Schema{AllOf: []*openapi.Schema{{Ref: "#/components/schemas/Missing"}}}, "Value", "schema", engine.DirNone); err == nil {
		t.Fatal("allOf error succeeded")
	}
	if _, err := tb.goTypeBaseDir(&openapi.Schema{Ref: "#/components/schemas/String", Enum: []any{"a"}}, "Value", "schema", engine.DirNone); err == nil {
		t.Fatal("ref enum succeeded")
	}
	if _, err := tb.goTypeBaseDir(&openapi.Schema{Enum: []any{"a"}}, "Value", "schema", engine.DirNone); err == nil {
		t.Fatal("untyped enum succeeded")
	}
	if _, err := tb.goTypeBaseDir(&openapi.Schema{Type: openapi.Type{openapi.TypeInteger}, Enum: []any{"a"}}, "Value", "schema", engine.DirNone); err == nil {
		t.Fatal("bad enum value succeeded")
	}
	if _, err := tb.goTypeBaseDir(&openapi.Schema{
		Type:                 openapi.Type{openapi.TypeObject},
		AdditionalProperties: &openapi.Schema{Description: "arbitrary"},
	}, "Value", "schema", engine.DirNone); err == nil {
		t.Fatal("unconstrained map value succeeded")
	}
}

func TestAdditionalValueType(t *testing.T) {
	tb := newTypeBuilder(nil, false)
	if got, err := tb.additionalValueType(nil, "Value", "schema", engine.DirNone); err != nil || got != "json.RawMessage" {
		t.Fatalf("empty = %q, %v", got, err)
	}
	if got, err := tb.additionalValueType(&openapi.Schema{}, "Value", "schema", engine.DirNone); err != nil || got != "json.RawMessage" {
		t.Fatalf("empty struct = %q, %v", got, err)
	}
	if _, err := tb.additionalValueType(&openapi.Schema{}, "Value", "schema", engine.DirNone); err != nil {
		t.Fatal(err)
	}
	if _, err := tb.additionalValueType(&openapi.Schema{Type: openapi.Type{openapi.TypeString}}, "Value", "schema", engine.DirNone); err != nil {
		t.Fatal(err)
	}
}

func TestUniqueFieldName(t *testing.T) {
	fields := []fieldIR{{Name: "AdditionalProperties"}}
	if got := uniqueFieldName("AdditionalProperties", fields); got != "AdditionalProperties2" {
		t.Fatalf("collision = %q", got)
	}
	if got := uniqueFieldName("Other", nil); got != "Other" {
		t.Fatalf("plain = %q", got)
	}
}

func TestUniqueInlineName(t *testing.T) {
	tb := newTypeBuilder(nil, false)
	if got := tb.uniqueInlineName("", "schema"); got != "Value" {
		t.Fatalf("empty hint = %q", got)
	}
	if got := tb.uniqueInlineName("Value", "schema"); got != "Value2" {
		t.Fatalf("collision = %q", got)
	}
}

func TestRefTypeDirErrors(t *testing.T) {
	tb := newTypeBuilder(map[string]*openapi.Schema{
		"Account": {Type: openapi.Type{openapi.TypeObject}},
	}, false)
	if _, err := tb.refTypeDir("other#/X", "schema", engine.DirNone); err == nil {
		t.Fatal("invalid reference succeeded")
	}
	tb.variants = map[string]bool{"Account": true}
	if _, err := tb.refTypeDir("#/components/schemas/Account", "schema", engine.DirNone); err == nil {
		t.Fatal("directionless variant succeeded")
	}
	tb = newTypeBuilder(map[string]*openapi.Schema{
		"Account": {Type: openapi.Type{openapi.TypeObject}},
	}, false)
	if _, err := tb.ensureNamedDir("Account", "schema", engine.DirNone); err != nil {
		t.Fatal(err)
	}
	tb.filling[goNameKey{component: "Account", direction: engine.DirNone}] = true
	got, err := tb.refTypeDir("#/components/schemas/Account", "schema", engine.DirNone)
	if err != nil || got != "*Account" {
		t.Fatalf("recursive reference = %q, %v", got, err)
	}
}

func TestSchemaIsNullable(t *testing.T) {
	if schemaIsNullable(nil) {
		t.Fatal("nil schema is nullable")
	}
	if !schemaIsNullable(&openapi.Schema{Type: openapi.Type{openapi.TypeString, openapi.TypeNull}}) {
		t.Fatal("type union is not nullable")
	}
	if !schemaIsNullable(&openapi.Schema{AnyOf: []*openapi.Schema{
		{Type: openapi.Type{openapi.TypeString}},
		{Type: openapi.Type{openapi.TypeNull}},
	}}) {
		t.Fatal("right anyOf is not nullable")
	}
	if schemaIsNullable(&openapi.Schema{AnyOf: []*openapi.Schema{
		{Type: openapi.Type{openapi.TypeString}},
		{Type: openapi.Type{openapi.TypeInteger}},
	}}) {
		t.Fatal("non-null anyOf is nullable")
	}
}
