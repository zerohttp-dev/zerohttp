package engine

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
				usage:      make(map[string]ComponentUsage),
				visited:    make(map[usageKey]bool),
			}
			if err := analysis.visit(tt.schema, DirInput, 0, "ptr"); err != nil {
				t.Fatal(err)
			}
			if !analysis.usage["Target"].Input {
				t.Fatalf("usage = %+v", analysis.usage)
			}
		})
	}

	analysis := &directionAnalysis{
		components: components,
		usage:      make(map[string]ComponentUsage),
		visited:    make(map[usageKey]bool),
	}
	if err := analysis.visit(nil, DirInput, 0, "ptr"); err != nil {
		t.Fatal(err)
	}
	if err := analysis.visit(&openapi.Schema{}, DirInput, MaxSchemaDepth+1, "ptr"); err == nil {
		t.Fatal("deep schema succeeded")
	}
	if err := analysis.visit(&openapi.Schema{Ref: "#/components/schemas/Missing"}, DirInput, 0, "ptr"); err == nil {
		t.Fatal("missing reference succeeded")
	}
	if err := analysis.visit(&openapi.Schema{Ref: "other#/X"}, DirInput, 0, "ptr"); err == nil {
		t.Fatal("invalid reference succeeded")
	}
}

func TestAnalyzeDirectionsVisitsStreamResponses(t *testing.T) {
	api := &API{
		Components: map[string]*openapi.Schema{
			"Event": {
				Type: openapi.Type{openapi.TypeObject},
				Properties: map[string]*openapi.Schema{
					"id":   {ReadOnly: true},
					"name": {Type: openapi.Type{openapi.TypeString}},
				},
			},
		},
		Operations: []*Operation{{
			RequestBody: &RequestBody{
				Kind:   BodyJSON,
				Schema: &openapi.Schema{Ref: "#/components/schemas/Event"},
			},
			Successes: []*Response{{
				Kind:   ResponseStream,
				Schema: &openapi.Schema{Ref: "#/components/schemas/Event"},
			}},
		}},
	}
	usage, variants, err := AnalyzeDirections(api)
	if err != nil {
		t.Fatal(err)
	}
	if !usage["Event"].Input || !usage["Event"].Output {
		t.Fatalf("usage = %+v, want input and output", usage)
	}
	if !variants["Event"] {
		t.Fatal("SSE response did not create an output variant")
	}
}

func TestDirectionVisitRefSiblingAllOf(t *testing.T) {
	components := map[string]*openapi.Schema{
		"Base": {Type: openapi.Type{openapi.TypeObject}},
		"Extra": {
			Type: openapi.Type{openapi.TypeObject},
			Properties: map[string]*openapi.Schema{
				"secret": {WriteOnly: true},
			},
		},
	}
	schema := &openapi.Schema{
		Ref:   "#/components/schemas/Base",
		AllOf: []*openapi.Schema{{Ref: "#/components/schemas/Extra"}},
	}
	analysis := &directionAnalysis{
		components: components,
		usage:      make(map[string]ComponentUsage),
		visited:    make(map[usageKey]bool),
	}
	if err := analysis.visit(schema, DirInput, 0, "ptr"); err != nil {
		t.Fatal(err)
	}
	if !analysis.usage["Base"].Input || !analysis.usage["Extra"].Input {
		t.Fatalf("usage = %+v, want Base and Extra input", analysis.usage)
	}
	if !schemaReferencesDirectional(schema, computeDirectional(components), 0) {
		t.Fatal("allOf sibling of a $ref was not treated as directional")
	}
}

func TestAnalyzeDirectionsErrors(t *testing.T) {
	api := &API{Operations: []*Operation{{
		Parameters: []*Parameter{{Schema: &openapi.Schema{Ref: "#/components/schemas/Missing"}}},
	}}}
	if _, _, err := AnalyzeDirections(api); err == nil {
		t.Fatal("missing parameter reference succeeded")
	}

	api = &API{Operations: []*Operation{{
		RequestBody: &RequestBody{Kind: BodyJSON, Schema: &openapi.Schema{Ref: "other#/X"}},
	}}}
	if _, _, err := AnalyzeDirections(api); err == nil {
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
	if schemaHasDirectionalInline(&openapi.Schema{ReadOnly: true}, MaxSchemaDepth+1) {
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
	if schemaReferencesDirectional(&openapi.Schema{Ref: "#/components/schemas/Target"}, directional, MaxSchemaDepth+1) {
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
