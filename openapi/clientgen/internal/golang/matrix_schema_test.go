package golang_test

import (
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func TestGeneratedMatrixSchemas(t *testing.T) {
	item := matrixObject([]string{"id"}, map[string]*openapi.Schema{
		"id":   matrixString(),
		"tags": matrixStringArray(),
		"meta": matrixObject(nil, nil),
	})
	identifier := &openapi.Schema{Type: openapi.Type{openapi.TypeString}, ReadOnly: true}
	credential := &openapi.Schema{Type: openapi.Type{openapi.TypeString}, WriteOnly: true}
	account := matrixObject(nil, map[string]*openapi.Schema{
		"id":         {Type: openapi.Type{openapi.TypeString}, ReadOnly: true},
		"password":   {Type: openapi.Type{openapi.TypeString}, WriteOnly: true},
		"identifier": {Ref: "#/components/schemas/Identifier"},
		"credential": {AllOf: []*openapi.Schema{{Ref: "#/components/schemas/Credential"}}},
		"tags":       matrixStringArray(),
		"meta":       matrixObject(nil, map[string]*openapi.Schema{"extra": matrixString()}),
		"note":       {AnyOf: []*openapi.Schema{matrixString(), {Type: openapi.Type{openapi.TypeNull}}}},
		"parent":     {AnyOf: []*openapi.Schema{{Ref: "#/components/schemas/Account"}, {Type: openapi.Type{openapi.TypeNull}}}},
	})
	node := matrixObject(nil, map[string]*openapi.Schema{
		"parent": {AnyOf: []*openapi.Schema{{Ref: "#/components/schemas/Node"}, {Type: openapi.Type{openapi.TypeNull}}}},
	})
	dog := matrixObject([]string{"kind"}, map[string]*openapi.Schema{
		"kind": {Type: openapi.Type{openapi.TypeString}, Const: "dog"},
		"name": matrixString(),
	})
	cat := matrixObject([]string{"kind"}, map[string]*openapi.Schema{
		"kind":  {Type: openapi.Type{openapi.TypeString}, Const: "cat"},
		"lives": {Type: openapi.Type{openapi.TypeInteger}},
	})
	base := matrixObject([]string{"id"}, map[string]*openapi.Schema{"id": matrixString()})
	audited := matrixObject(nil, map[string]*openapi.Schema{
		"createdAt": {Type: openapi.Type{openapi.TypeString}, Format: "date-time"},
	})
	mixed := &openapi.Schema{AllOf: []*openapi.Schema{
		{Ref: "#/components/schemas/Base"},
		{Ref: "#/components/schemas/Audited"},
		matrixObject([]string{"role"}, map[string]*openapi.Schema{"role": matrixString()}),
	}}
	inlineChoice := matrixObject(nil, map[string]*openapi.Schema{
		"choice": {
			OneOf: []*openapi.Schema{
				matrixObject([]string{"kind"}, map[string]*openapi.Schema{
					"kind": {Type: openapi.Type{openapi.TypeString}, Const: "a"},
				}),
				matrixObject([]string{"kind"}, map[string]*openapi.Schema{
					"kind": {Type: openapi.Type{openapi.TypeString}, Const: "b"},
				}),
			},
			Discriminator: &openapi.Discriminator{PropertyName: "kind"},
		},
	})
	components := map[string]*openapi.Schema{
		"MatrixItem":   item,
		"Identifier":   identifier,
		"Credential":   credential,
		"Account":      account,
		"Node":         node,
		"Dog":          dog,
		"Cat":          cat,
		"Choice":       {OneOf: []*openapi.Schema{{Ref: "#/components/schemas/Dog"}, {Ref: "#/components/schemas/Cat"}}, Discriminator: &openapi.Discriminator{PropertyName: "kind"}},
		"RawChoice":    {OneOf: []*openapi.Schema{matrixString(), {Type: openapi.Type{openapi.TypeInteger}}}},
		"InlineChoice": inlineChoice,
		"Status":       {Type: openapi.Type{openapi.TypeString}, Enum: []any{"active", "disabled"}},
		"Level":        {Type: openapi.Type{openapi.TypeInteger}, Enum: []any{1, 2}},
		"Base":         base,
		"Audited":      audited,
		"Mixed":        mixed,
		"Flexible": matrixObject([]string{"name"}, map[string]*openapi.Schema{
			"name": matrixString(),
		}),
		"MapHolder": matrixObject(nil, map[string]*openapi.Schema{
			"items": {Type: openapi.Type{openapi.TypeObject}, AdditionalProperties: &openapi.Schema{Ref: "#/components/schemas/MatrixItem"}},
		}),
		"OptionalHolder": matrixObject(nil, map[string]*openapi.Schema{
			"tags":  matrixStringArray(),
			"meta":  matrixObject(nil, map[string]*openapi.Schema{"extra": matrixString()}),
			"named": {Ref: "#/components/schemas/Tags"},
			"note":  {AnyOf: []*openapi.Schema{matrixString(), {Type: openapi.Type{openapi.TypeNull}}}},
		}),
		"Tags": matrixStringArray(),
	}
	components["Flexible"].AdditionalProperties = &openapi.Schema{Type: openapi.Type{openapi.TypeString}}

	ref := func(name string) *openapi.Schema {
		return &openapi.Schema{Ref: "#/components/schemas/" + name}
	}
	postAndGet := func(name string) *openapi.PathItem {
		return &openapi.PathItem{
			Post: &openapi.Operation{
				OperationID: "create" + name,
				RequestBody: matrixRequestBody(matrixJSON(ref(name))),
				Responses:   openapi.Responses{"204": matrixNoContentResponse()},
			},
			Get: &openapi.Operation{
				OperationID: "get" + name,
				Responses:   openapi.Responses{"200": matrixJSONResponse(ref(name))},
			},
		}
	}
	paths := openapi.Paths{
		"/schemas/account":      postAndGet("Account"),
		"/schemas/node":         postAndGet("Node"),
		"/schemas/status":       postAndGet("Status"),
		"/schemas/level":        &openapi.PathItem{Get: &openapi.Operation{OperationID: "getLevel", Responses: openapi.Responses{"200": matrixJSONResponse(ref("Level"))}}},
		"/schemas/choice":       postAndGet("Choice"),
		"/schemas/inlinechoice": postAndGet("InlineChoice"),
		"/schemas/mixed":        postAndGet("Mixed"),
		"/schemas/flexible":     postAndGet("Flexible"),
		"/schemas/mapholder":    postAndGet("MapHolder"),
		"/schemas/optional":     postAndGet("OptionalHolder"),
		"/schemas/rawchoice": &openapi.PathItem{Get: &openapi.Operation{
			OperationID: "getRawChoice",
			Responses:   openapi.Responses{"200": matrixJSONResponse(ref("RawChoice"))},
		}},
		"/schemas/nullable": &openapi.PathItem{Get: &openapi.Operation{
			OperationID: "getNullable",
			Responses: openapi.Responses{"200": matrixJSONResponse(&openapi.Schema{AnyOf: []*openapi.Schema{
				ref("MatrixItem"),
				{Type: openapi.Type{openapi.TypeNull}},
			}})},
		}},
		"/schemas/nullable-result": &openapi.PathItem{Get: &openapi.Operation{
			OperationID: "getNullableResult",
			Responses: openapi.Responses{
				"200": matrixJSONResponse(ref("MatrixItem")),
				"201": matrixJSONResponse(&openapi.Schema{AnyOf: []*openapi.Schema{
					ref("MatrixItem"),
					{Type: openapi.Type{openapi.TypeNull}},
				}}),
				"206": {
					Description: "date",
					Headers:     map[string]*openapi.Header{"X-When": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "date-time"}}},
					Content:     matrixJSON(matrixString()),
				},
			},
		}},
	}
	runGeneratedMatrix(t, "matrixschema", matrixDocument(components, paths))
}
