package engine

import (
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func TestResolveParameter(t *testing.T) {
	components := map[string]*openapi.Parameter{
		"Limit": {Name: "limit", In: "query", Schema: matrixString()},
		"Alias": {Ref: "#/components/parameters/Limit"},
		"Cycle": {Ref: "#/components/parameters/Cycle"},
	}
	target, err := resolveParameter(components, &openapi.Parameter{
		Ref: "#/components/parameters/Alias",
	})
	if err != nil {
		t.Fatalf("resolveParameter() error = %v", err)
	}
	if target.Name != "limit" || target.In != "query" {
		t.Fatalf("resolveParameter() = %+v", target)
	}
	for _, tt := range []struct {
		ref  string
		want string
	}{
		{ref: "#/components/parameters/Cycle", want: "cyclic parameter reference"},
		{ref: "other.yaml#/components/parameters/Limit", want: "unsupported parameter reference"},
		{ref: "#/components/parameters/Missing", want: `parameter component "Missing" is missing`},
	} {
		_, err := resolveParameter(components, &openapi.Parameter{Ref: tt.ref})
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Fatalf("resolveParameter(%q) = %v, want %q", tt.ref, err, tt.want)
		}
	}
}

func TestResolveRequestBodyAndHeader(t *testing.T) {
	bodies := map[string]*openapi.RequestBody{
		"Create": {Content: matrixJSON(matrixString())},
	}
	body, err := resolveRequestBody(bodies, &openapi.RequestBody{
		Ref: "#/components/requestBodies/Create",
	})
	if err != nil || body.Content == nil {
		t.Fatalf("resolveRequestBody() = %+v, %v", body, err)
	}

	headers := map[string]*openapi.Header{
		"Rate":  {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}},
		"Alias": {Ref: "#/components/headers/Rate"},
	}
	header, err := resolveHeader(headers, &openapi.Header{
		Ref: "#/components/headers/Alias",
	})
	if err != nil || header.Schema == nil {
		t.Fatalf("resolveHeader() = %+v, %v", header, err)
	}
	if _, err := resolveHeader(headers, &openapi.Header{
		Ref: "#/components/headers/Missing",
	}); err == nil {
		t.Fatal("resolveHeader(missing) error = nil")
	}
}
