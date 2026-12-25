package engine

import (
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func TestUniqueArgName(t *testing.T) {
	if got := UniqueArgName("  ", map[string]bool{}); got != "value" {
		t.Fatalf("UniqueArgName() = %q, want value", got)
	}
	if got := UniqueArgName("ctx", map[string]bool{"ctx": true, "ctx2": true}); got != "ctx3" {
		t.Fatalf("UniqueArgName() = %q, want ctx3", got)
	}
}

func TestBuildIR_NilEntries(t *testing.T) {
	doc := testDoc(jsonResponse(stringSchema()))
	doc.Paths["/items"].Parameters = []*openapi.Parameter{nil}
	if _, err := BuildIR(doc, BuildOptions{}); err != nil {
		t.Fatalf("BuildIR() with a nil parameter = %v", err)
	}

	doc = testDoc(jsonResponse(stringSchema()))
	doc.Paths["/items"].Get.Responses = openapi.Responses{
		"200": nil,
		"204": {Description: "No Content"},
	}
	if _, err := BuildIR(doc, BuildOptions{}); err != nil {
		t.Fatalf("BuildIR() with a nil response = %v", err)
	}
}

func TestNamingEmptyInput(t *testing.T) {
	if got := GoExported(""); got != "Value" {
		t.Fatalf("GoExported(\"\") = %q", got)
	}
	if got := GoLocal(""); got != "value" {
		t.Fatalf("GoLocal(\"\") = %q", got)
	}
	if got := exportedWord(""); got != "" {
		t.Fatalf("exportedWord(\"\") = %q", got)
	}
}

func TestDefaultServerURL(t *testing.T) {
	tests := []struct {
		name string
		api  *API
		want string
	}{
		{name: "none", api: &API{}},
		{name: "empty", api: &API{Servers: []openapi.Server{{URL: ""}}}},
		{name: "trimmed", api: &API{Servers: []openapi.Server{{URL: " https://api.example.com "}}}, want: "https://api.example.com"},
		{name: "variables", api: &API{Servers: []openapi.Server{{URL: "https://{region}.example.com"}}}},
		{name: "control", api: &API{Servers: []openapi.Server{{URL: "https://api.example.com\x00"}}}},
		{name: "invalid", api: &API{Servers: []openapi.Server{{URL: "://bad"}}}},
		{name: "unsupported scheme", api: &API{Servers: []openapi.Server{{URL: "ftp://example.com"}}}},
		{name: "missing host", api: &API{Servers: []openapi.Server{{URL: "http://"}}}},
		{name: "valid", api: &API{Servers: []openapi.Server{{URL: "https://api.example.com/v1"}}}, want: "https://api.example.com/v1"},
		{name: "localhost", api: &API{Servers: []openapi.Server{{URL: "http://localhost:8080"}}}, want: "http://localhost:8080"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DefaultServerURL(tt.api); got != tt.want {
				t.Fatalf("DefaultServerURL() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPickJSONContent(t *testing.T) {
	stringSchema := stringSchema()
	tests := []struct {
		name      string
		content   map[string]*openapi.MediaType
		wantKey   string
		wantFound bool
	}{
		{name: "empty", content: nil},
		{name: "json", content: map[string]*openapi.MediaType{"application/json": {Schema: stringSchema}}, wantKey: "application/json", wantFound: true},
		{name: "vendor json", content: map[string]*openapi.MediaType{"application/vnd.api+json": {Schema: stringSchema}}, wantKey: "application/vnd.api+json", wantFound: true},
		{name: "parameter", content: map[string]*openapi.MediaType{"Application/JSON; charset=utf-8": {Schema: stringSchema}}, wantKey: "Application/JSON; charset=utf-8", wantFound: true},
		{name: "preferred", content: map[string]*openapi.MediaType{
			"application/vnd.api+json": {Schema: stringSchema},
			"application/json":         {Schema: stringSchema},
		}, wantKey: "application/json", wantFound: true},
		{name: "sorted", content: map[string]*openapi.MediaType{
			"b+json": {Schema: stringSchema},
			"a+json": {Schema: stringSchema},
		}, wantKey: "a+json", wantFound: true},
		{name: "no json", content: map[string]*openapi.MediaType{"text/plain": {Schema: stringSchema}}},
		{name: "nil json", content: map[string]*openapi.MediaType{"application/json": nil}},
		{name: "nil vendor", content: map[string]*openapi.MediaType{"application/vnd.api+json": nil}},
		{name: "skips nil", content: map[string]*openapi.MediaType{
			"application/json":         nil,
			"application/problem+json": {Schema: stringSchema},
		}, wantKey: "application/problem+json", wantFound: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			key, _, found := pickJSONContent(tt.content)
			if key != tt.wantKey || found != tt.wantFound {
				t.Fatalf("pickJSONContent() = %q, %v, want %q, %v", key, found, tt.wantKey, tt.wantFound)
			}
		})
	}
}
