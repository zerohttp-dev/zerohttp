package engine

import (
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func TestOperationParameterPointer(t *testing.T) {
	got := OperationParameterPointer(&Operation{
		Path:   "/users/{id}",
		Method: "GET",
	}, "id")
	if want := "#/paths/~1users~1{id}/get/parameters/id"; got != want {
		t.Fatalf("OperationParameterPointer() = %q, want %q", got, want)
	}
}

func TestFindQueryParameter(t *testing.T) {
	query := &Parameter{Name: "limit", In: "query"}
	op := &Operation{NonPathParameters: []*Parameter{
		{Name: "limit", In: "header"},
		query,
	}}

	if got := FindQueryParameter(op, "limit"); got != query {
		t.Fatalf("FindQueryParameter() = %+v, want query parameter", got)
	}
	if got := FindQueryParameter(op, "missing"); got != nil {
		t.Fatalf("FindQueryParameter(missing) = %+v, want nil", got)
	}
}

func TestHasPaginationHeaderNames(t *testing.T) {
	if HasPaginationHeaderNames(nil) {
		t.Fatal("HasPaginationHeaderNames(nil) = true")
	}
	if HasPaginationHeaderNames([]string{"X-Total", "X-Total-Pages", "X-Page"}) {
		t.Fatal("HasPaginationHeaderNames(partial) = true")
	}
	if !HasPaginationHeaderNames([]string{"X-TOTAL", "x-total-pages", "X-Page", "x-per-page"}) {
		t.Fatal("HasPaginationHeaderNames(case-insensitive) = false")
	}
}

func TestUniqueResultField(t *testing.T) {
	used := map[string]bool{"Status": true, "Status2": true}
	if got := UniqueResultField("Status", used, "Status"); got != "Status3" {
		t.Fatalf("UniqueResultField(collision) = %q, want Status3", got)
	}
	if got := UniqueResultField("Value", used, "HeaderValue"); got != "HeaderValue" {
		t.Fatalf("UniqueResultField(fallback) = %q, want HeaderValue", got)
	}
	if got := UniqueResultField("", used, "Status"); got != "Status4" {
		t.Fatalf("UniqueResultField(empty) = %q, want Status4", got)
	}
}

func TestIsEmptySchema(t *testing.T) {
	if !IsEmptySchema(nil) {
		t.Fatal("IsEmptySchema(nil) = false")
	}
	if !IsEmptySchema(&openapi.Schema{}) {
		t.Fatal("IsEmptySchema(empty) = false")
	}
	if IsEmptySchema(&openapi.Schema{Type: openapi.Type{openapi.TypeString}}) {
		t.Fatal("IsEmptySchema(string) = true")
	}
}

func TestHasNullType(t *testing.T) {
	if !HasNullType(openapi.Type{openapi.TypeString, openapi.TypeNull}) {
		t.Fatal("HasNullType(string|null) = false")
	}
	if HasNullType(openapi.Type{openapi.TypeString}) {
		t.Fatal("HasNullType(string) = true")
	}
}

func TestNullableAnyOf(t *testing.T) {
	null := &openapi.Schema{Type: openapi.Type{openapi.TypeNull}}
	name := &openapi.Schema{Type: openapi.Type{openapi.TypeString}}

	if !NullableAnyOf(&openapi.Schema{AnyOf: []*openapi.Schema{null, name}}) {
		t.Fatal("NullableAnyOf(null, name) = false")
	}
	if !NullableAnyOf(&openapi.Schema{AnyOf: []*openapi.Schema{name, null}}) {
		t.Fatal("NullableAnyOf(name, null) = false")
	}
	if NullableAnyOf(&openapi.Schema{AnyOf: []*openapi.Schema{name, name}}) {
		t.Fatal("NullableAnyOf(name, name) = true")
	}
	if NullableAnyOf(&openapi.Schema{AnyOf: []*openapi.Schema{null, name, name}}) {
		t.Fatal("NullableAnyOf(three branches) = true")
	}
}

func TestHasRateLimitHeaders(t *testing.T) {
	if !HasRateLimitHeaders([]string{"Retry-After"}) {
		t.Fatal("HasRateLimitHeaders(Retry-After) = false")
	}
	if !HasRateLimitHeaders([]string{"X-RateLimit-Limit"}) {
		t.Fatal("HasRateLimitHeaders(X-RateLimit-Limit) = false")
	}
	if HasRateLimitHeaders([]string{"ETag"}) {
		t.Fatal("HasRateLimitHeaders(ETag) = true")
	}
}

func TestIsStatusWildcard(t *testing.T) {
	if !IsStatusWildcard("4XX") {
		t.Fatal("IsStatusWildcard(4XX) = false")
	}
	for _, code := range []string{"404", "4X", "4xx", "40X"} {
		if IsStatusWildcard(code) {
			t.Fatalf("IsStatusWildcard(%q) = true", code)
		}
	}
}
