package golang_test

import (
	"os"
	"os/exec"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/clienttest"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

// runGeneratedMatrix generates a package from doc and verifies that the output
// builds, vets, and tests. The matrix documents combine features so that every
// generated method shape is checked by the Go toolchain, not only by string
// assertions.
func runGeneratedMatrix(t *testing.T, name string, doc *openapi.Document) {
	t.Helper()
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:      dir,
		Package:  name,
		Module:   "example.com/sdk/" + name,
		AllowAny: true,
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	clienttest.CompileGenerated(t, dir)
	vetGenerated(t, dir)
	clienttest.TestGenerated(t, dir)
}

func vetGenerated(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("go", "vet", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK="+clienttest.WorkspaceFor(t, dir))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated package does not vet: %v\n%s", err, out)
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

func matrixTextResponse() *openapi.Response {
	return matrixResponse(matrixContent("text/plain", matrixString()))
}

func matrixStreamResponse() *openapi.Response {
	return matrixResponse(matrixContent("application/octet-stream", nil))
}

func matrixNoContentResponse() *openapi.Response {
	return &openapi.Response{Description: "no content"}
}

func matrixRequestBody(content map[string]*openapi.MediaType) *openapi.RequestBody {
	return &openapi.RequestBody{Required: true, Content: content}
}

func matrixDocument(
	components map[string]*openapi.Schema,
	paths openapi.Paths,
) *openapi.Document {
	return &openapi.Document{
		OpenAPI:    "3.1.0",
		Info:       openapi.Info{Title: "Matrix API", Version: "1.0.0"},
		Components: openapi.Components{Schemas: components},
		Paths:      paths,
	}
}

func matrixOperation(id string, body *openapi.RequestBody, responses openapi.Responses) *openapi.Operation {
	return &openapi.Operation{OperationID: id, Summary: id, RequestBody: body, Responses: responses}
}

func TestGeneratedMatrixBodiesAndResponses(t *testing.T) {
	item := matrixObject([]string{"id"}, map[string]*openapi.Schema{
		"id":   matrixString(),
		"name": matrixString(),
		"tags": matrixStringArray(),
		"meta": matrixObject(nil, nil),
	})
	matrixItem := &openapi.Schema{Ref: "#/components/schemas/MatrixItem"}
	matrixError := &openapi.Schema{Ref: "#/components/schemas/MatrixError"}
	matrixForm := &openapi.Schema{Ref: "#/components/schemas/MatrixForm"}
	matrixUpload := &openapi.Schema{Ref: "#/components/schemas/MatrixUpload"}
	components := map[string]*openapi.Schema{
		"MatrixItem": item,
		"MatrixError": matrixObject([]string{"code"}, map[string]*openapi.Schema{
			"code":   matrixString(),
			"detail": {Type: openapi.Type{openapi.TypeString, openapi.TypeNull}},
		}),
		"MatrixForm": matrixObject([]string{"name"}, map[string]*openapi.Schema{
			"name":   matrixString(),
			"count":  {Type: openapi.Type{openapi.TypeInteger}},
			"active": {Type: openapi.Type{openapi.TypeBoolean}},
			"when":   {Type: openapi.Type{openapi.TypeString}, Format: "date-time"},
			"tags":   matrixStringArray(),
		}),
		"MatrixUpload": matrixObject([]string{"name"}, map[string]*openapi.Schema{
			"name": matrixString(),
			"file": {Type: openapi.Type{openapi.TypeString}, Format: "binary"},
		}),
	}

	headers := map[string]*openapi.Header{
		"ETag":        {Schema: matrixString()},
		"X-Count":     {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}, Format: "int32"}},
		"X-Total":     {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}},
		"X-Rate":      {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeNumber}, Format: "float"}},
		"X-Score":     {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeNumber}}},
		"X-Enabled":   {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeBoolean}}},
		"X-When":      {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "date-time"}},
		"X-Optional":  {Schema: &openapi.Schema{AnyOf: []*openapi.Schema{matrixString(), {Type: openapi.Type{openapi.TypeNull}}}}},
		"X-Reference": {Schema: &openapi.Schema{Ref: "#/components/schemas/MatrixString"}},
	}
	components["MatrixString"] = matrixString()
	resultResponses := openapi.Responses{
		"200": {
			Description: "first",
			Headers:     headers,
			Content:     matrixJSON(matrixItem),
		},
		"201": matrixJSONResponse(matrixItem),
		"202": matrixTextResponse(),
		"204": matrixNoContentResponse(),
		"2XX": matrixJSONResponse(matrixItem),
	}
	errorResponses := openapi.Responses{
		"200":     matrixJSONResponse(matrixItem),
		"404":     matrixJSONResponse(matrixError),
		"409":     matrixNoContentResponse(),
		"410":     matrixTextResponse(),
		"415":     matrixStreamResponse(),
		"4XX":     matrixJSONResponse(matrixError),
		"5XX":     matrixTextResponse(),
		"default": matrixJSONResponse(matrixError),
	}

	bodyKinds := []struct {
		name string
		body *openapi.RequestBody
	}{
		{"json", matrixRequestBody(matrixJSON(matrixItem))},
		{"form", matrixRequestBody(matrixContent("application/x-www-form-urlencoded", matrixForm))},
		{"multipart", matrixRequestBody(matrixContent("multipart/form-data", matrixUpload))},
		{"text", matrixRequestBody(matrixContent("text/plain", matrixString()))},
		{"binary", matrixRequestBody(matrixContent("image/png", nil))},
		{"stream", matrixRequestBody(matrixContent("application/octet-stream", nil))},
	}
	responseKinds := []struct {
		name      string
		responses openapi.Responses
	}{
		{"json", openapi.Responses{"200": matrixJSONResponse(matrixItem)}},
		{"nullable", openapi.Responses{"200": matrixJSONResponse(&openapi.Schema{AnyOf: []*openapi.Schema{
			matrixItem,
			{Type: openapi.Type{openapi.TypeNull}},
		}})}},
		{"text", openapi.Responses{"200": matrixTextResponse()}},
		{"stream", openapi.Responses{"200": matrixStreamResponse()}},
		{"none", openapi.Responses{"204": matrixNoContentResponse()}},
		{"result", resultResponses},
		{"errors", errorResponses},
	}
	paths := make(openapi.Paths)
	for _, body := range bodyKinds {
		for _, response := range responseKinds {
			id := "body" + engine.GoExported(body.name) + "Response" + engine.GoExported(response.name)
			path := "/matrix/" + body.name + "/" + response.name
			paths[path] = &openapi.PathItem{
				Post: matrixOperation(id, body.body, response.responses),
			}
		}
	}
	runGeneratedMatrix(t, "matrixbody", matrixDocument(components, paths))
}

func TestGeneratedMatrixParameters(t *testing.T) {
	item := matrixObject([]string{"id"}, map[string]*openapi.Schema{"id": matrixString()})
	matrixItem := &openapi.Schema{Ref: "#/components/schemas/MatrixItem"}
	matrixError := &openapi.Schema{Ref: "#/components/schemas/MatrixError"}
	form := matrixObject([]string{"name"}, map[string]*openapi.Schema{
		"name": matrixString(),
		"file": {Type: openapi.Type{openapi.TypeString}, Format: "binary"},
	})
	components := map[string]*openapi.Schema{
		"MatrixItem":  item,
		"MatrixError": matrixObject([]string{"code"}, map[string]*openapi.Schema{"code": matrixString()}),
	}

	stringParam := func(name, in string, required bool) *openapi.Parameter {
		return &openapi.Parameter{Name: name, In: in, Required: required, Schema: matrixString()}
	}
	arrayParam := func(name, in, style string, explode bool) *openapi.Parameter {
		return &openapi.Parameter{
			Name: name, In: in, Required: true, Style: style,
			Explode: new(explode), Schema: matrixStringArray(),
		}
	}
	objectParam := func(name, in, style string, explode bool) *openapi.Parameter {
		return &openapi.Parameter{
			Name: name, In: in, Required: true, Style: style, Explode: new(explode),
			Schema: matrixObject([]string{"tag"}, map[string]*openapi.Schema{
				"tag":    matrixString(),
				"active": {Type: openapi.Type{openapi.TypeBoolean}},
				"count":  {Type: openapi.Type{openapi.TypeInteger}},
			}),
		}
	}
	optionalObject := func(name, in, style string, explode bool) *openapi.Parameter {
		param := objectParam(name, in, style, explode)
		param.Required = false
		return param
	}

	paths := openapi.Paths{
		"/params/scalar": &openapi.PathItem{Post: &openapi.Operation{
			OperationID: "paramsScalar",
			Parameters: []*openapi.Parameter{
				stringParam("q", "query", true),
				stringParam("optional", "query", false),
			},
			RequestBody: matrixRequestBody(matrixJSON(matrixItem)),
			Responses:   openapi.Responses{"200": matrixTextResponse()},
		}},
		"/params/arrays": &openapi.PathItem{Post: &openapi.Operation{
			OperationID: "paramsArrays",
			Parameters: []*openapi.Parameter{
				arrayParam("tags", "query", "form", true),
				arrayParam("spaced", "query", "spaceDelimited", false),
				arrayParam("piped", "query", "pipeDelimited", false),
				arrayParam("joined", "query", "form", false),
			},
			Responses: openapi.Responses{
				"200": {
					Description: "result",
					Headers:     map[string]*openapi.Header{"X-Count": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}}},
					Content:     matrixJSON(matrixItem),
				},
			},
		}},
		"/params/objects": &openapi.PathItem{Post: &openapi.Operation{
			OperationID: "paramsObjects",
			Parameters: []*openapi.Parameter{
				objectParam("filter", "query", "form", false),
				objectParam("deep", "query", "deepObject", true),
				optionalObject("optionalFilter", "query", "form", false),
				optionalObject("optionalDeep", "query", "deepObject", true),
			},
			Responses: openapi.Responses{"200": matrixStreamResponse()},
		}},
		"/params/reserved": &openapi.PathItem{Post: &openapi.Operation{
			OperationID: "paramsReserved",
			Parameters: []*openapi.Parameter{
				{Name: "rawQuery", In: "query", Required: true, AllowReserved: true, Schema: matrixString()},
			},
			RequestBody: matrixRequestBody(matrixContent("image/png", nil)),
			Responses:   openapi.Responses{"204": matrixNoContentResponse()},
		}},
		"/params/headers": &openapi.PathItem{Post: &openapi.Operation{
			OperationID: "paramsHeaders",
			Parameters: []*openapi.Parameter{
				stringParam("X-Trace", "header", true),
				{Name: "X-Tags", In: "header", Required: true, Schema: matrixStringArray()},
				objectParam("X-Filter", "header", "simple", true),
				optionalObject("X-Optional", "header", "simple", false),
			},
			Responses: errorResponsesWith(matrixItem, matrixError),
		}},
		"/params/object-text": &openapi.PathItem{Post: &openapi.Operation{
			OperationID: "paramsObjectText",
			Parameters: []*openapi.Parameter{
				objectParam("filter", "query", "form", false),
				objectParam("X-Filter", "header", "simple", false),
			},
			RequestBody: matrixRequestBody(matrixContent("multipart/form-data", form)),
			Responses:   openapi.Responses{"200": matrixTextResponse()},
		}},
		"/params/header-objects": &openapi.PathItem{Post: &openapi.Operation{
			OperationID: "paramsHeaderObjects",
			Parameters: []*openapi.Parameter{
				objectParam("X-First", "header", "simple", false),
				objectParam("X-Second", "header", "simple", false),
			},
			RequestBody: matrixRequestBody(matrixContent("application/x-www-form-urlencoded", form)),
			Responses:   resultResponsesWith(matrixItem),
		}},
		"/params/cookies": &openapi.PathItem{Post: &openapi.Operation{
			OperationID: "paramsCookies",
			Parameters: []*openapi.Parameter{
				stringParam("session", "cookie", true),
				arrayParam("ids", "cookie", "form", true),
				arrayParam("joined", "cookie", "form", false),
			},
			RequestBody: matrixRequestBody(matrixJSON(matrixItem)),
			Responses:   openapi.Responses{"200": matrixJSONResponse(matrixItem)},
		}},
		"/params/paths/{io}/{data}/{stream}/{err}": &openapi.PathItem{Post: &openapi.Operation{
			OperationID: "paramsPaths",
			Parameters: []*openapi.Parameter{
				stringParam("io", "path", true),
				stringParam("data", "path", true),
				stringParam("stream", "path", true),
				stringParam("err", "path", true),
			},
			RequestBody: matrixRequestBody(matrixContent("text/plain", matrixString())),
			Responses:   openapi.Responses{"200": matrixTextResponse()},
		}},
	}
	runGeneratedMatrix(t, "matrixparam", matrixDocument(components, paths))
}

func resultResponsesWith(item *openapi.Schema) openapi.Responses {
	return openapi.Responses{
		"200": {
			Description: "first",
			Headers: map[string]*openapi.Header{
				"ETag":    {Schema: matrixString()},
				"X-Count": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}, Format: "int32"}},
			},
			Content: matrixJSON(item),
		},
		"201": matrixJSONResponse(item),
		"202": matrixTextResponse(),
		"2XX": matrixJSONResponse(item),
	}
}

func errorResponsesWith(item, errSchema *openapi.Schema) openapi.Responses {
	return openapi.Responses{
		"200":     matrixJSONResponse(item),
		"404":     matrixJSONResponse(errSchema),
		"409":     matrixNoContentResponse(),
		"410":     matrixTextResponse(),
		"415":     matrixStreamResponse(),
		"4XX":     matrixJSONResponse(errSchema),
		"default": matrixJSONResponse(errSchema),
	}
}
