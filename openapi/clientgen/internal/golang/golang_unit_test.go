package golang

import (
	"slices"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

func TestResponseAccept(t *testing.T) {
	if got := responseAccept(nil); got != "" {
		t.Fatalf("nil accept = %q", got)
	}
	if got := responseAccept([]*engine.Response{{HasContent: true, MediaType: "application/json"}}); got != "" {
		t.Fatalf("json accept = %q", got)
	}
	if got := responseAccept([]*engine.Response{
		{HasContent: true, MediaType: "application/json"},
		{HasContent: true, MediaType: "text/plain"},
	}); got != "application/json, text/plain" {
		t.Fatalf("mixed accept = %q", got)
	}
	if got := responseAccept([]*engine.Response{{HasContent: false, MediaType: "text/plain"}}); got != "" {
		t.Fatalf("empty accept = %q", got)
	}
}

func TestPaginationMethodsCarryMethodArgs(t *testing.T) {
	method := goMethod{
		Name: "ListOrgItems",
		Args: []goArg{
			{Name: "ctx", Type: "context.Context"},
			{Name: "orgID", Type: "string"},
			{Name: "params", Type: "*ListOrgItemsParams"},
			{Name: "body", Type: "*SearchItemsRequest"},
		},
		Pagination: &goPagination{
			ResultStatus: "Items",
			PageType:     "[]time.Time",
			PageField:    "Page",
			PageGoType:   "*int64",
		},
	}
	var b strings.Builder
	writePaginationMethods(&b, []goMethod{method})
	out := b.String()
	for _, want := range []string{
		"func (c *Client) ListOrgItemsPages(ctx context.Context, orgID string, params *ListOrgItemsParams, body *SearchItemsRequest) iter.Seq2[[]time.Time, error]",
		"c.ListOrgItems(ctx, orgID, next, body)",
		"pageNumber, pageOK := pageInfo.Next()",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("pagination method does not contain %q:\n%s", want, out)
		}
	}
}

func TestClientImportsIncludePaginationPageType(t *testing.T) {
	imports := clientImports(&goBuilder{methods: []goMethod{{
		Pagination: &goPagination{PageType: "[]time.Time"},
	}}})
	if !slices.Contains(imports, `"time"`) {
		t.Fatalf("client imports = %v, want time", imports)
	}
}

func TestWriteRequestBodyBranches(t *testing.T) {
	tests := []struct {
		name   string
		method goMethod
		want   string
	}{
		{
			name:   "stream",
			method: goMethod{BodyArg: "body", BodyKind: engine.BodyStream},
			want:   "req.BodyReader = body",
		},
		{
			name:   "binary",
			method: goMethod{BodyArg: "body", BodyKind: engine.BodyBinary},
			want:   "req.Body = body",
		},
		{
			name:   "text",
			method: goMethod{BodyArg: "body", BodyKind: engine.BodyText},
			want:   "req.Body = []byte(zhclient.Value(body))",
		},
		{
			name:   "form error",
			method: goMethod{BodyArg: "body", BodyKind: engine.BodyForm, Response: "*T"},
			want:   "return nil, err",
		},
		{
			name:   "multipart",
			method: goMethod{BodyArg: "body", BodyKind: engine.BodyMultipart},
			want:   "req.ContentType = contentType",
		},
		{
			name:   "required JSON",
			method: goMethod{BodyArg: "body", BodyKind: engine.BodyJSON, BodyRequired: true},
			want:   "req.JSON = body",
		},
		{
			name:   "optional JSON",
			method: goMethod{BodyArg: "body", BodyKind: engine.BodyJSON, BodyPresence: "body != nil"},
			want:   "if body != nil",
		},
		{
			name:   "optional nullable JSON",
			method: goMethod{BodyArg: "body", BodyKind: engine.BodyJSON, BodyPresence: "body.IsSet()"},
			want:   "if body.IsSet()",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b strings.Builder
			writeRequestBody(&b, tt.method)
			if !strings.Contains(b.String(), tt.want) {
				t.Fatalf("body = %s, want %q", b.String(), tt.want)
			}
		})
	}
}

func TestWriteSecurityBranches(t *testing.T) {
	var b strings.Builder
	writeSecurity(&b, goMethod{
		SecuritySet: true,
		Security: [][]goSecurityScheme{{
			{Name: "a", Scopes: []string{"read", "write"}},
			{Name: "b"},
		}},
	})
	out := b.String()
	for _, want := range []string{`{Name: "a", Scopes: []string{"read", "write"}}`, `{Name: "b"}`} {
		if !strings.Contains(out, want) {
			t.Errorf("security is missing %q:\n%s", want, out)
		}
	}
}

func TestWriteQueryObjectBranches(t *testing.T) {
	tests := []struct {
		name  string
		param goParam
		want  string
	}{
		{
			name:  "form no explode",
			param: goParam{Name: "filter", Field: "Filter", Pointer: true, Style: "form"},
			want:  `zhclient.JoinObject(*Filter, false, ",")`,
		},
		{
			name:  "deep object",
			param: goParam{Name: "filter", Field: "Filter", Style: "deepObject"},
			want:  `zhclient.DeepObject("filter", Filter)`,
		},
		{
			name:  "object values",
			param: goParam{Name: "filter", Field: "Filter", Style: "form", Explode: true},
			want:  `zhclient.ObjectValues(Filter)`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b strings.Builder
			writeQueryObject(&b, tt.param, "return err")
			if !strings.Contains(b.String(), tt.want) {
				t.Fatalf("query object = %s, want %q", b.String(), tt.want)
			}
		})
	}
}

func TestWriteUnionNil(t *testing.T) {
	var b strings.Builder
	writeUnion(&b, &typeIR{})
	if b.Len() != 0 {
		t.Fatalf("nil union wrote %q", b.String())
	}
}

func TestBuildGoOperationBaseURLError(t *testing.T) {
	api := &engine.API{
		Components: map[string]*openapi.Schema{},
		Operations: []*engine.Operation{{
			ID:             "get",
			Method:         "GET",
			Path:           "/x",
			Success:        &engine.Response{Status: "204", Kind: engine.ResponseNone},
			ServerOverride: []openapi.Server{{URL: "ftp://example.com"}},
		}},
	}
	if _, err := buildGo(api, Options{Package: "api"}); err == nil || !strings.Contains(err.Error(), "operation") {
		t.Fatalf("buildGo() = %v", err)
	}
}
