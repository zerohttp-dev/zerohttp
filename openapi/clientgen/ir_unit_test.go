package clientgen

import (
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func TestParameterSerialization(t *testing.T) {
	tests := []struct {
		name    string
		param   *openapi.Parameter
		kind    parameterKind
		style   string
		explode bool
		err     string
	}{
		{name: "path default", param: &openapi.Parameter{In: "path"}, kind: parameterScalar, style: "simple"},
		{name: "path label", param: &openapi.Parameter{In: "path", Style: "label"}, kind: parameterScalar, err: "not supported for path"},
		{name: "query default", param: &openapi.Parameter{In: "query"}, kind: parameterScalar, style: "form", explode: true},
		{
			name:  "space scalar",
			param: &openapi.Parameter{In: "query", Style: "spaceDelimited"}, kind: parameterScalar,
			err: "requires an array",
		},
		{
			name:  "space explode",
			param: &openapi.Parameter{In: "query", Style: "spaceDelimited", Explode: new(true)}, kind: parameterArray,
			err: "requires explode=false",
		},
		{name: "space", param: &openapi.Parameter{In: "query", Style: "spaceDelimited", Explode: new(false)}, kind: parameterArray, style: "spaceDelimited"},
		{
			name:  "deep scalar",
			param: &openapi.Parameter{In: "query", Style: "deepObject"}, kind: parameterScalar,
			err: "requires an object",
		},
		{
			name:  "deep no explode",
			param: &openapi.Parameter{In: "query", Style: "deepObject", Explode: new(false)}, kind: parameterObject,
			err: "requires explode=true",
		},
		{name: "deep", param: &openapi.Parameter{In: "query", Style: "deepObject"}, kind: parameterObject, style: "deepObject", explode: true},
		{name: "pipe", param: &openapi.Parameter{In: "query", Style: "pipeDelimited", Explode: new(false)}, kind: parameterArray, style: "pipeDelimited"},
		{name: "unknown query", param: &openapi.Parameter{In: "query", Style: "matrix"}, kind: parameterScalar, err: "not supported for query"},
		{name: "header default", param: &openapi.Parameter{In: "header"}, kind: parameterArray, style: "simple"},
		{name: "header form", param: &openapi.Parameter{In: "header", Style: "form"}, kind: parameterScalar, err: "not supported for header"},
		{name: "cookie default", param: &openapi.Parameter{In: "cookie"}, kind: parameterScalar, style: "form", explode: true},
		{name: "cookie simple", param: &openapi.Parameter{In: "cookie", Style: "simple"}, kind: parameterScalar, err: "not supported for cookie"},
		{name: "cookie object", param: &openapi.Parameter{In: "cookie"}, kind: parameterObject, err: "object cookie"},
		{name: "reserved header", param: &openapi.Parameter{In: "header", AllowReserved: true}, kind: parameterScalar, err: "only supported for query"},
		{
			name:  "reserved array",
			param: &openapi.Parameter{In: "query", AllowReserved: true}, kind: parameterArray,
			err: "only supported for scalar",
		},
		{name: "reserved", param: &openapi.Parameter{In: "query", AllowReserved: true}, kind: parameterScalar, style: "form", explode: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			style, explode, err := parameterSerialization(tt.param, tt.kind)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("parameterSerialization() = %q, %v, want %q", style, err, tt.err)
				}
				return
			}
			if err != nil || style != tt.style || explode != tt.explode {
				t.Fatalf("parameterSerialization() = %q, %v, %v", style, explode, err)
			}
		})
	}
}

func TestParameterKindName(t *testing.T) {
	if parameterKindName(parameterArray) != "array" ||
		parameterKindName(parameterObject) != "object" ||
		parameterKindName(parameterScalar) != "scalar" {
		t.Fatal("parameterKindName returned the wrong result")
	}
}

func TestParameterSchemaKindBranches(t *testing.T) {
	components := map[string]*openapi.Schema{
		"Scalar": {Type: openapi.Type{openapi.TypeString}},
	}
	tests := []struct {
		name   string
		schema *openapi.Schema
		kind   parameterKind
		err    string
	}{
		{name: "scalar", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}, kind: parameterScalar},
		{name: "ref", schema: &openapi.Schema{Ref: "#/components/schemas/Scalar"}, kind: parameterScalar},
		{name: "missing ref", schema: &openapi.Schema{Ref: "#/components/schemas/Missing"}, err: "missing component"},
		{name: "bad ref", schema: &openapi.Schema{Ref: "other#/X"}, err: "unsupported $ref"},
		{name: "oneOf", schema: &openapi.Schema{OneOf: []*openapi.Schema{{}}}, err: "oneOf"},
		{name: "anyOf", schema: &openapi.Schema{AnyOf: []*openapi.Schema{{}, {}}}, err: "anyOf"},
		{name: "items implied", schema: &openapi.Schema{Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}}, kind: parameterArray},
		{name: "props implied", schema: &openapi.Schema{Properties: map[string]*openapi.Schema{
			"id": {Type: openapi.Type{openapi.TypeString}},
		}}, kind: parameterObject},
		{name: "unconstrained", schema: &openapi.Schema{}, err: "unconstrained"},
		{name: "null only", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeNull}}, err: "null-only"},
		{name: "union", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString, openapi.TypeInteger}}, err: "union type"},
		{name: "array missing items", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeArray}}, err: "no items"},
		{name: "nested array", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{
			Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
		}}, err: "nested array"},
		{name: "object array", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{
			Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
				"id": {Type: openapi.Type{openapi.TypeString}},
			},
		}}, err: "must be scalar"},
		{name: "array item error", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{
			Ref: "#/components/schemas/Missing",
		}}, err: "array items"},
		{name: "additional", schema: &openapi.Schema{
			Type:                 openapi.Type{openapi.TypeObject},
			AdditionalProperties: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
		}, err: "additionalProperties"},
		{name: "no properties", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeObject}}, err: "require properties"},
		{name: "nil property", schema: &openapi.Schema{
			Type:       openapi.Type{openapi.TypeObject},
			Properties: map[string]*openapi.Schema{"id": nil},
		}, err: "has no schema"},
		{name: "property error", schema: &openapi.Schema{
			Type: openapi.Type{openapi.TypeObject},
			Properties: map[string]*openapi.Schema{
				"id": {Ref: "#/components/schemas/Missing"},
			},
		}, err: "object parameter property"},
		{name: "property array", schema: &openapi.Schema{
			Type: openapi.Type{openapi.TypeObject},
			Properties: map[string]*openapi.Schema{
				"ids": {Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
			},
		}, err: "must be scalar"},
		{name: "object", schema: &openapi.Schema{
			Type: openapi.Type{openapi.TypeObject},
			Properties: map[string]*openapi.Schema{
				"id": {Type: openapi.Type{openapi.TypeString}},
			},
		}, kind: parameterObject},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kind, err := parameterSchemaKind(tt.schema, components, 0)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("parameterSchemaKind() = %v, %v, want %q", kind, err, tt.err)
				}
				return
			}
			if err != nil || kind != tt.kind {
				t.Fatalf("parameterSchemaKind() = %v, %v, want %v", kind, err, tt.kind)
			}
		})
	}
	if _, err := parameterSchemaKind(&openapi.Schema{}, components, maxSchemaDepth+1); err == nil {
		t.Fatal("deep parameter succeeded")
	}
}

func TestBuildRequestBodyBranches(t *testing.T) {
	object := &openapi.Schema{Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
		"name": {Type: openapi.Type{openapi.TypeString}},
	}}
	tests := []struct {
		name string
		body *openapi.RequestBody
		any  bool
		err  string
		kind bodyKind
	}{
		{name: "nil", body: nil},
		{name: "empty", body: &openapi.RequestBody{}, err: "no supported content"},
		{
			name: "json no schema",
			body: &openapi.RequestBody{Content: map[string]*openapi.MediaType{
				"application/json": {},
			}},
			err: "has no schema",
		},
		{
			name: "json any",
			body: &openapi.RequestBody{Content: map[string]*openapi.MediaType{
				"application/json": {},
			}},
			any: true, kind: bodyJSON,
		},
		{
			name: "form no schema",
			body: &openapi.RequestBody{Content: map[string]*openapi.MediaType{
				"application/x-www-form-urlencoded": {},
			}},
			err: "has no schema",
		},
		{
			name: "form scalar",
			body: &openapi.RequestBody{Content: map[string]*openapi.MediaType{
				"application/x-www-form-urlencoded": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
			}},
			err: "must be an object",
		},
		{
			name: "form",
			body: &openapi.RequestBody{Content: map[string]*openapi.MediaType{
				"application/x-www-form-urlencoded": {Schema: object},
			}},
			kind: bodyForm,
		},
		{
			name: "multipart",
			body: &openapi.RequestBody{Content: map[string]*openapi.MediaType{
				"multipart/form-data": {Schema: object},
			}},
			kind: bodyMultipart,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildRequestBody("POST", "/x", tt.body, nil, tt.any)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("buildRequestBody() = %+v, %v, want %q", got, err, tt.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tt.body == nil {
				if got != nil {
					t.Fatalf("nil body = %+v", got)
				}
				return
			}
			if got.Kind != tt.kind {
				t.Fatalf("kind = %v, want %v", got.Kind, tt.kind)
			}
		})
	}
}

func TestBuildRequestBodyFormValidation(t *testing.T) {
	components := map[string]*openapi.Schema{
		"Array": {Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
		"Object": {Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
			"name": {Type: openapi.Type{openapi.TypeString}},
		}},
		"Nested": {Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
			"child": {Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
				"name": {Type: openapi.Type{openapi.TypeString}},
			}},
		}},
		"Mixed": {
			Type:                 openapi.Type{openapi.TypeObject},
			Properties:           map[string]*openapi.Schema{"name": {Type: openapi.Type{openapi.TypeString}}},
			AdditionalProperties: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
		},
		"Map": {
			Type:                 openapi.Type{openapi.TypeObject},
			AdditionalProperties: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
		},
		"Closed": {
			Type:                 openapi.Type{openapi.TypeObject},
			Properties:           map[string]*openapi.Schema{"name": {Type: openapi.Type{openapi.TypeString}}},
			AdditionalProperties: booleanSchema(false),
		},
		"ClosedEmpty": {
			Type:                 openapi.Type{openapi.TypeObject},
			AdditionalProperties: booleanSchema(false),
		},
	}
	tests := []struct {
		name string
		ref  string
		err  string
	}{
		{name: "array", ref: "Array", err: "must be an object"},
		{name: "nested", ref: "Nested", err: "nested objects"},
		{name: "mixed", ref: "Mixed", err: "additionalProperties"},
		{name: "object", ref: "Object"},
		{name: "map", ref: "Map"},
		{name: "closed", ref: "Closed"},
		{name: "closed empty", ref: "ClosedEmpty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := &openapi.RequestBody{Content: map[string]*openapi.MediaType{
				"application/x-www-form-urlencoded": {Schema: &openapi.Schema{Ref: "#/components/schemas/" + tt.ref}},
			}}
			_, err := buildRequestBody("POST", "/x", body, components, false)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("buildRequestBody() = %v, want %q", err, tt.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMediaRanks(t *testing.T) {
	tests := []struct {
		media string
		body  bodyKind
	}{
		{"application/json", bodyJSON},
		{"application/problem+json", bodyJSON},
		{"application/x-www-form-urlencoded", bodyForm},
		{"multipart/form-data", bodyMultipart},
		{"text/plain", bodyText},
		{"text/html", bodyText},
		{"application/octet-stream", bodyStream},
		{"image/png", bodyBinary},
	}
	for _, tt := range tests {
		if _, kind := bodyMediaRank(tt.media); kind != tt.body {
			t.Errorf("bodyMediaRank(%q) = %v, want %v", tt.media, kind, tt.body)
		}
	}
	if _, kind := responseMediaRank("text/csv"); kind != responseText {
		t.Errorf("responseMediaRank(text/csv) = %v", kind)
	}
	if _, kind := responseMediaRank("image/png"); kind != responseStream {
		t.Errorf("responseMediaRank(image/png) = %v", kind)
	}
	if _, kind := responseMediaRank("text/event-stream"); kind != responseStream {
		t.Errorf("responseMediaRank(text/event-stream) = %v", kind)
	}
	if got := mediaBase(" Application/JSON; charset=utf-8 "); got != "application/json" {
		t.Errorf("mediaBase() = %q", got)
	}
	if _, _, _, ok := pickRequestBodyContent(nil); ok {
		t.Fatal("empty content selected")
	}
	mediaType, _, kind, ok := pickRequestBodyContent(map[string]*openapi.MediaType{
		"text/html":                         {},
		"image/png":                         {},
		"application/json":                  {},
		"application/x-www-form-urlencoded": {},
	})
	if !ok || mediaType != "application/json" || kind != bodyJSON {
		t.Fatalf("pickRequestBodyContent() = %q, %v, %v", mediaType, kind, ok)
	}
}

func TestBuildOperationErrors(t *testing.T) {
	valid := jsonResponse(&openapi.Schema{Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
		"id": {Type: openapi.Type{openapi.TypeString}},
	}})
	tests := []struct {
		name string
		op   *openapi.Operation
		want string
	}{
		{
			name: "failure body",
			op: &openapi.Operation{OperationID: "get", Responses: openapi.Responses{
				"200": valid,
				"500": {Description: "error", Content: map[string]*openapi.MediaType{
					"application/json": {},
				}},
			}},
			want: "has no schema",
		},
		{
			name: "stream and headers",
			op: &openapi.Operation{OperationID: "get", Responses: openapi.Responses{
				"200": {
					Description: "stream",
					Headers: map[string]*openapi.Header{
						"ETag": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
					},
					Content: map[string]*openapi.MediaType{"application/octet-stream": {}},
				},
			}},
			want: "streaming responses cannot be combined",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := buildOperation(&openapi.Document{}, &openapi.PathItem{}, tt.op, "GET", "/x", false)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("buildOperation() = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestBuildOperationHead(t *testing.T) {
	op := &openapi.Operation{OperationID: "head", Responses: openapi.Responses{
		"200": jsonResponse(&openapi.Schema{Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
			"id": {Type: openapi.Type{openapi.TypeString}},
		}}),
		"404": jsonResponse(&openapi.Schema{Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
			"error": {Type: openapi.Type{openapi.TypeString}},
		}}),
	}}
	ir, err := buildOperation(&openapi.Document{}, &openapi.PathItem{}, op, "HEAD", "/x", false)
	if err != nil {
		t.Fatal(err)
	}
	if ir.Success.Kind != responseNone || ir.Failures[0].Kind != responseNone {
		t.Fatalf("HEAD responses = %+v, %+v", ir.Success, ir.Failures)
	}
}
