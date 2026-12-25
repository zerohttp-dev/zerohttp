package golang

import (
	"slices"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

func mustBuildResult(t *testing.T, tb *typeBuilder, successes ...*engine.Response) *typeIR {
	t.Helper()
	g := &goBuilder{tb: tb}
	name, err := g.buildResult("GetUser", "responses", successes)
	if err != nil {
		t.Fatal(err)
	}
	def := tb.types[name]
	if def == nil || def.Result == nil {
		t.Fatalf("result %q = %+v", name, def)
	}
	return def
}

func TestBuildResult(t *testing.T) {
	user := &openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"id"},
		Properties: map[string]*openapi.Schema{
			"id": {Type: openapi.Type{openapi.TypeString}},
		},
	}
	tb := newTypeBuilder(map[string]*openapi.Schema{"User": user}, false)
	def := mustBuildResult(t, tb,
		&engine.Response{
			Status:    "200",
			MediaType: "application/json",
			Schema:    &openapi.Schema{Ref: "#/components/schemas/User"},
			Kind:      engine.ResponseJSON,
			Headers: map[string]*openapi.Header{
				"ETag": {Description: "entity tag", Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
			},
		},
		&engine.Response{Status: "201", Kind: engine.ResponseText, MediaType: "text/plain", Description: "created"},
		&engine.Response{Status: "204", Kind: engine.ResponseNone},
		&engine.Response{Status: "2XX", Kind: engine.ResponseJSON, MediaType: "application/json", Schema: &openapi.Schema{Ref: "#/components/schemas/User"}},
	)
	if len(def.Result.Headers) != 1 || def.Result.Headers[0].Parse != "string" || def.Result.Headers[0].Doc != "entity tag" {
		t.Fatalf("headers = %+v", def.Result.Headers)
	}
	if len(def.Result.Statuses) != 4 {
		t.Fatalf("statuses = %+v", def.Result.Statuses)
	}
	if def.Result.Statuses[0].Type != "User" ||
		def.Result.Statuses[1].Type != "string" ||
		def.Result.Statuses[2].Type != "" ||
		def.Result.Statuses[3].Code != "2XX" {
		t.Fatalf("statuses = %+v", def.Result.Statuses)
	}
}

func TestBuildResultErrors(t *testing.T) {
	tests := []struct {
		name      string
		successes []*engine.Response
		want      string
	}{
		{
			name: "header conflict",
			successes: []*engine.Response{
				{
					Status: "200", Kind: engine.ResponseNone,
					Headers: map[string]*openapi.Header{
						"X-Value": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
					},
				},
				{
					Status: "201", Kind: engine.ResponseNone,
					Headers: map[string]*openapi.Header{
						"X-Value": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}},
					},
				},
			},
			want: "conflicting schemas",
		},
		{
			name: "header error",
			successes: []*engine.Response{{
				Status: "200", Kind: engine.ResponseNone,
				Headers: map[string]*openapi.Header{
					"X-Value": {Schema: &openapi.Schema{Ref: "other#/X"}},
				},
			}},
			want: "unsupported $ref",
		},
		{
			name: "body error",
			successes: []*engine.Response{{
				Status: "200", Kind: engine.ResponseJSON, MediaType: "application/json",
			}},
			want: "unconstrained",
		},
		{
			name: "stream",
			successes: []*engine.Response{{
				Status: "200", Kind: engine.ResponseStream, MediaType: "application/octet-stream",
			}},
			want: "cannot be decoded",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := &goBuilder{tb: newTypeBuilder(nil, false)}
			_, err := g.buildResult("GetUser", "responses", tt.successes)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("buildResult() = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestHeaderSchemaType(t *testing.T) {
	components := map[string]*openapi.Schema{
		"Int":    {Type: openapi.Type{openapi.TypeInteger}},
		"String": {Type: openapi.Type{openapi.TypeString}},
	}
	tests := []struct {
		name   string
		schema *openapi.Schema
		typ    string
		kind   string
	}{
		{name: "nil", schema: nil, typ: "string", kind: "string"},
		{name: "int64", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}, typ: "int64", kind: "int64"},
		{name: "int32", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}, Format: "int32"}, typ: "int32", kind: "int32"},
		{name: "float32", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeNumber}, Format: "float"}, typ: "float32", kind: "float32"},
		{name: "float64", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeNumber}}, typ: "float64", kind: "float64"},
		{name: "bool", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeBoolean}}, typ: "bool", kind: "bool"},
		{name: "date", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "date-time"}, typ: "time.Time", kind: "time"},
		{name: "ref", schema: &openapi.Schema{Ref: "#/components/schemas/Int"}, typ: "int64", kind: "int64"},
		{
			name: "allOf",
			schema: &openapi.Schema{AllOf: []*openapi.Schema{
				{Type: openapi.Type{openapi.TypeString}},
				{Format: "date-time"},
			}},
			typ: "time.Time", kind: "time",
		},
		{
			name: "nullable left",
			schema: &openapi.Schema{AnyOf: []*openapi.Schema{
				{Type: openapi.Type{openapi.TypeNull}},
				{Type: openapi.Type{openapi.TypeString}},
			}},
			typ: "string", kind: "string",
		},
		{
			name: "nullable right",
			schema: &openapi.Schema{AnyOf: []*openapi.Schema{
				{Type: openapi.Type{openapi.TypeBoolean}},
				{Type: openapi.Type{openapi.TypeNull}},
			}},
			typ: "bool", kind: "bool",
		},
		{name: "object", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeObject}}, typ: "string", kind: "string"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tb := newTypeBuilder(components, false)
			typ, kind, err := tb.headerSchemaType(tt.schema, "header")
			if err != nil || typ != tt.typ || kind != tt.kind {
				t.Fatalf("headerSchemaType() = %q, %q, %v", typ, kind, err)
			}
		})
	}
}

func TestHeaderSchemaTypeErrors(t *testing.T) {
	tb := newTypeBuilder(nil, false)
	if _, _, err := tb.headerSchemaTypeDepth(&openapi.Schema{}, "header", engine.MaxSchemaDepth+1); err == nil {
		t.Fatal("deep header schema succeeded")
	}
	if _, _, err := tb.headerSchemaType(&openapi.Schema{Ref: "other#/X"}, "header"); err == nil {
		t.Fatal("bad reference succeeded")
	}
	if _, _, err := tb.headerSchemaType(&openapi.Schema{Ref: "#/components/schemas/Missing"}, "header"); err == nil {
		t.Fatal("missing reference succeeded")
	}
	if _, _, err := tb.headerSchemaType(&openapi.Schema{AllOf: []*openapi.Schema{
		{Ref: "#/components/schemas/Missing"},
	}}, "header"); err == nil {
		t.Fatal("allOf error succeeded")
	}
	if _, _, err := tb.headerSchemaType(&openapi.Schema{AnyOf: []*openapi.Schema{
		{Type: openapi.Type{openapi.TypeString}},
		{Type: openapi.Type{openapi.TypeInteger}},
	}}, "header"); err == nil {
		t.Fatal("anyOf header succeeded")
	}
	if _, _, err := tb.headerSchemaType(&openapi.Schema{
		Type: openapi.Type{openapi.TypeString, openapi.TypeInteger},
	}, "header"); err == nil {
		t.Fatal("union header succeeded")
	}
	if _, _, err := tb.headerSchemaType(&openapi.Schema{OneOf: []*openapi.Schema{
		{Type: openapi.Type{openapi.TypeString}},
		{Type: openapi.Type{openapi.TypeInteger}},
	}}, "header"); err == nil {
		t.Fatal("oneOf header succeeded")
	}
	falseValue := false
	if _, _, err := tb.headerSchemaType(&openapi.Schema{Boolean: &falseValue}, "header"); err == nil {
		t.Fatal("false header succeeded")
	}
}

func TestUniqueResultField(t *testing.T) {
	used := map[string]bool{}
	if got := engine.UniqueResultField("", used, "Value"); got != "Value" {
		t.Fatalf("empty base = %q", got)
	}
	if got := engine.UniqueResultField("Value", used, "Status"); got != "Status" {
		t.Fatalf("value base = %q", got)
	}
	used["Status200"] = true
	if got := engine.UniqueResultField("Status200", used, "Status"); got != "Status2002" {
		t.Fatalf("collision = %q", got)
	}
}

func TestResultImportPaths(t *testing.T) {
	if paths := resultImportPaths(&typeIR{}); !slices.Equal(paths, []string{`"net/http"`}) {
		t.Fatalf("nil result paths = %v", paths)
	}
	def := &typeIR{Result: &resultIR{
		Statuses: []resultStatusIR{
			{Code: "200", Kind: engine.ResponseJSON},
			{Code: "2XX", Kind: engine.ResponseJSON},
		},
		Headers: []resultHeaderIR{
			{Parse: "int64"},
			{Parse: "float32"},
			{Parse: "float64"},
			{Parse: "bool"},
			{Parse: "time"},
		},
	}}
	paths := resultImportPaths(def)
	for _, want := range []string{`"encoding/json"`, `"strconv"`, `"time"`} {
		if !slices.Contains(paths, want) {
			t.Errorf("paths are missing %q: %v", want, paths)
		}
	}
	wildcard := resultImportPaths(&typeIR{Result: &resultIR{
		Statuses: []resultStatusIR{{Code: "2XX", Kind: engine.ResponseJSON}},
	}})
	typed := resultImportPaths(&typeIR{Result: &resultIR{
		Statuses: []resultStatusIR{{Code: "200", Kind: engine.ResponseJSON, Type: "time.Time"}},
	}})
	if !slices.Contains(typed, `"time"`) {
		t.Errorf("typed status paths are missing time: %v", typed)
	}
	if slices.Contains(wildcard, `"fmt"`) {
		t.Errorf("wildcard paths contain fmt: %v", wildcard)
	}
}

func TestWriteResult(t *testing.T) {
	var empty strings.Builder
	writeResult(&empty, &typeIR{})
	if empty.Len() != 0 {
		t.Fatalf("nil result wrote %q", empty.String())
	}

	def := &typeIR{Name: "GetUserResult", Result: &resultIR{
		Headers: []resultHeaderIR{
			{Name: "ETag", Field: "ETag", Type: "string", Parse: "string", Doc: "entity tag"},
		},
		Statuses: []resultStatusIR{
			{Code: "200", Field: "Status200", Kind: engine.ResponseJSON, Type: "*User", Doc: "ok"},
			{Code: "201", Field: "Status201", Kind: engine.ResponseText, Type: "string"},
			{Code: "204", Field: "Status204", Kind: engine.ResponseNone},
			{Code: "2XX", Field: "Status2XX", Kind: engine.ResponseJSON, Type: "User"},
		},
	}}
	var b strings.Builder
	writeResult(&b, def)
	out := b.String()
	for _, want := range []string{
		"type GetUserResult struct",
		"// entity tag",
		"Status200 *User",
		"Status201 *string",
		"default:",
		"var value *User",
		"value := string(body)",
		"r.Status201 = &value",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("result is missing %q:\n%s", want, out)
		}
	}

	noWildcard := &typeIR{Name: "PlainResult", Result: &resultIR{
		Statuses: []resultStatusIR{{Code: "200", Field: "Status200", Kind: engine.ResponseNone}},
	}}
	b.Reset()
	writeResult(&b, noWildcard)
	if got := b.String(); !strings.Contains(got, `return fmt.Errorf("unexpected status %d", status)`) {
		t.Fatalf("plain result = %s", got)
	}
}

func TestWriteResultHeader(t *testing.T) {
	tests := []struct {
		parse string
		want  string
	}{
		{parse: "int32", want: "strconv.ParseInt(value, 10, 32)"},
		{parse: "int64", want: "strconv.ParseInt(value, 10, 64)"},
		{parse: "float32", want: "strconv.ParseFloat(value, 32)"},
		{parse: "float64", want: "strconv.ParseFloat(value, 64)"},
		{parse: "bool", want: "strconv.ParseBool(value)"},
		{parse: "time", want: "time.Parse(time.RFC3339, value)"},
		{parse: "string", want: `r.ETag = value`},
	}
	for _, tt := range tests {
		t.Run(tt.parse, func(t *testing.T) {
			var b strings.Builder
			writeResultHeader(&b, resultHeaderIR{Name: "ETag", Field: "ETag", Parse: tt.parse})
			if !strings.Contains(b.String(), tt.want) {
				t.Fatalf("header = %s, want %q", b.String(), tt.want)
			}
		})
	}
}
