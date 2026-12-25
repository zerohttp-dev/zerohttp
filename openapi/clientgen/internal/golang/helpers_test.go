package golang

import "go.zerohttp.dev/zerohttp/v2/openapi"

func stringSchema() *openapi.Schema {
	return &openapi.Schema{Type: openapi.Type{openapi.TypeString}}
}

func arraySchema(items *openapi.Schema) *openapi.Schema {
	return &openapi.Schema{
		Type:  openapi.Type{openapi.TypeArray},
		Items: items,
	}
}

func jsonResponse(schema *openapi.Schema) *openapi.Response {
	return &openapi.Response{
		Description: "OK",
		Content: map[string]*openapi.MediaType{
			"application/json": {Schema: schema},
		},
	}
}

func matrixObject(required []string, properties map[string]*openapi.Schema) *openapi.Schema {
	return &openapi.Schema{
		Type:       openapi.Type{openapi.TypeObject},
		Required:   required,
		Properties: properties,
	}
}

func matrixString() *openapi.Schema {
	return &openapi.Schema{Type: openapi.Type{openapi.TypeString}}
}

func matrixStringArray() *openapi.Schema {
	return &openapi.Schema{Type: openapi.Type{openapi.TypeArray}, Items: matrixString()}
}

func matrixContent(media string, schema *openapi.Schema) map[string]*openapi.MediaType {
	return map[string]*openapi.MediaType{media: {Schema: schema}}
}

func matrixJSON(schema *openapi.Schema) map[string]*openapi.MediaType {
	return matrixContent("application/json", schema)
}

func matrixResponse(content map[string]*openapi.MediaType) *openapi.Response {
	return &openapi.Response{Description: "response", Content: content}
}

func matrixJSONResponse(schema *openapi.Schema) *openapi.Response {
	return matrixResponse(matrixJSON(schema))
}

func matrixDocument(components map[string]*openapi.Schema, paths openapi.Paths) *openapi.Document {
	return &openapi.Document{
		OpenAPI:    "3.1.0",
		Info:       openapi.Info{Title: "Matrix API", Version: "1.0.0"},
		Components: openapi.Components{Schemas: components},
		Paths:      paths,
	}
}
