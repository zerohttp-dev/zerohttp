package golang

import (
	"strings"
	"testing"

	engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

func TestHTTPMethodConstant(t *testing.T) {
	tests := []struct {
		method string
		want   string
	}{
		{"GET", "http.MethodGet"},
		{"HEAD", "http.MethodHead"},
		{"POST", "http.MethodPost"},
		{"PUT", "http.MethodPut"},
		{"PATCH", "http.MethodPatch"},
		{"DELETE", "http.MethodDelete"},
		{"CONNECT", "http.MethodConnect"},
		{"OPTIONS", "http.MethodOptions"},
		{"TRACE", "http.MethodTrace"},
		{"CUSTOM", `"CUSTOM"`},
	}
	for _, tt := range tests {
		if got := httpMethodConstant(tt.method); got != tt.want {
			t.Errorf("httpMethodConstant(%q) = %q, want %q", tt.method, got, tt.want)
		}
	}
}

func TestMethodDoc(t *testing.T) {
	op := &engine.Operation{
		ID:          "getItem",
		Method:      "GET",
		Path:        "/items/{id}",
		Summary:     "Get an item",
		Description: "Longer description",
	}
	doc := methodDoc(op, "GetItem")
	for _, want := range []string{"Get an item", "Longer description", "GET /items/{id}"} {
		if !strings.Contains(doc, want) {
			t.Errorf("methodDoc() = %q, want substring %q", doc, want)
		}
	}

	op.Summary = ""
	op.Description = ""
	doc = methodDoc(op, "GetItem")
	if !strings.Contains(doc, "GetItem performs GET /items/{id}.") {
		t.Errorf("fallback methodDoc() = %q", doc)
	}

	op.Summary = "Same"
	op.Description = "Same"
	doc = methodDoc(op, "GetItem")
	if strings.Count(doc, "Same") != 1 {
		t.Errorf("duplicate description in methodDoc() = %q", doc)
	}

	op.Deprecated = true
	doc = methodDoc(op, "GetItem")
	if !strings.Contains(doc, "Deprecated:") {
		t.Errorf("deprecated methodDoc() = %q", doc)
	}
}

func TestGoPathExpressionRepeatedParameter(t *testing.T) {
	got, err := goPathExpression("/a/{id}/b/{id}", map[string]string{"id": "id"})
	if err != nil {
		t.Fatal(err)
	}
	want := `"/a/" + zhclient.PathParam(id) + "/b/" + zhclient.PathParam(id)`
	if got != want {
		t.Fatalf("goPathExpression() = %q, want %q", got, want)
	}
}

func TestFormatGoError(t *testing.T) {
	if _, err := formatGo("bad.go", "package"); err == nil {
		t.Fatal("formatGo() accepted invalid source")
	}
	got, err := formatGo("good.go", "package good\n")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "package good\n" {
		t.Fatalf("formatGo() = %q", got)
	}
	got, err = formatGo("empty.go", "")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "\n" {
		t.Fatalf("formatGo(empty) = %q, want a newline", got)
	}
}

func TestTypeImportPathsForString(t *testing.T) {
	tests := []struct {
		typ  string
		want []string
	}{
		{typ: "string"},
		{typ: "json.RawMessage", want: []string{`"encoding/json"`}},
		{typ: "time.Time", want: []string{`"time"`}},
		{typ: "[]time.Time", want: []string{`"time"`}},
	}
	for _, tt := range tests {
		got := typeImportPathsForString(tt.typ)
		if len(got) != len(tt.want) {
			t.Fatalf("typeImportPathsForString(%q) = %v, want %v", tt.typ, got, tt.want)
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Fatalf("typeImportPathsForString(%q) = %v, want %v", tt.typ, got, tt.want)
			}
		}
	}
}
