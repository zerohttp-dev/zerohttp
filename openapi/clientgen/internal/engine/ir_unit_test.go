package engine

import (
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func TestParameterSerialization(t *testing.T) {
	tests := []struct {
		name    string
		param   *openapi.Parameter
		kind    ParameterKind
		style   string
		explode bool
		err     string
	}{
		{name: "path default", param: &openapi.Parameter{In: "path"}, kind: ParameterScalar, style: "simple"},
		{name: "path label", param: &openapi.Parameter{In: "path", Style: "label"}, kind: ParameterScalar, err: "not supported for path"},
		{name: "query default", param: &openapi.Parameter{In: "query"}, kind: ParameterScalar, style: "form", explode: true},
		{
			name:  "space scalar",
			param: &openapi.Parameter{In: "query", Style: "spaceDelimited"}, kind: ParameterScalar,
			err: "requires an array",
		},
		{
			name:  "space explode",
			param: &openapi.Parameter{In: "query", Style: "spaceDelimited", Explode: new(true)}, kind: ParameterArray,
			err: "requires explode=false",
		},
		{name: "space", param: &openapi.Parameter{In: "query", Style: "spaceDelimited", Explode: new(false)}, kind: ParameterArray, style: "spaceDelimited"},
		{name: "space default explode", param: &openapi.Parameter{In: "query", Style: "spaceDelimited"}, kind: ParameterArray, style: "spaceDelimited"},
		{name: "pipe default explode", param: &openapi.Parameter{In: "query", Style: "pipeDelimited"}, kind: ParameterArray, style: "pipeDelimited"},
		{
			name:  "deep scalar",
			param: &openapi.Parameter{In: "query", Style: "deepObject"}, kind: ParameterScalar,
			err: "requires an object",
		},
		{
			name:  "deep no explode",
			param: &openapi.Parameter{In: "query", Style: "deepObject", Explode: new(false)}, kind: ParameterObject,
			err: "requires explode=true",
		},
		{name: "deep", param: &openapi.Parameter{In: "query", Style: "deepObject"}, kind: ParameterObject, style: "deepObject", explode: true},
		{name: "pipe", param: &openapi.Parameter{In: "query", Style: "pipeDelimited", Explode: new(false)}, kind: ParameterArray, style: "pipeDelimited"},
		{name: "unknown query", param: &openapi.Parameter{In: "query", Style: "matrix"}, kind: ParameterScalar, err: "not supported for query"},
		{name: "header default", param: &openapi.Parameter{In: "header"}, kind: ParameterArray, style: "simple"},
		{name: "header form", param: &openapi.Parameter{In: "header", Style: "form"}, kind: ParameterScalar, err: "not supported for header"},
		{name: "cookie default", param: &openapi.Parameter{In: "cookie"}, kind: ParameterScalar, style: "form", explode: true},
		{name: "cookie simple", param: &openapi.Parameter{In: "cookie", Style: "simple"}, kind: ParameterScalar, err: "not supported for cookie"},
		{name: "cookie object", param: &openapi.Parameter{In: "cookie"}, kind: ParameterObject, err: "object cookie"},
		{name: "reserved header", param: &openapi.Parameter{In: "header", AllowReserved: true}, kind: ParameterScalar, err: "only supported for query"},
		{
			name:  "reserved array",
			param: &openapi.Parameter{In: "query", AllowReserved: true}, kind: ParameterArray,
			err: "only supported for scalar",
		},
		{name: "reserved", param: &openapi.Parameter{In: "query", AllowReserved: true}, kind: ParameterScalar, style: "form", explode: true},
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
	if parameterKindName(ParameterArray) != "array" ||
		parameterKindName(ParameterObject) != "object" ||
		parameterKindName(ParameterScalar) != "scalar" {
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
		kind   ParameterKind
		err    string
	}{
		{name: "scalar", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}, kind: ParameterScalar},
		{name: "ref", schema: &openapi.Schema{Ref: "#/components/schemas/Scalar"}, kind: ParameterScalar},
		{name: "missing ref", schema: &openapi.Schema{Ref: "#/components/schemas/Missing"}, err: "missing component"},
		{name: "bad ref", schema: &openapi.Schema{Ref: "other#/X"}, err: "unsupported $ref"},
		{name: "oneOf", schema: &openapi.Schema{OneOf: []*openapi.Schema{{}}}, err: "oneOf"},
		{name: "anyOf", schema: &openapi.Schema{AnyOf: []*openapi.Schema{{}, {}}}, err: "anyOf"},
		{name: "items implied", schema: &openapi.Schema{Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}}, kind: ParameterArray},
		{name: "props implied", schema: &openapi.Schema{Properties: map[string]*openapi.Schema{
			"id": {Type: openapi.Type{openapi.TypeString}},
		}}, kind: ParameterObject},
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
		}, kind: ParameterObject},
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
	if _, err := parameterSchemaKind(&openapi.Schema{}, components, MaxSchemaDepth+1); err == nil {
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
		kind BodyKind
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
			any: true, kind: BodyJSON,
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
			kind: BodyForm,
		},
		{
			name: "multipart",
			body: &openapi.RequestBody{Content: map[string]*openapi.MediaType{
				"multipart/form-data": {Schema: object},
			}},
			kind: BodyMultipart,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildRequestBody("POST", "/x", tt.body, nil, BuildOptions{AllowAny: tt.any})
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
		"NestedArrays": {
			Type: openapi.Type{openapi.TypeObject},
			Properties: map[string]*openapi.Schema{
				"matrix": {Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{
					Type:  openapi.Type{openapi.TypeArray},
					Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
				}},
			},
		},
	}
	tests := []struct {
		name string
		ref  string
		err  string
	}{
		{name: "array", ref: "Array", err: "must be an object"},
		{name: "nested", ref: "Nested"},
		{name: "mixed", ref: "Mixed", err: "additionalProperties"},
		{name: "object", ref: "Object"},
		{name: "map", ref: "Map"},
		{name: "closed", ref: "Closed"},
		{name: "closed empty", ref: "ClosedEmpty"},
		{name: "nested arrays", ref: "NestedArrays", err: "nested arrays"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := &openapi.RequestBody{Content: map[string]*openapi.MediaType{
				"application/x-www-form-urlencoded": {Schema: &openapi.Schema{Ref: "#/components/schemas/" + tt.ref}},
			}}
			_, err := buildRequestBody("POST", "/x", body, components, BuildOptions{})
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
		body  BodyKind
	}{
		{"application/json", BodyJSON},
		{"application/problem+json", BodyJSON},
		{"application/x-www-form-urlencoded", BodyForm},
		{"multipart/form-data", BodyMultipart},
		{"text/plain", BodyText},
		{"text/html", BodyText},
		{"application/octet-stream", BodyStream},
		{"image/png", BodyBinary},
	}
	for _, tt := range tests {
		if _, kind := bodyMediaRank(tt.media); kind != tt.body {
			t.Errorf("bodyMediaRank(%q) = %v, want %v", tt.media, kind, tt.body)
		}
	}
	if _, kind := responseMediaRank("text/csv"); kind != ResponseText {
		t.Errorf("responseMediaRank(text/csv) = %v", kind)
	}
	if _, kind := responseMediaRank("image/png"); kind != ResponseStream {
		t.Errorf("responseMediaRank(image/png) = %v", kind)
	}
	if _, kind := responseMediaRank("text/event-stream"); kind != ResponseStream {
		t.Errorf("responseMediaRank(text/event-stream) = %v", kind)
	}
	if got := MediaBase(" Application/JSON; charset=utf-8 "); got != "application/json" {
		t.Errorf("MediaBase() = %q", got)
	}
	if _, _, _, ok := pickRequestBodyContent(nil, ""); ok {
		t.Fatal("empty content selected")
	}
	mediaType, _, kind, ok := pickRequestBodyContent(map[string]*openapi.MediaType{
		"text/html":                         {},
		"image/png":                         {},
		"application/json":                  {},
		"application/x-www-form-urlencoded": {},
	}, "")
	if !ok || mediaType != "application/json" || kind != BodyJSON {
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
			_, err := buildOperation(&openapi.Document{}, &openapi.PathItem{}, tt.op, "GET", "/x", BuildOptions{})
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
	ir, err := buildOperation(&openapi.Document{}, &openapi.PathItem{}, op, "HEAD", "/x", BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if ir.Success.Kind != ResponseNone || ir.Failures[0].Kind != ResponseNone {
		t.Fatalf("HEAD responses = %+v, %+v", ir.Success, ir.Failures)
	}
}

func TestPickRequestBodyContentPreference(t *testing.T) {
	content := map[string]*openapi.MediaType{
		"application/json":                  {},
		"application/x-www-form-urlencoded": {},
		"multipart/form-data":               {},
	}
	tests := []struct {
		name      string
		content   map[string]*openapi.MediaType
		preferred string
		want      string
		kind      BodyKind
	}{
		{"default", content, "", "application/json", BodyJSON},
		{"form", content, "application/x-www-form-urlencoded", "application/x-www-form-urlencoded", BodyForm},
		{"parameters and case", content, "Multipart/Form-Data; boundary=x", "multipart/form-data", BodyMultipart},
		{"not declared", content, "text/plain", "application/json", BodyJSON},
		{
			"nil preferred",
			map[string]*openapi.MediaType{"application/json": {}, "text/plain": nil},
			"text/plain",
			"application/json",
			BodyJSON,
		},
		{
			"blank preferred",
			map[string]*openapi.MediaType{"": {}, "application/json": {}},
			" ",
			"application/json",
			BodyJSON,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mediaType, _, kind, ok := pickRequestBodyContent(tt.content, tt.preferred)
			if !ok || mediaType != tt.want || kind != tt.kind {
				t.Fatalf("pickRequestBodyContent() = %q, %v, %v; want %q, %v", mediaType, kind, ok, tt.want, tt.kind)
			}
		})
	}
}
