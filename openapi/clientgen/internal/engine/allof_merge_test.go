package engine

import (
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func TestMergeAllOfDuplicateUnionProperty(t *testing.T) {
	note := &openapi.Schema{AnyOf: []*openapi.Schema{
		{Type: openapi.Type{openapi.TypeString}},
		{Type: openapi.Type{openapi.TypeNull}},
	}}
	components := map[string]*openapi.Schema{
		"Note": note,
		"A": {Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
			"note": {Ref: "#/components/schemas/Note"},
		}},
		"B": {Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
			"note": {Ref: "#/components/schemas/Note"},
		}},
	}
	merged, err := MergeAllOf(&openapi.Schema{AllOf: []*openapi.Schema{
		{Ref: "#/components/schemas/A"},
		{Ref: "#/components/schemas/B"},
	}}, components, "ptr")
	if err != nil {
		t.Fatalf("MergeAllOf() error = %v", err)
	}
	if merged.Properties["note"] == nil {
		t.Fatal("duplicate note property was dropped")
	}
}

func TestMergeAllOfNil(t *testing.T) {
	merged, err := MergeAllOf(nil, nil, "schema")
	if err != nil || merged != nil {
		t.Fatalf("MergeAllOf(nil) = %v, %v", merged, err)
	}
	schema := &openapi.Schema{Type: openapi.Type{openapi.TypeString}}
	merged, err = MergeAllOf(schema, nil, "schema")
	if err != nil || merged != schema {
		t.Fatalf("MergeAllOf(plain) = %v, %v", merged, err)
	}
}

func TestMergeSchemaIntoValues(t *testing.T) {
	property := &openapi.Schema{Type: openapi.Type{openapi.TypeString}}
	additional := &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}
	item := &openapi.Schema{Type: openapi.Type{openapi.TypeBoolean}}
	src := &openapi.Schema{
		Title:                "title",
		Description:          "description",
		Format:               "uuid",
		Pattern:              "^a",
		ContentEncoding:      "base64",
		ContentMediaType:     "application/octet-stream",
		Deprecated:           true,
		UniqueItems:          true,
		Enum:                 []any{"a"},
		Const:                "a",
		Default:              "a",
		Examples:             []any{"a"},
		Minimum:              new(1.5),
		Maximum:              new(9.5),
		ExclusiveMinimum:     new(1.0),
		ExclusiveMaximum:     new(9.0),
		MultipleOf:           new(0.5),
		MinLength:            new(1),
		MaxLength:            new(9),
		MinItems:             new(2),
		MaxItems:             new(8),
		MinProperties:        new(3),
		MaxProperties:        new(7),
		Required:             []string{"b", "a"},
		Properties:           map[string]*openapi.Schema{"a": property},
		AdditionalProperties: additional,
		Items:                item,
	}

	dst := &openapi.Schema{}
	if err := mergeSchemaInto(dst, src, nil, "schema", 0); err != nil {
		t.Fatal(err)
	}
	if dst.Title != src.Title || dst.Description != src.Description ||
		dst.Format != src.Format || dst.Pattern != src.Pattern ||
		dst.ContentEncoding != src.ContentEncoding ||
		dst.ContentMediaType != src.ContentMediaType {
		t.Fatalf("strings = %+v", dst)
	}
	if !dst.Deprecated || !dst.UniqueItems {
		t.Fatalf("flags = %+v", dst)
	}
	if len(dst.Enum) != 1 || dst.Enum[0] != "a" || dst.Const != "a" ||
		dst.Default != "a" || len(dst.Examples) != 1 {
		t.Fatalf("values = %+v", dst)
	}
	if *dst.Minimum != 1.5 || *dst.Maximum != 9.5 ||
		*dst.ExclusiveMinimum != 1.0 || *dst.ExclusiveMaximum != 9.0 ||
		*dst.MultipleOf != 0.5 {
		t.Fatalf("numbers = %+v", dst)
	}
	if *dst.MinLength != 1 || *dst.MaxLength != 9 || *dst.MinItems != 2 ||
		*dst.MaxItems != 8 || *dst.MinProperties != 3 || *dst.MaxProperties != 7 {
		t.Fatalf("ints = %+v", dst)
	}
	if strings.Join(dst.Required, ",") != "a,b" {
		t.Fatalf("required = %v", dst.Required)
	}
	if dst.Properties["a"] != property || dst.AdditionalProperties != additional || dst.Items != item {
		t.Fatalf("nested = %+v", dst)
	}

	// A second merge of equal values succeeds and keeps the same data.
	if err := mergeSchemaInto(dst, src, nil, "schema", 0); err != nil {
		t.Fatal(err)
	}

	dst2 := &openapi.Schema{Enum: []any{"a", "b"}}
	if err := mergeSchemaInto(dst2, &openapi.Schema{Enum: []any{"b", "c"}}, nil, "schema", 0); err != nil {
		t.Fatal(err)
	}
	if len(dst2.Enum) != 1 || dst2.Enum[0] != "b" {
		t.Fatalf("enum intersection = %v", dst2.Enum)
	}
}

func TestMergeSchemaIntoUpdates(t *testing.T) {
	existing := &openapi.Schema{Type: openapi.Type{openapi.TypeString}, MaxLength: new(50)}
	problem := &openapi.Schema{Type: openapi.Type{openapi.TypeString}, MinLength: new(2)}
	dst := &openapi.Schema{}
	src := &openapi.Schema{
		Type:                 openapi.Type{openapi.TypeObject},
		Required:             []string{"b"},
		Properties:           map[string]*openapi.Schema{"name": problem},
		AdditionalProperties: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
		Items:                &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
	}
	if err := mergeSchemaInto(dst, src, nil, "schema", 0); err != nil {
		t.Fatal(err)
	}
	src2 := &openapi.Schema{
		Required: []string{"a"},
		Properties: map[string]*openapi.Schema{
			"name": existing,
		},
		AdditionalProperties: &openapi.Schema{MaxLength: new(10)},
		Items:                &openapi.Schema{MinLength: new(1)},
	}
	if err := mergeSchemaInto(dst, src2, nil, "schema", 0); err != nil {
		t.Fatal(err)
	}
	if strings.Join(dst.Required, ",") != "a,b" {
		t.Fatalf("required = %v", dst.Required)
	}
	merged := dst.Properties["name"]
	if merged == nil || merged.MaxLength == nil || *merged.MaxLength != 50 ||
		merged.MinLength == nil || *merged.MinLength != 2 {
		t.Fatalf("merged property = %+v", merged)
	}
	if dst.AdditionalProperties.MaxLength == nil || *dst.AdditionalProperties.MaxLength != 10 {
		t.Fatalf("additional = %+v", dst.AdditionalProperties)
	}
	if dst.Items.MinLength == nil || *dst.Items.MinLength != 1 {
		t.Fatalf("items = %+v", dst.Items)
	}
}

func TestMergeSchemaIntoConflicts(t *testing.T) {
	tests := []struct {
		name string
		dst  *openapi.Schema
		src  *openapi.Schema
		want string
	}{
		{name: "type", dst: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}, src: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}, want: "type"},
		{name: "title", dst: &openapi.Schema{Title: "a"}, src: &openapi.Schema{Title: "b"}, want: "title"},
		{name: "description", dst: &openapi.Schema{Description: "a"}, src: &openapi.Schema{Description: "b"}, want: "description"},
		{name: "format", dst: &openapi.Schema{Format: "a"}, src: &openapi.Schema{Format: "b"}, want: "format"},
		{name: "pattern", dst: &openapi.Schema{Pattern: "a"}, src: &openapi.Schema{Pattern: "b"}, want: "pattern"},
		{name: "encoding", dst: &openapi.Schema{ContentEncoding: "a"}, src: &openapi.Schema{ContentEncoding: "b"}, want: "contentEncoding"},
		{name: "media type", dst: &openapi.Schema{ContentMediaType: "a"}, src: &openapi.Schema{ContentMediaType: "b"}, want: "contentMediaType"},
		{name: "enum", dst: &openapi.Schema{Enum: []any{"a"}}, src: &openapi.Schema{Enum: []any{"b"}}, want: "enum"},
		{name: "const", dst: &openapi.Schema{Const: "a"}, src: &openapi.Schema{Const: "b"}, want: "const"},
		{name: "minimum", dst: &openapi.Schema{Minimum: new(1.0)}, src: &openapi.Schema{Minimum: new(2.0)}, want: "minimum"},
		{name: "maximum", dst: &openapi.Schema{Maximum: new(1.0)}, src: &openapi.Schema{Maximum: new(2.0)}, want: "maximum"},
		{name: "exclusive minimum", dst: &openapi.Schema{ExclusiveMinimum: new(1.0)}, src: &openapi.Schema{ExclusiveMinimum: new(2.0)}, want: "exclusiveMinimum"},
		{name: "exclusive maximum", dst: &openapi.Schema{ExclusiveMaximum: new(1.0)}, src: &openapi.Schema{ExclusiveMaximum: new(2.0)}, want: "exclusiveMaximum"},
		{name: "multiple of", dst: &openapi.Schema{MultipleOf: new(1.0)}, src: &openapi.Schema{MultipleOf: new(2.0)}, want: "multipleOf"},
		{name: "min length", dst: &openapi.Schema{MinLength: new(1)}, src: &openapi.Schema{MinLength: new(2)}, want: "minLength"},
		{name: "max length", dst: &openapi.Schema{MaxLength: new(1)}, src: &openapi.Schema{MaxLength: new(2)}, want: "maxLength"},
		{name: "min items", dst: &openapi.Schema{MinItems: new(1)}, src: &openapi.Schema{MinItems: new(2)}, want: "minItems"},
		{name: "max items", dst: &openapi.Schema{MaxItems: new(1)}, src: &openapi.Schema{MaxItems: new(2)}, want: "maxItems"},
		{name: "min properties", dst: &openapi.Schema{MinProperties: new(1)}, src: &openapi.Schema{MinProperties: new(2)}, want: "minProperties"},
		{name: "max properties", dst: &openapi.Schema{MaxProperties: new(1)}, src: &openapi.Schema{MaxProperties: new(2)}, want: "maxProperties"},
		{name: "anyOf", dst: &openapi.Schema{}, src: &openapi.Schema{AnyOf: []*openapi.Schema{{}}}, want: "not supported"},
		{name: "oneOf", dst: &openapi.Schema{}, src: &openapi.Schema{OneOf: []*openapi.Schema{{}}}, want: "not supported"},
		{name: "not", dst: &openapi.Schema{}, src: &openapi.Schema{Not: &openapi.Schema{}}, want: "not supported"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := mergeSchemaInto(tt.dst, tt.src, nil, "schema", 0)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("mergeSchemaInto() = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestMergeSchemaIntoNilAndDepth(t *testing.T) {
	if err := mergeSchemaInto(&openapi.Schema{}, nil, nil, "schema", 0); err != nil {
		t.Fatal(err)
	}
	err := mergeSchemaInto(&openapi.Schema{}, &openapi.Schema{}, nil, "schema", MaxSchemaDepth+1)
	if err == nil || !strings.Contains(err.Error(), "too deeply") {
		t.Fatalf("depth error = %v", err)
	}
}

func TestMergeSchemaPair(t *testing.T) {
	first := &openapi.Schema{Type: openapi.Type{openapi.TypeString}}
	second := &openapi.Schema{MinLength: new(1)}
	if got, err := mergeSchemaPair(nil, second, nil, "schema", 0); err != nil || got != second {
		t.Fatalf("nil first = %v, %v", got, err)
	}
	if got, err := mergeSchemaPair(first, nil, nil, "schema", 0); err != nil || got != first {
		t.Fatalf("nil second = %v, %v", got, err)
	}
	if _, err := mergeSchemaPair(first, second, nil, "schema", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := mergeSchemaPair(
		&openapi.Schema{Ref: "#/components/schemas/Missing"},
		second,
		nil,
		"schema",
		0,
	); err == nil {
		t.Fatal("missing reference succeeded")
	}
}

func TestFlattenSchemaErrors(t *testing.T) {
	if _, err := flattenSchema(nil, nil, "schema", 0, map[string]bool{}); err == nil {
		t.Fatal("nil schema succeeded")
	}
	if _, err := flattenSchema(&openapi.Schema{}, nil, "schema", MaxSchemaDepth+1, map[string]bool{}); err == nil {
		t.Fatal("deep schema succeeded")
	}
	if _, err := flattenSchema(&openapi.Schema{Ref: "other.json#/X"}, nil, "schema", 0, map[string]bool{}); err == nil {
		t.Fatal("unsupported reference succeeded")
	}
	if _, err := flattenSchema(&openapi.Schema{Ref: "#/components/schemas/Missing"}, nil, "schema", 0, map[string]bool{}); err == nil {
		t.Fatal("missing reference succeeded")
	}
	components := map[string]*openapi.Schema{
		"Loop": {Ref: "#/components/schemas/Loop"},
	}
	if _, err := MergeAllOf(&openapi.Schema{AllOf: []*openapi.Schema{{Ref: "#/components/schemas/Loop"}}}, components, "schema"); err == nil {
		t.Fatal("reference cycle succeeded")
	}
	if _, err := MergeAllOf(&openapi.Schema{AllOf: []*openapi.Schema{nil}}, nil, "schema"); err == nil {
		t.Fatal("nil allOf member succeeded")
	}
}
