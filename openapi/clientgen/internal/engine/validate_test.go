package engine

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func parseSchemaDocument(t *testing.T, data string) *openapi.Document {
	t.Helper()
	var doc openapi.Document
	if err := json.Unmarshal([]byte(data), &doc); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	return &doc
}

func schemaDocument(schema string) string {
	return fmt.Sprintf(`{
		"openapi": "3.1.0",
		"info": {"title": "Validation API", "version": "1.0.0"},
		"paths": {"/x": {"get": {"operationId": "getX", "responses": {
			"200": {"description": "ok", "content": {"application/json": {"schema": %s}}}
		}}}}
	}`, schema)
}

func TestValidateDocumentSchemas(t *testing.T) {
	tests := []struct {
		name string
		doc  string
		want string
	}{
		{
			name: "component keyword",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"components": {"schemas": {"Bad": {"type": "object", "patternProperties": {}}}},
				"paths": {}
			}`,
			want: "#/components/schemas/Bad: unsupported schema keywords: patternProperties",
		},
		{
			name: "response keyword",
			doc:  schemaDocument(`{"type": "object", "properties": {"id": {"type": "string", "format": "uuid", "contentSchema": {}}}}`),
			want: "/properties/id: unsupported schema keywords: contentSchema",
		},
		{
			name: "unselected media",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"paths": {"/x": {"get": {"operationId": "getX", "responses": {
					"200": {"description": "ok", "content": {
						"application/json": {"schema": {"type": "string"}},
						"text/plain": {"schema": {"type": "array", "prefixItems": [{"type": "string"}]}}
					}}
				}}}}
			}`,
			want: "/content/text~1plain/schema: unsupported schema keywords: prefixItems",
		},
		{
			name: "request keyword",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"paths": {"/x": {"post": {"operationId": "postX",
					"requestBody": {"content": {"application/json": {"schema": {"type": "object", "unevaluatedProperties": false}}}},
					"responses": {"204": {"description": "none"}}
				}}}
			}`,
			want: "requestBody/content/application~1json/schema: unsupported schema keywords: unevaluatedProperties",
		},
		{
			name: "parameter keyword",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"paths": {"/x": {"get": {"operationId": "getX",
					"parameters": [{"name": "q", "in": "query", "schema": {"contains": {"type": "string"}}}],
					"responses": {"204": {"description": "none"}}
				}}}
			}`,
			want: "parameters/0/schema: unsupported schema keywords: contains",
		},
		{
			name: "header keyword",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"paths": {"/x": {"get": {"operationId": "getX", "responses": {
					"200": {"description": "ok", "headers": {"X-Test": {"schema": {"propertyNames": {"type": "string"}}}}}
				}}}}
			}`,
			want: "headers/X-Test/schema: unsupported schema keywords: propertyNames",
		},
		{
			name: "encoding header keyword",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"paths": {"/x": {"post": {"operationId": "postX",
					"requestBody": {"content": {"multipart/form-data": {
						"schema": {"type": "object"},
						"encoding": {"file": {"headers": {"X-Part": {"schema": {"dependentSchemas": {}}}}}}
					}}},
					"responses": {"204": {"description": "none"}}
				}}}
			}`,
			want: "encoding/file/headers/X-Part/schema: unsupported schema keywords: dependentSchemas",
		},
		{
			name: "component response keyword",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"components": {"responses": {"R": {"description": "ok", "content": {
					"application/json": {"schema": {"type": "array", "prefixItems": []}}
				}}}},
				"paths": {}
			}`,
			want: "components/responses/R/content/application~1json/schema: unsupported schema keywords: prefixItems",
		},
		{
			name: "component parameter keyword",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"components": {"parameters": {"P": {"name": "q", "in": "query", "schema": {"type": "array", "prefixItems": []}}}},
				"paths": {}
			}`,
			want: "components/parameters/P/schema: unsupported schema keywords: prefixItems",
		},
		{
			name: "component request body keyword",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"components": {"requestBodies": {"B": {"content": {
					"application/json": {"schema": {"type": "array", "prefixItems": []}}
				}}}},
				"paths": {}
			}`,
			want: "components/requestBodies/B/content/application~1json/schema: unsupported schema keywords: prefixItems",
		},
		{
			name: "component header keyword",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"components": {"headers": {"H": {"schema": {"type": "array", "prefixItems": []}}}},
				"paths": {}
			}`,
			want: "components/headers/H/schema: unsupported schema keywords: prefixItems",
		},
		{
			name: "path item parameter keyword",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"paths": {"/x": {"parameters": [{"name": "q", "in": "query", "schema": {"contains": {}}}]}}
			}`,
			want: "paths/~1x/parameters/0/schema: unsupported schema keywords: contains",
		},
		{
			name: "conditional",
			doc:  schemaDocument(`{"type": "object", "if": {"type": "object"}, "then": {"type": "object"}}`),
			want: "unsupported schema keywords: if, then",
		},
		{
			name: "nested items keyword",
			doc:  schemaDocument(`{"type": "array", "items": {"prefixItems": []}}`),
			want: "/items: unsupported schema keywords: prefixItems",
		},
		{
			name: "nested additional properties keyword",
			doc:  schemaDocument(`{"type": "object", "additionalProperties": {"prefixItems": []}}`),
			want: "/additionalProperties: unsupported schema keywords: prefixItems",
		},
		{
			name: "nested allOf keyword",
			doc:  schemaDocument(`{"allOf": [{"prefixItems": []}]}`),
			want: "/allOf/0: unsupported schema keywords: prefixItems",
		},
		{
			name: "nested anyOf keyword",
			doc:  schemaDocument(`{"anyOf": [{"type": "null"}, {"prefixItems": []}]}`),
			want: "/anyOf/1: unsupported schema keywords: prefixItems",
		},
		{
			name: "nested oneOf keyword",
			doc:  schemaDocument(`{"oneOf": [{"prefixItems": []}]}`),
			want: "/oneOf/0: unsupported schema keywords: prefixItems",
		},
		{
			name: "not",
			doc:  schemaDocument(`{"not": {"type": "string"}}`),
			want: "not is not supported",
		},
		{
			name: "discriminator on allOf",
			doc: schemaDocument(
				`{"type": "object", "allOf": [{"type": "object"}], "discriminator": {"propertyName": "kind"}}`,
			),
			want: "discriminator on allOf is not supported",
		},
		{
			name: "oneOf and anyOf",
			doc: schemaDocument(
				`{"oneOf": [{"type": "string"}], "anyOf": [{"type": "integer"}]}`,
			),
			want: "oneOf and anyOf cannot be combined",
		},
		{
			name: "nullable oneOf",
			doc: schemaDocument(
				`{"type": ["object", "null"], "oneOf": [{"type": "object"}]}`,
			),
			want: "nullable oneOf or anyOf is not supported",
		},
		{
			name: "unknown type in union",
			doc:  schemaDocument(`{"type": ["string", "bogus"]}`),
			want: `unsupported type "bogus"`,
		},
		{
			name: "duplicate type",
			doc:  schemaDocument(`{"type": ["string", "string"]}`),
			want: `duplicate type "string"`,
		},
		{
			name: "ref sibling",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"components": {"schemas": {
					"Base": {"type": "object"},
					"Bad": {"$ref": "#/components/schemas/Base", "type": "object", "format": "x",
						"items": {"type": "string"}, "properties": {}, "additionalProperties": {"type": "string"},
						"required": ["id"], "enum": ["a"], "anyOf": [{"type": "string"}, {"type": "null"}],
						"oneOf": [{"type": "string"}], "discriminator": {"propertyName": "kind"}}
				}},
				"paths": {}
			}`,
			want: `$ref has unsupported sibling keywords: type, format, items, properties, additionalProperties, required, enum, anyOf, oneOf, discriminator`,
		},
		{
			name: "nullable keyword",
			doc:  schemaDocument(`{"type": "string", "nullable": true}`),
			want: "unsupported schema keywords: nullable",
		},
		{
			name: "operation callbacks",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"paths": {"/x": {"post": {"operationId": "postX",
					"callbacks": {"onEvent": {"{$request.body#/url}": {"post": {"responses": {"204": {"description": "none"}}}}}},
					"responses": {"204": {"description": "none"}}
				}}}
			}`,
			want: "/callbacks: callbacks are not supported",
		},
		{
			name: "response links",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"paths": {"/x": {"get": {"operationId": "getX", "responses": {
					"200": {"description": "ok", "links": {"next": {"operationId": "getX"}}}
				}}}}
			}`,
			want: "/links: links are not supported",
		},
		{
			name: "header content",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"paths": {"/x": {"get": {"operationId": "getX", "responses": {
					"200": {"description": "ok", "headers": {
						"X-Meta": {"content": {"application/json": {"schema": {"type": "string"}}}}
					}}
				}}}}
			}`,
			want: "headers/X-Meta/content: header content is not supported",
		},
		{
			name: "parameter content",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"paths": {"/x": {"get": {"operationId": "getX",
					"parameters": [{"name": "q", "in": "query",
						"content": {"application/json": {"schema": {"type": "string"}}}}],
					"responses": {"204": {"description": "none"}}
				}}}
			}`,
			want: "parameters/0/content: parameter content is not supported",
		},
		{
			name: "component callbacks",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"components": {"callbacks": {"OnEvent": {"expr": {"post": {"responses": {"204": {"description": "none"}}}}}}},
				"paths": {}
			}`,
			want: "#/components/callbacks: callbacks are not supported",
		},
		{
			name: "component links",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"components": {"links": {"Next": {"operationId": "getX"}}},
				"paths": {}
			}`,
			want: "#/components/links: links are not supported",
		},
		{
			name: "response encoding",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"paths": {"/x": {"get": {"operationId": "getX", "responses": {
					"200": {"description": "ok", "content": {
						"application/json": {"schema": {"type": "string"}, "encoding": {"x": {}}}
					}}
				}}}}
			}`,
			want: "encoding is not supported for responses",
		},
		{
			name: "non-scalar text body",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"paths": {"/x": {"post": {"operationId": "postX",
					"requestBody": {"content": {"text/csv": {
						"schema": {"type": "array", "items": {"type": "string"}}
					}}},
					"responses": {"204": {"description": "none"}}
				}}}
			}`,
			want: "text request body must have a scalar schema",
		},
		{
			name: "webhooks",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"webhooks": {"onEvent": {"post": {"responses": {"204": {"description": "none"}}}}},
				"paths": {}
			}`,
			want: "#/webhooks: webhooks are not supported",
		},
		{
			name: "path item components",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"components": {"pathItems": {"Item": {"get": {"responses": {"204": {"description": "none"}}}}}},
				"paths": {}
			}`,
			want: "#/components/pathItems: path item components are not supported",
		},
		{
			name: "encoding on non-form body",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"paths": {"/x": {"post": {"operationId": "postX",
					"requestBody": {"content": {"application/json": {
						"schema": {"type": "string"},
						"encoding": {"name": {}}
					}}},
					"responses": {"204": {"description": "none"}}
				}}}
			}`,
			want: "encoding is only supported for form bodies",
		},
		{
			name: "form encoding content type",
			doc: `{
				"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
				"paths": {"/x": {"post": {"operationId": "postX",
					"requestBody": {"content": {"application/x-www-form-urlencoded": {
						"schema": {"type": "object", "properties": {"meta": {"type": "object"}}},
						"encoding": {"meta": {"contentType": "application/xml"}}
					}}},
					"responses": {"204": {"description": "none"}}
				}}}
			}`,
			want: "contentType applies only to multipart bodies",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateDocumentSchemas(parseSchemaDocument(t, tt.doc))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("validateDocumentSchemas() = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestValidateDocumentSchemasAllowsAnnotationsAndRefDirections(t *testing.T) {
	doc := parseSchemaDocument(t, `{
		"openapi": "3.1.0", "info": {"title": "T", "version": "1"},
		"components": {
			"schemas": {
				"Base": {"type": "string", "$comment": "annotation", "x-internal": true},
				"Good": {"type": "object", "properties": {
					"value": {"$ref": "#/components/schemas/Base", "readOnly": true, "writeOnly": true},
					"annotated": {"$ref": "#/components/schemas/Base", "default": "x",
						"examples": ["x"], "contentEncoding": "base64",
						"contentMediaType": "text/plain"},
					"optional": {"anyOf": [{"type": "string"}, {"type": "null"}]},
					"optionalFirst": {"anyOf": [{"type": "null"}, {"type": "string"}]},
					"list": {"type": "array", "items": {"type": "string"}},
					"map": {"type": "object", "additionalProperties": {"type": "integer"}},
					"merged": {"allOf": [{"type": "object"}, {"type": "object"}]},
					"choice": {"oneOf": [{"type": "string"}, {"type": "integer"}]}
				}}
			},
			"headers": {"Empty": null}
		},
		"paths": {
			"/nil": null,
			"/x": {"get": {"operationId": "getX", "responses": {
				"200": {"description": "ok",
					"headers": {"X-Null": null},
					"content": {
						"application/json": {"schema": {"$ref": "#/components/schemas/Good"}, "encoding": {"file": null}},
						"application/x-empty": null
					}
				}
			}}}
		}
	}`)
	if err := validateDocumentSchemas(doc); err != nil {
		t.Fatalf("validateDocumentSchemas() error = %v", err)
	}
}

func TestValidateDocumentSchemasNilDocument(t *testing.T) {
	if err := validateDocumentSchemas(nil); err != nil {
		t.Fatalf("validateDocumentSchemas(nil) error = %v", err)
	}
	if err := validateSchemaAt(nil, "#/nil", 0); err != nil {
		t.Fatalf("validateSchemaAt(nil) error = %v", err)
	}
}

func TestValidateSchemaAtDepthLimit(t *testing.T) {
	schema := &openapi.Schema{Type: openapi.Type{openapi.TypeString}}
	for range MaxSchemaDepth + 1 {
		schema = &openapi.Schema{Type: openapi.Type{openapi.TypeArray}, Items: schema}
	}
	err := validateSchemaAt(schema, "#/deep", 0)
	if err == nil || !strings.Contains(err.Error(), "too deep") {
		t.Fatalf("validateSchemaAt() = %v, want depth error", err)
	}
}

func TestBuildIRRejectsUnsupportedSchemaKeywords(t *testing.T) {
	doc := parseSchemaDocument(t, schemaDocument(`{"type": "array", "prefixItems": [{"type": "string"}]}`))
	_, err := BuildIR(doc, BuildOptions{})
	if err == nil || !strings.Contains(err.Error(), "prefixItems") {
		t.Fatalf("BuildIR() = %v", err)
	}
}
