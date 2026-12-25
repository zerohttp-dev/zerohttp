package golang

import (
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

func TestGoPathExpressionErrors(t *testing.T) {
	if _, err := goPathExpression("/items/{id", nil); err == nil || !strings.Contains(err.Error(), "unterminated") {
		t.Fatalf("goPathExpression() = %v, want an unterminated parameter error", err)
	}
	if _, err := goPathExpression("/items/{id}", nil); err == nil || !strings.Contains(err.Error(), "undocumented") {
		t.Fatalf("goPathExpression() = %v, want an undocumented parameter error", err)
	}
}

func TestStructTagBranches(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		value   string
		want    string
		wantErr string
	}{
		{name: "normal", key: "query", value: "name", want: "`query:\"name\"`"},
		{name: "json dash", key: "json", value: "-", want: "`json:\"-,\"`"},
		{name: "backtick", key: "query", value: "a`b", wantErr: "backtick"},
		{name: "comma", key: "query", value: "a,b", wantErr: "comma"},
		{name: "control", key: "query", value: "a\nb", wantErr: "control"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := structTag(tt.key, tt.value)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("structTag() = %q, %v, want a %s error", got, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("structTag() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuildGoErrors(t *testing.T) {
	success := func() *engine.Response { return &engine.Response{Status: "204"} }

	t.Run("duplicate method names", func(t *testing.T) {
		api := &engine.API{
			Info: openapi.Info{Title: "T", Version: "1"},
			Operations: []*engine.Operation{
				{ID: "get-item", Method: "GET", Path: "/a", Success: success()},
				{ID: "getItem", Method: "GET", Path: "/b", Success: success()},
			},
		}
		if _, err := buildGo(api, Options{}); err == nil || !strings.Contains(err.Error(), "both map to Go method") {
			t.Fatalf("buildGo() = %v", err)
		}
	})

	t.Run("duplicate parameter fields", func(t *testing.T) {
		api := &engine.API{
			Info: openapi.Info{Title: "T", Version: "1"},
			Operations: []*engine.Operation{{
				ID:     "getItem",
				Method: "GET",
				Path:   "/items",
				NonPathParameters: []*engine.Parameter{
					{Name: "x-id", In: "query", Schema: stringSchema()},
					{Name: "x_id", In: "query", Schema: stringSchema()},
				},
				Success: success(),
			}},
		}
		if _, err := buildGo(api, Options{}); err == nil || !strings.Contains(err.Error(), "both map to field") {
			t.Fatalf("buildGo() = %v", err)
		}
	})

	t.Run("parameter type collision", func(t *testing.T) {
		api := &engine.API{
			Info: openapi.Info{Title: "T", Version: "1"},
			Components: map[string]*openapi.Schema{
				"GetItemParams": {
					Type:       openapi.Type{openapi.TypeObject},
					Properties: map[string]*openapi.Schema{"value": stringSchema()},
				},
			},
			Operations: []*engine.Operation{
				{
					ID:     "getOther",
					Method: "GET",
					Path:   "/other",
					Success: &engine.Response{
						Status:     "200",
						MediaType:  "application/json",
						Schema:     &openapi.Schema{Ref: "#/components/schemas/GetItemParams"},
						HasContent: true,
					},
				},
				{
					ID:                "getItem",
					Method:            "GET",
					Path:              "/item",
					NonPathParameters: []*engine.Parameter{{Name: "q", In: "query", Schema: stringSchema()}},
					Success:           success(),
				},
			},
		}
		if _, err := buildGo(api, Options{}); err == nil || !strings.Contains(err.Error(), "collides with") {
			t.Fatalf("buildGo() = %v", err)
		}
	})

	t.Run("untaggable parameter name", func(t *testing.T) {
		api := &engine.API{
			Info: openapi.Info{Title: "T", Version: "1"},
			Operations: []*engine.Operation{{
				ID:                "getItem",
				Method:            "GET",
				Path:              "/items",
				NonPathParameters: []*engine.Parameter{{Name: "a,b", In: "query", Schema: stringSchema()}},
				Success:           success(),
			}},
		}
		if _, err := buildGo(api, Options{}); err == nil || !strings.Contains(err.Error(), "comma") {
			t.Fatalf("buildGo() = %v", err)
		}
	})

	t.Run("unsupported parameter and body types", func(t *testing.T) {
		badRef := &openapi.Schema{Ref: "#/components/schemas/Bad"}
		components := map[string]*openapi.Schema{
			"Bad": {Type: openapi.Type{"wat"}},
		}
		tests := []struct {
			name string
			op   *engine.Operation
		}{
			{
				name: "path parameter",
				op: &engine.Operation{
					ID:             "getItem",
					Method:         "GET",
					Path:           "/items/{id}",
					PathParameters: []*engine.Parameter{{Name: "id", In: "path", Schema: badRef}},
					Success:        success(),
				},
			},
			{
				name: "query parameter",
				op: &engine.Operation{
					ID:                "getItem",
					Method:            "GET",
					Path:              "/items",
					NonPathParameters: []*engine.Parameter{{Name: "q", In: "query", Schema: badRef}},
					Success:           success(),
				},
			},
			{
				name: "request body",
				op: &engine.Operation{
					ID:     "getItem",
					Method: "POST",
					Path:   "/items",
					RequestBody: &engine.RequestBody{
						Required:  true,
						MediaType: "application/json",
						Schema:    badRef,
					},
					Success: success(),
				},
			},
			{
				name: "response",
				op: &engine.Operation{
					ID:     "getItem",
					Method: "GET",
					Path:   "/items",
					Success: &engine.Response{
						Status:     "200",
						MediaType:  "application/json",
						Schema:     badRef,
						HasContent: true,
					},
				},
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				api := &engine.API{
					Info:       openapi.Info{Title: "T", Version: "1"},
					Components: components,
					Operations: []*engine.Operation{tt.op},
				}
				if _, err := buildGo(api, Options{}); err == nil || !strings.Contains(err.Error(), "unsupported type") {
					t.Fatalf("buildGo() = %v", err)
				}
			})
		}
	})
}

func TestRenderEmptyTitles(t *testing.T) {
	api := &engine.API{}
	doc := renderDocFile(api, Options{Package: "api"}, "// header\n\n")
	if !strings.Contains(doc, "client for the API") {
		t.Fatalf("renderDocFile() = %q", doc)
	}

	g := &goBuilder{tb: newTypeBuilder(nil, false)}
	client := renderClientFile(api, Options{Package: "api"}, g, "// header\n\n")
	if !strings.Contains(client, "HTTP client for the API") {
		t.Fatalf("renderClientFile() = %q", client)
	}
}

func TestRenderParamsFileMultiple(t *testing.T) {
	g := &goBuilder{params: []goParams{
		{Name: "GetA", Doc: "GetA are the parameters for GetA."},
		{Name: "GetB", Doc: "GetB are the parameters for GetB."},
	}}
	out := renderParamsFile(Options{Package: "api"}, g, "// header\n\n")
	if !strings.Contains(out, "type GetA struct") || !strings.Contains(out, "type GetB struct") {
		t.Fatalf("renderParamsFile() = %q", out)
	}
	if !strings.Contains(out, "}\n\n// GetB are the parameters") {
		t.Fatalf("parameter types are not separated by a blank line:\n%s", out)
	}
}
