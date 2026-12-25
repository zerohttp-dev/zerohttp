package engine

import "go.zerohttp.dev/zerohttp/v2/openapi"

func jsonResponse(schema *openapi.Schema) *openapi.Response {
	return &openapi.Response{
		Description: "OK",
		Content: map[string]*openapi.MediaType{
			"application/json": {Schema: schema},
		},
	}
}

func booleanSchema(value bool) *openapi.Schema {
	return &openapi.Schema{Boolean: &value}
}

func objectWith(properties map[string]*openapi.Schema) *openapi.Schema {
	return &openapi.Schema{
		Type:       openapi.Type{openapi.TypeObject},
		Properties: properties,
	}
}

func stringSchema() *openapi.Schema {
	return &openapi.Schema{Type: openapi.Type{openapi.TypeString}}
}

func testDoc(response *openapi.Response) *openapi.Document {
	return &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Test API", Version: "1.0.0"},
		Paths: openapi.Paths{
			"/items": &openapi.PathItem{
				Get: &openapi.Operation{
					OperationID: "getItem",
					Responses:   openapi.Responses{"200": response},
				},
			},
		},
	}
}

func matrixString() *openapi.Schema {
	return &openapi.Schema{Type: openapi.Type{openapi.TypeString}}
}

func matrixJSON(schema *openapi.Schema) map[string]*openapi.MediaType {
	return map[string]*openapi.MediaType{"application/json": {Schema: schema}}
}
