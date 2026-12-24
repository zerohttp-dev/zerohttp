package clientgen

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func testPaginationHeaders() map[string]*openapi.Header {
	integer := func() *openapi.Header {
		return &openapi.Header{Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}}
	}
	return map[string]*openapi.Header{
		"X-Total":       integer(),
		"X-Total-Pages": integer(),
		"X-Page":        integer(),
		"X-Per-Page":    integer(),
	}
}

func testPaginationDocument(pageSchema *openapi.Schema, response *openapi.Schema) *openapi.Document {
	op := &openapi.Operation{
		OperationID: "listItems",
		Parameters:  []*openapi.Parameter{{Name: "page", In: "query", Schema: pageSchema}},
		Responses: openapi.Responses{
			"200": {
				Description: "ok",
				Headers:     testPaginationHeaders(),
				Content:     matrixJSON(response),
			},
		},
	}
	return matrixDocument(nil, openapi.Paths{"/items": {Get: op}})
}

func generatePaginationSource(t *testing.T, doc *openapi.Document) string {
	t.Helper()
	dir := t.TempDir()
	if err := Generate(doc, Options{Out: dir, Package: "paginationapi"}); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled generated path
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestPaginationIteratorRequiresArrayAndIntegerPage(t *testing.T) {
	integerPage := &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}
	stringPage := &openapi.Schema{Type: openapi.Type{openapi.TypeString}}
	array := matrixStringArray()
	object := matrixObject(nil, map[string]*openapi.Schema{"items": array})

	tests := []struct {
		name     string
		page     *openapi.Schema
		response *openapi.Schema
		iter     bool
	}{
		{name: "array and integer", page: integerPage, response: array, iter: true},
		{name: "object response", page: integerPage, response: object},
		{name: "string page", page: stringPage, response: array},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := generatePaginationSource(t, testPaginationDocument(tt.page, tt.response))
			if got := strings.Contains(source, "ListItemsPages"); got != tt.iter {
				t.Fatalf("client has page iterator = %v, want %v\n%s", got, tt.iter, source)
			}
		})
	}
}

func TestPaginationIteratorRequiresPageParameter(t *testing.T) {
	op := &openapi.Operation{
		OperationID: "listItems",
		Responses: openapi.Responses{
			"200": {
				Description: "ok",
				Headers:     testPaginationHeaders(),
				Content:     matrixJSON(matrixStringArray()),
			},
		},
	}
	source := generatePaginationSource(t, matrixDocument(nil, openapi.Paths{"/items": {Get: op}}))
	if strings.Contains(source, "ListItemsPages") {
		t.Fatalf("client without page parameter has a page iterator\n%s", source)
	}
}

func TestPaginationHeaderCaseIsIgnored(t *testing.T) {
	headers := testPaginationHeaders()
	headers["x-total"] = headers["X-Total"]
	delete(headers, "X-Total")
	op := &openapi.Operation{
		OperationID: "listItems",
		Parameters:  []*openapi.Parameter{{Name: "page", In: "query", Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}}},
		Responses: openapi.Responses{
			"200": {Description: "ok", Headers: headers, Content: matrixJSON(matrixStringArray())},
		},
	}
	source := generatePaginationSource(t, matrixDocument(nil, openapi.Paths{"/items": {Get: op}}))
	if !strings.Contains(source, "ListItemsPages") {
		t.Fatalf("case-insensitive pagination headers were not detected\n%s", source)
	}
}

func TestPaginationIteratorNameCollision(t *testing.T) {
	paginated := testPaginationDocument(
		&openapi.Schema{Type: openapi.Type{openapi.TypeInteger}},
		matrixStringArray(),
	)
	paginated.Paths["/other"] = &openapi.PathItem{Get: &openapi.Operation{
		OperationID: "listItemsPages",
		Responses:   openapi.Responses{"200": matrixJSONResponse(matrixString())},
	}}
	err := Generate(paginated, Options{Out: t.TempDir(), Package: "paginationapi"})
	if err == nil || !strings.Contains(err.Error(), "ListItemsPages") {
		t.Fatalf("Generate() = %v, want page iterator collision", err)
	}
}

func TestWritePaginationPageAssignment(t *testing.T) {
	tests := []struct {
		name   string
		goType string
		want   []string
	}{
		{
			name:   "pointer",
			goType: "*int64",
			want:   []string{"pageValue := int64(page)", "nextParams.Page = &pageValue"},
		},
		{
			name:   "optional",
			goType: "zhclient.Optional[int64]",
			want:   []string{"nextParams.Page = zhclient.Some(int64(page))"},
		},
		{
			name:   "optional pointer",
			goType: "zhclient.Optional[*int64]",
			want:   []string{"pageValue := int64(page)", "nextParams.Page = zhclient.Some(&pageValue)"},
		},
		{
			name:   "value",
			goType: "int64",
			want:   []string{"nextParams.Page = int64(page)"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b strings.Builder
			writePaginationPageAssignment(&b, &goPagination{
				PageField:  "Page",
				PageGoType: tt.goType,
			})
			for _, want := range tt.want {
				if !strings.Contains(b.String(), want) {
					t.Fatalf("assignment = %q, want %q", b.String(), want)
				}
			}
		})
	}
}

func TestResolvedSchemaTypes(t *testing.T) {
	components := map[string]*openapi.Schema{
		"Items": matrixStringArray(),
	}
	builder := newTypeBuilder(components, false)
	tests := []struct {
		name   string
		schema *openapi.Schema
		depth  int
		want   openapi.Type
	}{
		{name: "nil"},
		{name: "too deep", schema: matrixString(), depth: maxSchemaDepth + 1},
		{name: "direct", schema: matrixStringArray(), want: openapi.Type{openapi.TypeArray}},
		{name: "reference", schema: &openapi.Schema{Ref: "#/components/schemas/Items"}, want: openapi.Type{openapi.TypeArray}},
		{name: "allOf", schema: &openapi.Schema{AllOf: []*openapi.Schema{{Ref: "#/components/schemas/Items"}}}, want: openapi.Type{openapi.TypeArray}},
		{
			name: "nullable first",
			schema: &openapi.Schema{AnyOf: []*openapi.Schema{
				{Type: openapi.Type{openapi.TypeNull}}, {Type: openapi.Type{openapi.TypeInteger}},
			}},
			want: openapi.Type{openapi.TypeInteger},
		},
		{
			name: "nullable last",
			schema: &openapi.Schema{AnyOf: []*openapi.Schema{
				{Type: openapi.Type{openapi.TypeInteger}}, {Type: openapi.Type{openapi.TypeNull}},
			}},
			want: openapi.Type{openapi.TypeInteger},
		},
		{
			name:   "type union",
			schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString, openapi.TypeNull}},
			want:   openapi.Type{openapi.TypeString},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := builder.resolvedSchemaTypes(tt.schema, "#/schema", tt.depth)
			if err != nil {
				t.Fatalf("resolvedSchemaTypes() error = %v", err)
			}
			if len(got) != len(tt.want) || (len(got) > 0 && !slices.Equal(got, tt.want)) {
				t.Fatalf("resolvedSchemaTypes() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestResolvedSchemaTypesErrors(t *testing.T) {
	builder := newTypeBuilder(nil, false)
	for _, schema := range []*openapi.Schema{
		{Ref: "https://example.com/schema.json"},
		{Ref: "#/components/schemas/Missing"},
	} {
		if _, err := builder.resolvedSchemaTypes(schema, "#/schema", 0); err == nil {
			t.Fatalf("resolvedSchemaTypes(%q) error = nil", schema.Ref)
		}
	}
	if _, err := builder.isArraySchema(&openapi.Schema{Ref: "#/components/schemas/Missing"}, "#/schema"); err == nil {
		t.Fatal("isArraySchema() error = nil")
	}
	if _, err := builder.isIntegerSchema(&openapi.Schema{Ref: "#/components/schemas/Missing"}, "#/schema"); err == nil {
		t.Fatal("isIntegerSchema() error = nil")
	}
}
