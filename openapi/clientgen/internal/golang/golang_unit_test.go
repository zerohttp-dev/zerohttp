package golang

import (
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
			method: goMethod{BodyArg: "body", BodyKind: engine.BodyJSON},
			want:   "if body != nil",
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
