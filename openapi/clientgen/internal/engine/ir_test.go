package engine

import (
	"reflect"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func TestParameterSchemaKind(t *testing.T) {
	stringSchema := &openapi.Schema{Type: openapi.Type{openapi.TypeString}}
	components := map[string]*openapi.Schema{
		"Scalar":         stringSchema,
		"Array":          {Type: openapi.Type{openapi.TypeArray}, Items: stringSchema},
		"Object":         objectWith(map[string]*openapi.Schema{"name": stringSchema}),
		"NullableString": {Type: openapi.Type{openapi.TypeString, openapi.TypeNull}},
		"NullableArray":  {Type: openapi.Type{openapi.TypeArray, openapi.TypeNull}, Items: stringSchema},
		"CycleA":         {Ref: "#/components/schemas/CycleB"},
		"CycleB":         {Ref: "#/components/schemas/CycleA"},
	}

	tests := []struct {
		name    string
		schema  *openapi.Schema
		want    ParameterKind
		wantErr string
	}{
		{name: "nil", schema: nil, wantErr: "schema is missing"},
		{name: "scalar", schema: stringSchema},
		{name: "integer", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}},
		{name: "number", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeNumber}}},
		{name: "boolean", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeBoolean}}},
		{name: "array", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeArray}, Items: stringSchema}, want: ParameterArray},
		{name: "nullable scalar", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString, openapi.TypeNull}}},
		{name: "nullable array", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeArray, openapi.TypeNull}, Items: stringSchema}, want: ParameterArray},
		{name: "object", schema: objectWith(map[string]*openapi.Schema{"name": stringSchema}), want: ParameterObject},
		{name: "object additional properties", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeObject}, AdditionalProperties: stringSchema}, wantErr: "additionalProperties"},
		{name: "unconstrained", schema: &openapi.Schema{}, wantErr: "unconstrained"},
		{name: "null only", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeNull}}, wantErr: "null-only"},
		{name: "union", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString, openapi.TypeInteger}}, wantErr: "union type"},
		{name: "oneOf", schema: &openapi.Schema{OneOf: []*openapi.Schema{stringSchema}}, wantErr: "oneOf"},
		{name: "allOf", schema: &openapi.Schema{AllOf: []*openapi.Schema{stringSchema}}},
		{name: "allOf object", schema: &openapi.Schema{AllOf: []*openapi.Schema{
			objectWith(map[string]*openapi.Schema{"name": stringSchema}),
		}}, want: ParameterObject},
		{name: "allOf conflict", schema: &openapi.Schema{AllOf: []*openapi.Schema{
			stringSchema,
			{Type: openapi.Type{openapi.TypeInteger}},
		}}, wantErr: "disagree"},
		{name: "not", schema: &openapi.Schema{Not: &openapi.Schema{}}, wantErr: "not"},
		{name: "short anyOf", schema: &openapi.Schema{AnyOf: []*openapi.Schema{stringSchema}}, wantErr: "anyOf"},
		{name: "nullable anyOf left", schema: &openapi.Schema{AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeNull}},
			stringSchema,
		}}},
		{name: "nullable anyOf right", schema: &openapi.Schema{AnyOf: []*openapi.Schema{
			stringSchema,
			{Type: openapi.Type{openapi.TypeNull}},
		}}},
		{name: "non-null anyOf", schema: &openapi.Schema{AnyOf: []*openapi.Schema{
			stringSchema,
			{Type: openapi.Type{openapi.TypeInteger}},
		}}, wantErr: "anyOf"},
		{name: "implicit array", schema: &openapi.Schema{Items: stringSchema}, want: ParameterArray},
		{name: "implicit object", schema: &openapi.Schema{Properties: map[string]*openapi.Schema{}}, wantErr: "object parameters"},
		{name: "array without items", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeArray}}, wantErr: "no items"},
		{name: "array of objects", schema: &openapi.Schema{
			Type:  openapi.Type{openapi.TypeArray},
			Items: objectWith(map[string]*openapi.Schema{"name": stringSchema}),
		}, wantErr: "array items must be scalar"},
		{name: "nested array", schema: &openapi.Schema{
			Type:  openapi.Type{openapi.TypeArray},
			Items: &openapi.Schema{Type: openapi.Type{openapi.TypeArray}, Items: stringSchema},
		}, wantErr: "nested array"},
		{name: "unsupported", schema: &openapi.Schema{Type: openapi.Type{"weird"}}, wantErr: "unsupported parameter type"},
		{name: "ref scalar", schema: &openapi.Schema{Ref: "#/components/schemas/Scalar"}},
		{name: "ref array", schema: &openapi.Schema{Ref: "#/components/schemas/Array"}, want: ParameterArray},
		{name: "ref object", schema: &openapi.Schema{Ref: "#/components/schemas/Object"}, want: ParameterObject},
		{name: "ref missing", schema: &openapi.Schema{Ref: "#/components/schemas/Missing"}, wantErr: "missing component"},
		{name: "external ref", schema: &openapi.Schema{Ref: "https://example.com/schema.json"}, wantErr: "external or unsupported $ref"},
		{name: "ref cycle", schema: &openapi.Schema{Ref: "#/components/schemas/CycleA"}, wantErr: "too deep or cyclic"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parameterSchemaKind(tt.schema, components, 0)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("parameterSchemaKind() = %v, %v, want error %q", got, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("parameterSchemaKind() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("parameterSchemaKind() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuildParameter(t *testing.T) {
	stringSchema := &openapi.Schema{Type: openapi.Type{openapi.TypeString}}
	tests := []struct {
		name    string
		param   *openapi.Parameter
		wantErr string
		check   func(t *testing.T, got *Parameter)
	}{
		{
			name:    "empty name",
			param:   &openapi.Parameter{In: "query", Schema: stringSchema},
			wantErr: "must not be empty",
		},
		{
			name:    "unsupported location",
			param:   &openapi.Parameter{Name: "x", In: "body", Schema: stringSchema},
			wantErr: "unsupported location",
		},
		{
			name: "content instead of schema",
			param: &openapi.Parameter{Name: "x", In: "query", Content: map[string]*openapi.MediaType{
				"application/json": {Schema: stringSchema},
			}},
			wantErr: "uses content instead of schema",
		},
		{
			name:    "missing schema",
			param:   &openapi.Parameter{Name: "x", In: "query"},
			wantErr: "has no schema",
		},
		{
			name:  "path is required",
			param: &openapi.Parameter{Name: "id", In: "path", Schema: stringSchema},
			check: func(t *testing.T, got *Parameter) {
				t.Helper()
				if !got.Required || got.In != "path" || got.Name != "id" {
					t.Fatalf("parameter = %+v", got)
				}
			},
		},
		{
			name:  "optional query",
			param: &openapi.Parameter{Name: "limit", In: "query", Schema: stringSchema},
			check: func(t *testing.T, got *Parameter) {
				t.Helper()
				if got.Required {
					t.Fatal("optional query parameter is required")
				}
			},
		},
		{
			name: "array path",
			param: &openapi.Parameter{Name: "ids", In: "path", Schema: &openapi.Schema{
				Type:  openapi.Type{openapi.TypeArray},
				Items: stringSchema,
			}},
			wantErr: "array path parameters are not supported",
		},
		{
			name:    "invalid header name",
			param:   &openapi.Parameter{Name: "Bad Header", In: "header", Schema: stringSchema},
			wantErr: "not a valid HTTP header name",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildParameter(tt.param, nil)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("buildParameter() = %+v, %v, want error %q", got, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("buildParameter() error = %v", err)
			}
			tt.check(t, got)
		})
	}
}

func TestBuildRequestBody(t *testing.T) {
	stringSchema := &openapi.Schema{Type: openapi.Type{openapi.TypeString}}
	tests := []struct {
		name     string
		body     *openapi.RequestBody
		allowAny bool
		wantErr  string
		check    func(t *testing.T, got *RequestBody)
	}{
		{name: "nil", body: nil},
		{
			name: "text",
			body: &openapi.RequestBody{Content: map[string]*openapi.MediaType{
				"text/plain": {Schema: stringSchema},
			}},
			check: func(t *testing.T, got *RequestBody) {
				t.Helper()
				if got == nil || got.Kind != BodyText || got.MediaType != "text/plain" {
					t.Fatalf("body = %+v", got)
				}
			},
		},
		{
			name: "missing schema",
			body: &openapi.RequestBody{Content: map[string]*openapi.MediaType{
				"application/json": {},
			}},
			wantErr: "set Options.AllowAny",
		},
		{
			name: "missing schema allow any",
			body: &openapi.RequestBody{Required: true, Content: map[string]*openapi.MediaType{
				"application/json": {},
			}},
			allowAny: true,
			check: func(t *testing.T, got *RequestBody) {
				t.Helper()
				if got == nil || !got.Required || got.MediaType != "application/json" || got.Schema == nil {
					t.Fatalf("body = %+v", got)
				}
			},
		},
		{
			name: "json",
			body: &openapi.RequestBody{Required: true, Content: map[string]*openapi.MediaType{
				"application/json": {Schema: stringSchema},
			}},
			check: func(t *testing.T, got *RequestBody) {
				t.Helper()
				if got == nil || !got.Required || got.MediaType != "application/json" || got.Schema != stringSchema {
					t.Fatalf("body = %+v", got)
				}
			},
		},
		{
			name: "vendor json",
			body: &openapi.RequestBody{Content: map[string]*openapi.MediaType{
				"application/vnd.api+json": {Schema: stringSchema},
			}},
			check: func(t *testing.T, got *RequestBody) {
				t.Helper()
				if got.MediaType != "application/vnd.api+json" {
					t.Fatalf("media type = %q", got.MediaType)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildRequestBody("POST", "/items", tt.body, nil, BuildOptions{AllowAny: tt.allowAny})
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("buildRequestBody() = %+v, %v, want error %q", got, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("buildRequestBody() error = %v", err)
			}
			if tt.check != nil {
				tt.check(t, got)
			}
		})
	}
}

func TestBuildSuccess(t *testing.T) {
	stringSchema := &openapi.Schema{Type: openapi.Type{openapi.TypeString}}
	otherSchema := &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}
	noContent := &openapi.Response{Description: "No Content"}
	textResponse := &openapi.Response{
		Description: "Text",
		Content: map[string]*openapi.MediaType{
			"text/plain": {Schema: stringSchema},
		},
	}

	tests := []struct {
		name      string
		responses openapi.Responses
		allowAny  bool
		wantErr   string
		check     func(t *testing.T, got *Response)
	}{
		{
			name:      "no success",
			responses: openapi.Responses{"400": jsonResponse(stringSchema)},
			wantErr:   "no 2xx response",
		},
		{
			name:      "wildcard",
			responses: openapi.Responses{"2XX": jsonResponse(stringSchema)},
			check: func(t *testing.T, got *Response) {
				t.Helper()
				if !got.HasContent || got.Status != "2XX" {
					t.Fatalf("response = %+v", got)
				}
			},
		},
		{
			name: "explicit wins over wildcard",
			responses: openapi.Responses{
				"200": jsonResponse(stringSchema),
				"2XX": jsonResponse(otherSchema),
			},
			check: func(t *testing.T, got *Response) {
				t.Helper()
				if got.Status != "200" || got.Schema != stringSchema {
					t.Fatalf("response = %+v", got)
				}
			},
		},
		{
			name: "same schema",
			responses: openapi.Responses{
				"200": jsonResponse(stringSchema),
				"201": jsonResponse(stringSchema),
			},
			check: func(t *testing.T, got *Response) {
				t.Helper()
				if got.Status != "200" {
					t.Fatalf("status = %q", got.Status)
				}
			},
		},
		{
			name: "different schemas",
			responses: openapi.Responses{
				"200": jsonResponse(stringSchema),
				"201": jsonResponse(otherSchema),
			},
			check: func(t *testing.T, got *Response) {
				t.Helper()
				if got.Status != "200" || got.Schema != stringSchema {
					t.Fatalf("response = %+v", got)
				}
			},
		},
		{
			name: "all no content",
			responses: openapi.Responses{
				"201": noContent,
				"204": noContent,
			},
			check: func(t *testing.T, got *Response) {
				t.Helper()
				if got.HasContent || got.Status != "201" {
					t.Fatalf("response = %+v", got)
				}
			},
		},
		{
			name: "mixed content",
			responses: openapi.Responses{
				"200": jsonResponse(stringSchema),
				"204": noContent,
			},
			check: func(t *testing.T, got *Response) {
				t.Helper()
				if got.Status != "200" || !got.HasContent {
					t.Fatalf("response = %+v", got)
				}
			},
		},
		{
			name: "text",
			responses: openapi.Responses{
				"200": textResponse,
			},
			check: func(t *testing.T, got *Response) {
				t.Helper()
				if got == nil || !got.HasContent || got.Kind != ResponseText || got.MediaType != "text/plain" {
					t.Fatalf("response = %+v", got)
				}
			},
		},
		{
			name: "missing schema",
			responses: openapi.Responses{
				"200": {Description: "OK", Content: map[string]*openapi.MediaType{"application/json": {}}},
			},
			wantErr: "set Options.AllowAny",
		},
		{
			name: "missing schema allow any",
			responses: openapi.Responses{
				"200": {Description: "OK", Content: map[string]*openapi.MediaType{"application/json": {}}},
			},
			allowAny: true,
			check: func(t *testing.T, got *Response) {
				t.Helper()
				if got.Schema == nil || !got.HasContent {
					t.Fatalf("response = %+v", got)
				}
			},
		},
		{
			name: "invalid response header name",
			responses: openapi.Responses{
				"200": {
					Description: "OK",
					Headers: map[string]*openapi.Header{
						"X-Name":     {Schema: stringSchema},
						"Bad Header": {Schema: stringSchema},
					},
				},
			},
			wantErr: "not a valid HTTP header name",
		},
		{
			name: "non 2xx ignored",
			responses: openapi.Responses{
				"3XX": jsonResponse(stringSchema),
				"200": jsonResponse(stringSchema),
			},
			check: func(t *testing.T, got *Response) {
				t.Helper()
				if got.Status != "200" {
					t.Fatalf("status = %q", got.Status)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildSuccess("GET", "/items", tt.responses, tt.allowAny)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("buildSuccess() = %+v, %v, want error %q", got, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("buildSuccess() error = %v", err)
			}
			if tt.check != nil {
				tt.check(t, got)
			}
		})
	}
}

func TestMergeParameters(t *testing.T) {
	query := &openapi.Parameter{Name: "q", In: "query", Description: "old"}
	id := &openapi.Parameter{Name: "id", In: "path"}
	override := &openapi.Parameter{Name: "q", In: "query", Description: "new"}
	header := &openapi.Parameter{Name: "X-Trace", In: "header"}

	got := mergeParameters([]*openapi.Parameter{query, id}, []*openapi.Parameter{override, nil, header})
	if len(got) != 3 {
		t.Fatalf("mergeParameters() = %+v", got)
	}
	if got[0] != override || got[1] != id || got[2] != header {
		t.Fatalf("mergeParameters() = %+v", got)
	}
}

func TestPathParameterNames(t *testing.T) {
	got := pathParameterNames("/users/{id}/notes/{note-id}/{}")
	want := []string{"id", "note-id"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("pathParameterNames() = %v, want %v", got, want)
	}
	if got, want := pathParameterNames("/files/{id}.json"), []string{"id"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("partial segment = %v, want %v", got, want)
	}
	if got, want := pathParameterNames("/files/{name}-{version}"), []string{"name", "version"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("multiple segment parameters = %v, want %v", got, want)
	}
	if got, want := pathParameterNames("/a/{id}/b/{id}"), []string{"id"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("duplicate parameter = %v, want %v", got, want)
	}
}

func TestCloneSecurity(t *testing.T) {
	in := []openapi.SecurityRequirement{
		{"bearer": {"read", "write"}},
		nil,
		{"apiKey": nil},
	}
	got := cloneSecurity(in)
	if len(got) != len(in) {
		t.Fatalf("cloneSecurity() = %+v", got)
	}
	if !reflect.DeepEqual(got[0], in[0]) || got[1] != nil || !reflect.DeepEqual(got[2], in[2]) {
		t.Fatalf("cloneSecurity() = %+v", got)
	}
	got[0]["bearer"][0] = "changed"
	if in[0]["bearer"][0] != "read" {
		t.Fatal("cloneSecurity() shared scopes with the input")
	}
	if cloneSecurity(nil) != nil {
		t.Fatal("cloneSecurity(nil) is not nil")
	}
}

func TestBuildIRValidation(t *testing.T) {
	tests := []struct {
		name    string
		doc     *openapi.Document
		wantErr string
	}{
		{name: "nil document", doc: nil, wantErr: "nil document"},
		{
			name:    "unsupported version",
			doc:     &openapi.Document{OpenAPI: "3.0.3"},
			wantErr: "unsupported OpenAPI version",
		},
		{
			name:    "future minor version",
			doc:     &openapi.Document{OpenAPI: "3.10.0"},
			wantErr: "unsupported OpenAPI version",
		},
		{
			name:    "version suffix",
			doc:     &openapi.Document{OpenAPI: "3.1x"},
			wantErr: "unsupported OpenAPI version",
		},
		{
			name: "patch version",
			doc:  &openapi.Document{OpenAPI: "3.1.1"},
		},
		{
			name: "path item ref",
			doc: &openapi.Document{
				OpenAPI: "3.1.0",
				Paths:   openapi.Paths{"/items": &openapi.PathItem{Ref: "#/components/pathItems/Items"}},
			},
			wantErr: "$ref path items",
		},
		{
			name: "nil path item",
			doc:  &openapi.Document{OpenAPI: "3.1.0", Paths: openapi.Paths{"/items": nil}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := BuildIR(tt.doc, BuildOptions{})
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("BuildIR() = %+v, %v, want error %q", got, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("BuildIR() error = %v", err)
			}
			if tt.doc != nil && len(got.Operations) != 0 {
				t.Fatalf("operations = %+v", got.Operations)
			}
		})
	}
}

func TestBuildIRSkipsResponseExtensions(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Extensions", Version: "1.0.0"},
		Paths: openapi.Paths{
			"/items": {
				Get: &openapi.Operation{
					OperationID: "getItems",
					Responses: openapi.Responses{
						"200": {
							Description: "OK",
							Content: map[string]*openapi.MediaType{
								"application/json": {Schema: &openapi.Schema{
									Type: openapi.Type{openapi.TypeString},
								}},
							},
						},
						"x-vendor": {Description: "extension"},
					},
				},
			},
		},
	}
	api, err := BuildIR(doc, BuildOptions{})
	if err != nil {
		t.Fatalf("BuildIR() error = %v", err)
	}
	if len(api.Operations) != 1 || api.Operations[0].Success.Status != "200" {
		t.Fatalf("operations = %+v", api.Operations)
	}
}

func TestBuildOperation(t *testing.T) {
	stringSchema := &openapi.Schema{Type: openapi.Type{openapi.TypeString}}
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Servers: []openapi.Server{{URL: "https://api.example.com"}},
		Security: []openapi.SecurityRequirement{
			{"bearer": nil},
		},
	}
	item := &openapi.PathItem{}
	op := &openapi.Operation{
		OperationID: "getItem",
		Summary:     "Get an item",
		Parameters: []*openapi.Parameter{
			{Name: "id", In: "path", Schema: stringSchema},
			{Name: "limit", In: "query", Schema: stringSchema},
		},
		Responses: openapi.Responses{"200": jsonResponse(stringSchema)},
	}

	got, err := buildOperation(doc, item, op, "GET", "/items/{id}", BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "getItem" || got.Method != "GET" || got.Path != "/items/{id}" {
		t.Fatalf("operation = %+v", got)
	}
	if len(got.PathParameters) != 1 || got.PathParameters[0].Name != "id" || !got.PathParameters[0].Required {
		t.Fatalf("path parameters = %+v", got.PathParameters)
	}
	if len(got.NonPathParameters) != 1 || got.NonPathParameters[0].Name != "limit" {
		t.Fatalf("non-path parameters = %+v", got.NonPathParameters)
	}
	if !reflect.DeepEqual(got.Security, doc.Security) {
		t.Fatalf("security = %+v", got.Security)
	}
	if !reflect.DeepEqual(got.Servers, doc.Servers) {
		t.Fatalf("servers = %+v", got.Servers)
	}

	op.Security = []openapi.SecurityRequirement{}
	op.Servers = []openapi.Server{{URL: "https://items.example.com"}}
	got, err = buildOperation(doc, item, op, "GET", "/items/{id}", BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Security) != 0 || got.Servers[0].URL != "https://items.example.com" {
		t.Fatalf("operation security/servers = %+v/%+v", got.Security, got.Servers)
	}

	tests := []struct {
		name    string
		op      *openapi.Operation
		path    string
		wantErr string
	}{
		{
			name:    "missing operation id",
			op:      &openapi.Operation{Responses: openapi.Responses{"200": jsonResponse(stringSchema)}},
			path:    "/items",
			wantErr: "operationId is required",
		},
		{
			name: "undocumented path parameter",
			op: &openapi.Operation{
				OperationID: "getItem",
				Responses:   openapi.Responses{"200": jsonResponse(stringSchema)},
			},
			path:    "/items/{id}",
			wantErr: "is not documented",
		},
		{
			name: "path parameter outside template",
			op: &openapi.Operation{
				OperationID: "getItem",
				Parameters:  []*openapi.Parameter{{Name: "id", In: "path", Schema: stringSchema}},
				Responses:   openapi.Responses{"200": jsonResponse(stringSchema)},
			},
			path:    "/items",
			wantErr: "does not appear in the path template",
		},
		{
			name: "invalid parameter",
			op: &openapi.Operation{
				OperationID: "getItem",
				Parameters: []*openapi.Parameter{
					{
						Name:   "filter",
						In:     "query",
						Style:  "deepObject",
						Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeArray}, Items: stringSchema},
					},
				},
				Responses: openapi.Responses{"200": jsonResponse(stringSchema)},
			},
			path:    "/items",
			wantErr: "requires an object parameter",
		},
		{
			name: "invalid body",
			op: &openapi.Operation{
				OperationID: "postItem",
				RequestBody: &openapi.RequestBody{Content: map[string]*openapi.MediaType{}},
				Responses:   openapi.Responses{"200": jsonResponse(stringSchema)},
			},
			path:    "/items",
			wantErr: "no supported content",
		},
		{
			name: "invalid success",
			op: &openapi.Operation{
				OperationID: "getItem",
				Responses:   openapi.Responses{"400": jsonResponse(stringSchema)},
			},
			path:    "/items",
			wantErr: "no 2xx response",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := buildOperation(doc, item, tt.op, "GET", tt.path, BuildOptions{})
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("buildOperation() = %v, want error %q", err, tt.wantErr)
			}
		})
	}
}

func TestBuildIR_ResponseReference(t *testing.T) {
	response := jsonResponse(stringSchema())
	doc := testDoc(&openapi.Response{Ref: "#/components/responses/Item"})
	doc.Components.Responses = map[string]*openapi.Response{"Item": response}

	api, err := BuildIR(doc, BuildOptions{})
	if err != nil {
		t.Fatalf("BuildIR() error = %v", err)
	}
	success := api.Operations[0].Success
	if success == nil || !success.HasContent || success.MediaType != "application/json" {
		t.Fatalf("success = %+v", success)
	}
	if success.Schema == nil || success.Schema.Type[0] != openapi.TypeString {
		t.Fatalf("success schema = %+v", success.Schema)
	}
}

func TestBuildIR_ResponseReferenceErrors(t *testing.T) {
	tests := []struct {
		name       string
		ref        string
		components map[string]*openapi.Response
		want       string
	}{
		{name: "missing", ref: "#/components/responses/Missing", want: "missing"},
		{name: "unsupported", ref: "https://example.com/response", want: "unsupported"},
		{
			name: "cycle",
			ref:  "#/components/responses/A",
			components: map[string]*openapi.Response{
				"A": {Ref: "#/components/responses/B"},
				"B": {Ref: "#/components/responses/A"},
			},
			want: "cyclic",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := testDoc(&openapi.Response{Ref: tt.ref})
			doc.Components.Responses = tt.components
			_, err := BuildIR(doc, BuildOptions{})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("BuildIR() = %v, want error %q", err, tt.want)
			}
		})
	}
}

func TestBuildIR_NilMediaType(t *testing.T) {
	doc := testDoc(jsonResponse(stringSchema()))
	doc.Paths["/items"].Get.Responses["200"].Content["application/json"] = nil
	_, err := BuildIR(doc, BuildOptions{})
	if err == nil || !strings.Contains(err.Error(), "no supported content") {
		t.Fatalf("BuildIR() = %v, want a JSON content error", err)
	}

	doc = testDoc(jsonResponse(stringSchema()))
	doc.Paths["/items"].Get.RequestBody = &openapi.RequestBody{
		Content: map[string]*openapi.MediaType{"application/json": nil},
	}
	_, err = BuildIR(doc, BuildOptions{})
	if err == nil || !strings.Contains(err.Error(), "no supported content") {
		t.Fatalf("BuildIR() = %v, want a JSON content error", err)
	}
}

func TestBuildIR_HeadHasNoContent(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "T", Version: "1"},
		Paths: openapi.Paths{
			"/items": &openapi.PathItem{Head: &openapi.Operation{
				OperationID: "headItem",
				Responses:   openapi.Responses{"200": jsonResponse(stringSchema())},
			}},
		},
	}
	api, err := BuildIR(doc, BuildOptions{})
	if err != nil {
		t.Fatalf("BuildIR() error = %v", err)
	}
	success := api.Operations[0].Success
	if success == nil || success.HasContent || success.Schema != nil || success.MediaType != "" {
		t.Fatalf("HEAD success = %+v", success)
	}
}

func TestBuildRequestBodyPrefersDeclaredMediaType(t *testing.T) {
	schema := &openapi.Schema{
		Type: openapi.Type{openapi.TypeObject},
		Properties: map[string]*openapi.Schema{
			"name": {Type: openapi.Type{openapi.TypeString}},
		},
	}
	body := &openapi.RequestBody{Content: map[string]*openapi.MediaType{
		"application/json":                  {Schema: schema},
		"application/x-www-form-urlencoded": {Schema: schema},
	}}

	got, err := buildRequestBody("POST", "/items", body, nil, BuildOptions{
		RequestMediaType: "application/x-www-form-urlencoded",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.MediaType != "application/x-www-form-urlencoded" || got.Kind != BodyForm || got.Schema != schema {
		t.Fatalf("preferred body = %+v", got)
	}

	got, err = buildRequestBody("POST", "/items", body, nil, BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got.MediaType != "application/json" || got.Kind != BodyJSON {
		t.Fatalf("default body = %+v", got)
	}

	got, err = buildRequestBody("POST", "/items", body, nil, BuildOptions{
		RequestMediaType: "text/plain",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.MediaType != "application/json" || got.Kind != BodyJSON {
		t.Fatalf("fallback body = %+v", got)
	}
}

func TestBuildFormEncodings(t *testing.T) {
	schema := &openapi.Schema{
		Type: openapi.Type{openapi.TypeObject},
		Properties: map[string]*openapi.Schema{
			"tags": {Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
			"meta": {Type: openapi.Type{openapi.TypeObject}},
			"file": {Type: openapi.Type{openapi.TypeString}, Format: "binary"},
			"files": {Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{
				Type: openapi.Type{openapi.TypeString}, Format: "binary",
			}},
			"digest": {Type: openapi.Type{openapi.TypeString}, Format: "byte", Enum: []any{"AAAA"}},
			"maybeFile": {AnyOf: []*openapi.Schema{
				{Type: openapi.Type{openapi.TypeString}, Format: "binary"},
				{Type: openapi.Type{openapi.TypeNull}},
			}},
			"maybeTags": {AnyOf: []*openapi.Schema{
				{Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
				{Type: openapi.Type{openapi.TypeNull}},
			}},
			"itemFiles": {Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "binary"}},
		},
	}
	tests := []struct {
		name     string
		encoding map[string]*openapi.Encoding
		want     []FormEncoding
		wantErr  string
	}{
		{name: "empty"},
		{name: "explode", encoding: map[string]*openapi.Encoding{
			"tags": {Explode: new(true)},
		}},
		{name: "comma", encoding: map[string]*openapi.Encoding{
			"tags": {Explode: new(false)},
		}, want: []FormEncoding{{Name: "tags", Separator: ","}}},
		{name: "space", encoding: map[string]*openapi.Encoding{
			"tags": {Style: "spaceDelimited"},
		}, want: []FormEncoding{{Name: "tags", Separator: " "}}},
		{name: "pipe", encoding: map[string]*openapi.Encoding{
			"tags": {Style: "pipeDelimited"},
		}, want: []FormEncoding{{Name: "tags", Separator: "|"}}},
		{name: "nil entry", encoding: map[string]*openapi.Encoding{"tags": nil}},
		{name: "unknown property", encoding: map[string]*openapi.Encoding{
			"missing": {},
		}, wantErr: "unknown property"},
		{name: "json content type on value", encoding: map[string]*openapi.Encoding{
			"meta": {ContentType: "application/json"},
		}},
		{name: "non-json content type on value", encoding: map[string]*openapi.Encoding{
			"meta": {ContentType: "application/xml"},
		}, wantErr: "must be JSON"},
		{name: "file content type", encoding: map[string]*openapi.Encoding{
			"file": {ContentType: "application/pdf"},
		}, want: []FormEncoding{{Name: "file", ContentType: "application/pdf"}}},
		{name: "file array content type", encoding: map[string]*openapi.Encoding{
			"files": {ContentType: "image/png"},
		}, want: []FormEncoding{{Name: "files", ContentType: "image/png"}}},
		{name: "joined file array", encoding: map[string]*openapi.Encoding{
			"files": {Explode: new(false)},
		}, wantErr: "cannot be joined"},
		{name: "nullable file content type", encoding: map[string]*openapi.Encoding{
			"maybeFile": {ContentType: "application/pdf"},
		}, want: []FormEncoding{{Name: "maybeFile", ContentType: "application/pdf"}}},
		{name: "items-only file array", encoding: map[string]*openapi.Encoding{
			"itemFiles": {ContentType: "image/png"},
		}, want: []FormEncoding{{Name: "itemFiles", ContentType: "image/png"}}},
		{name: "nullable array explode", encoding: map[string]*openapi.Encoding{
			"maybeTags": {Explode: new(false)},
		}, want: []FormEncoding{{Name: "maybeTags", Separator: ","}}},
		{name: "enum content type", encoding: map[string]*openapi.Encoding{
			"digest": {ContentType: "application/octet-stream"},
		}, wantErr: "must be JSON"},
		{name: "invalid file content type", encoding: map[string]*openapi.Encoding{
			"file": {ContentType: "application/pdf\r\nX-Injected: yes"},
		}, wantErr: "invalid contentType"},
		{name: "headers", encoding: map[string]*openapi.Encoding{
			"meta": {Headers: map[string]*openapi.Header{"X-Test": {}}},
		}, wantErr: "headers"},
		{name: "allow reserved", encoding: map[string]*openapi.Encoding{
			"tags": {AllowReserved: true},
		}, wantErr: "allowReserved"},
		{name: "style on arrays", encoding: map[string]*openapi.Encoding{
			"tags": {Style: "deepObject"},
		}, wantErr: `style "deepObject"`},
		{name: "array style on object", encoding: map[string]*openapi.Encoding{
			"meta": {Style: "spaceDelimited"},
		}, wantErr: "applies only to arrays"},
		{name: "explode on object", encoding: map[string]*openapi.Encoding{
			"meta": {Explode: new(false)},
		}, wantErr: "applies only to arrays"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildFormEncodings(schema, BodyMultipart, tt.encoding, nil, "clientgen: test: ")
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("buildFormEncodings() = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("buildFormEncodings() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestBuildFormEncodingsRejectsContentTypeForURLEncoded(t *testing.T) {
	schema := &openapi.Schema{
		Type: openapi.Type{openapi.TypeObject},
		Properties: map[string]*openapi.Schema{
			"file": {Type: openapi.Type{openapi.TypeString}, Format: "binary"},
		},
	}
	_, err := buildFormEncodings(schema, BodyForm, map[string]*openapi.Encoding{
		"file": {ContentType: "application/pdf"},
	}, nil, "clientgen: test: ")
	if err == nil || !strings.Contains(err.Error(), "only to multipart bodies") {
		t.Fatalf("buildFormEncodings() = %v, want a multipart-only error", err)
	}
}
