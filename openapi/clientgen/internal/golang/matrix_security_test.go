package golang_test

import (
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func TestGeneratedMatrixSecurityAndServers(t *testing.T) {
	item := matrixObject([]string{"id"}, map[string]*openapi.Schema{"id": matrixString()})
	itemRef := &openapi.Schema{Ref: "#/components/schemas/MatrixItem"}
	errorRef := &openapi.Schema{Ref: "#/components/schemas/MatrixError"}
	form := matrixObject([]string{"name"}, map[string]*openapi.Schema{
		"name":  matrixString(),
		"count": {Type: openapi.Type{openapi.TypeInteger}},
	})
	upload := matrixObject([]string{"name"}, map[string]*openapi.Schema{
		"name": matrixString(),
		"file": {Type: openapi.Type{openapi.TypeString}, Format: "binary"},
	})
	components := map[string]*openapi.Schema{
		"MatrixItem":  item,
		"MatrixError": matrixObject([]string{"code"}, map[string]*openapi.Schema{"code": matrixString()}),
	}

	paths := openapi.Paths{
		"/security/bearer": &openapi.PathItem{Get: &openapi.Operation{
			OperationID: "bearer",
			Security:    []openapi.SecurityRequirement{{"bearerAuth": nil}},
			Responses:   openapi.Responses{"200": matrixJSONResponse(itemRef)},
		}},
		"/security/oauth": &openapi.PathItem{Post: &openapi.Operation{
			OperationID: "oauth",
			Security:    []openapi.SecurityRequirement{{"oauth": {"read", "write"}}},
			RequestBody: matrixRequestBody(matrixContent("application/x-www-form-urlencoded", form)),
			Responses:   openapi.Responses{"200": matrixStreamResponse()},
		}},
		"/security/or": &openapi.PathItem{Post: &openapi.Operation{
			OperationID: "or",
			Security: []openapi.SecurityRequirement{
				{"bearerAuth": nil},
				{"apiKeyAuth": nil},
			},
			RequestBody: matrixRequestBody(matrixJSON(itemRef)),
			Responses:   openapi.Responses{"200": matrixTextResponse()},
		}},
		"/security/and": &openapi.PathItem{Post: &openapi.Operation{
			OperationID: "and",
			Security:    []openapi.SecurityRequirement{{"bearerAuth": nil, "apiKeyAuth": nil}},
			RequestBody: matrixRequestBody(matrixContent("multipart/form-data", upload)),
			Responses:   resultResponsesWith(itemRef),
		}},
		"/security/empty": &openapi.PathItem{Post: &openapi.Operation{
			OperationID: "empty",
			Security:    []openapi.SecurityRequirement{},
			RequestBody: matrixRequestBody(matrixContent("application/x-www-form-urlencoded", form)),
			Responses:   openapi.Responses{"204": matrixNoContentResponse()},
		}},
		"/security/global": &openapi.PathItem{Get: &openapi.Operation{
			OperationID: "global",
			Responses:   errorResponsesWith(itemRef, errorRef),
		}},
		"/servers/relative": &openapi.PathItem{Get: &openapi.Operation{
			OperationID: "relativeServer",
			Servers:     []openapi.Server{{URL: "/v2"}},
			Responses:   openapi.Responses{"204": matrixNoContentResponse()},
		}},
		"/servers/variables": &openapi.PathItem{Get: &openapi.Operation{
			OperationID: "variableServer",
			Servers: []openapi.Server{{
				URL: "https://{tenant}.example.com/{version}",
				Variables: map[string]*openapi.ServerVariable{
					"tenant":  {Default: "acme"},
					"version": {Default: "v3"},
				},
			}},
			Responses: openapi.Responses{"200": matrixJSONResponse(itemRef)},
		}},
		"/media/multiple": &openapi.PathItem{Get: &openapi.Operation{
			OperationID: "multipleMedia",
			Responses: openapi.Responses{"200": matrixResponse(map[string]*openapi.MediaType{
				"application/json": {Schema: itemRef},
				"text/plain":       {Schema: matrixString()},
			})},
		}},
		"/media/sse": &openapi.PathItem{Get: &openapi.Operation{
			OperationID: "sse",
			Responses: openapi.Responses{"200": matrixResponse(map[string]*openapi.MediaType{
				"text/event-stream": {Schema: matrixString()},
			})},
		}},
		"/media/csv": &openapi.PathItem{Get: &openapi.Operation{
			OperationID: "csv",
			Responses: openapi.Responses{"200": matrixResponse(map[string]*openapi.MediaType{
				"text/csv": {Schema: matrixString()},
			})},
		}},
		"/media/problem": &openapi.PathItem{Get: &openapi.Operation{
			OperationID: "problem",
			Responses:   openapi.Responses{"200": matrixJSONResponse(errorRef)},
		}},
		"/media/request-multiple": &openapi.PathItem{Post: &openapi.Operation{
			OperationID: "requestMultiple",
			RequestBody: matrixRequestBody(map[string]*openapi.MediaType{
				"multipart/form-data":               {Schema: upload},
				"application/x-www-form-urlencoded": {Schema: form},
			}),
			Responses: openapi.Responses{"204": matrixNoContentResponse()},
		}},
		"/media/request-stream": &openapi.PathItem{Post: &openapi.Operation{
			OperationID: "requestStream",
			RequestBody: matrixRequestBody(map[string]*openapi.MediaType{
				"image/png":                {},
				"application/octet-stream": {},
			}),
			Responses: openapi.Responses{"200": matrixTextResponse()},
		}},
		"/media/errors": &openapi.PathItem{Get: &openapi.Operation{
			OperationID: "errorRanges",
			Responses: openapi.Responses{
				"200":     matrixJSONResponse(itemRef),
				"3XX":     matrixJSONResponse(errorRef),
				"5XX":     matrixTextResponse(),
				"default": matrixJSONResponse(errorRef),
			},
		}},
	}
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Security Matrix API", Version: "1.0.0"},
		Servers: []openapi.Server{{
			URL: "https://{region}.example.com/{version}",
			Variables: map[string]*openapi.ServerVariable{
				"region":  {Default: "eu"},
				"version": {Default: "v1"},
			},
		}},
		Components: openapi.Components{
			Schemas: components,
			SecuritySchemes: map[string]*openapi.SecurityScheme{
				"bearerAuth": {Type: "http", Scheme: "bearer"},
				"apiKeyAuth": {Type: "apiKey", In: "header", Name: "X-API-Key"},
				"oauth": {
					Type: "oauth2",
					Flows: &openapi.OAuthFlows{ClientCredentials: &openapi.OAuthFlow{
						TokenURL: "https://auth.example.com/token",
						Scopes:   map[string]string{"read": "Read", "write": "Write"},
					}},
				},
			},
		},
		Security: []openapi.SecurityRequirement{{"apiKeyAuth": nil}},
		Paths:    paths,
	}
	runGeneratedMatrix(t, "matrixsecurity", doc)
}
