package clientgen

import (
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func TestDirectionVisitBranches(t *testing.T) {
	target := &openapi.Schema{Type: openapi.Type{openapi.TypeObject}}
	components := map[string]*openapi.Schema{"Target": target}
	tests := []struct {
		name   string
		schema *openapi.Schema
	}{
		{name: "ref", schema: &openapi.Schema{Ref: "#/components/schemas/Target"}},
		{name: "property", schema: &openapi.Schema{Properties: map[string]*openapi.Schema{
			"target": {Ref: "#/components/schemas/Target"},
		}}},
		{name: "items", schema: &openapi.Schema{Items: &openapi.Schema{Ref: "#/components/schemas/Target"}}},
		{name: "additional properties", schema: &openapi.Schema{AdditionalProperties: &openapi.Schema{Ref: "#/components/schemas/Target"}}},
		{name: "allOf", schema: &openapi.Schema{AllOf: []*openapi.Schema{{Ref: "#/components/schemas/Target"}}}},
		{name: "anyOf", schema: &openapi.Schema{AnyOf: []*openapi.Schema{{Ref: "#/components/schemas/Target"}}}},
		{name: "oneOf", schema: &openapi.Schema{OneOf: []*openapi.Schema{{Ref: "#/components/schemas/Target"}}}},
		{name: "not", schema: &openapi.Schema{Not: &openapi.Schema{Ref: "#/components/schemas/Target"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			analysis := &directionAnalysis{
				components: components,
				usage:      make(map[string]componentUsage),
				visited:    make(map[usageKey]bool),
			}
			if err := analysis.visit(tt.schema, dirInput, 0); err != nil {
				t.Fatal(err)
			}
			if !analysis.usage["Target"].input {
				t.Fatalf("usage = %+v", analysis.usage)
			}
		})
	}

	analysis := &directionAnalysis{
		components: components,
		usage:      make(map[string]componentUsage),
		visited:    make(map[usageKey]bool),
	}
	if err := analysis.visit(nil, dirInput, 0); err != nil {
		t.Fatal(err)
	}
	if err := analysis.visit(&openapi.Schema{}, dirInput, maxSchemaDepth+1); err == nil {
		t.Fatal("deep schema succeeded")
	}
	if err := analysis.visit(&openapi.Schema{Ref: "#/components/schemas/Missing"}, dirInput, 0); err == nil {
		t.Fatal("missing reference succeeded")
	}
	if err := analysis.visit(&openapi.Schema{Ref: "other#/X"}, dirInput, 0); err == nil {
		t.Fatal("invalid reference succeeded")
	}
}

func TestAnalyzeDirectionsErrors(t *testing.T) {
	api := &apiIR{Operations: []*operationIR{{
		Parameters: []*parameterIR{{Schema: &openapi.Schema{Ref: "#/components/schemas/Missing"}}},
	}}}
	if _, _, err := analyzeDirections(api); err == nil {
		t.Fatal("missing parameter reference succeeded")
	}

	api = &apiIR{Operations: []*operationIR{{
		RequestBody: &requestBodyIR{Kind: bodyJSON, Schema: &openapi.Schema{Ref: "other#/X"}},
	}}}
	if _, _, err := analyzeDirections(api); err == nil {
		t.Fatal("invalid body reference succeeded")
	}
}

func TestSchemaHasDirectionalInline(t *testing.T) {
	tests := []struct {
		name   string
		schema *openapi.Schema
		want   bool
	}{
		{name: "nil", schema: nil},
		{name: "read only", schema: &openapi.Schema{ReadOnly: true}, want: true},
		{name: "write only", schema: &openapi.Schema{WriteOnly: true}, want: true},
		{name: "property", schema: &openapi.Schema{Properties: map[string]*openapi.Schema{
			"id": {ReadOnly: true},
		}}, want: true},
		{name: "items", schema: &openapi.Schema{Items: &openapi.Schema{WriteOnly: true}}, want: true},
		{name: "additional", schema: &openapi.Schema{AdditionalProperties: &openapi.Schema{ReadOnly: true}}, want: true},
		{name: "not", schema: &openapi.Schema{Not: &openapi.Schema{WriteOnly: true}}, want: true},
		{name: "allOf", schema: &openapi.Schema{AllOf: []*openapi.Schema{{ReadOnly: true}}}, want: true},
		{name: "anyOf", schema: &openapi.Schema{AnyOf: []*openapi.Schema{{WriteOnly: true}}}, want: true},
		{name: "oneOf", schema: &openapi.Schema{OneOf: []*openapi.Schema{{ReadOnly: true}}}, want: true},
		{name: "plain", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := schemaHasDirectionalInline(tt.schema, 0); got != tt.want {
				t.Fatalf("schemaHasDirectionalInline() = %v, want %v", got, tt.want)
			}
		})
	}
	if schemaHasDirectionalInline(&openapi.Schema{ReadOnly: true}, maxSchemaDepth+1) {
		t.Fatal("deep schema reported directional")
	}
}

func TestSchemaReferencesDirectional(t *testing.T) {
	directional := map[string]bool{"Target": true}
	tests := []struct {
		name   string
		schema *openapi.Schema
	}{
		{name: "ref", schema: &openapi.Schema{Ref: "#/components/schemas/Target"}},
		{name: "property", schema: &openapi.Schema{Properties: map[string]*openapi.Schema{
			"target": {Ref: "#/components/schemas/Target"},
		}}},
		{name: "items", schema: &openapi.Schema{Items: &openapi.Schema{Ref: "#/components/schemas/Target"}}},
		{name: "additional", schema: &openapi.Schema{AdditionalProperties: &openapi.Schema{Ref: "#/components/schemas/Target"}}},
		{name: "not", schema: &openapi.Schema{Not: &openapi.Schema{Ref: "#/components/schemas/Target"}}},
		{name: "allOf", schema: &openapi.Schema{AllOf: []*openapi.Schema{{Ref: "#/components/schemas/Target"}}}},
		{name: "anyOf", schema: &openapi.Schema{AnyOf: []*openapi.Schema{{Ref: "#/components/schemas/Target"}}}},
		{name: "oneOf", schema: &openapi.Schema{OneOf: []*openapi.Schema{{Ref: "#/components/schemas/Target"}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !schemaReferencesDirectional(tt.schema, directional, 0) {
				t.Fatal("reference not reported")
			}
		})
	}
	if schemaReferencesDirectional(&openapi.Schema{Ref: "other#/X"}, directional, 0) {
		t.Fatal("invalid reference reported")
	}
	if schemaReferencesDirectional(nil, directional, 0) {
		t.Fatal("nil schema reported")
	}
	if schemaReferencesDirectional(&openapi.Schema{Ref: "#/components/schemas/Target"}, directional, maxSchemaDepth+1) {
		t.Fatal("deep schema reported")
	}
}

func TestComputeDirectional(t *testing.T) {
	components := map[string]*openapi.Schema{
		"Target": {Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
			"id": {ReadOnly: true},
		}},
		"Alias": {Ref: "#/components/schemas/Target"},
		"Loop":  {Ref: "#/components/schemas/Loop"},
	}
	directional := computeDirectional(components)
	if !directional["Target"] || !directional["Alias"] || directional["Loop"] {
		t.Fatalf("directional = %v", directional)
	}
}
