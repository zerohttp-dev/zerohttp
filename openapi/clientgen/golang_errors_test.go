package clientgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func TestGoPathExpressionErrors(t *testing.T) {
	if _, err := goPathExpression("/items/{id", nil); err == nil || !strings.Contains(err.Error(), "unterminated") {
		t.Fatalf("goPathExpression() = %v, want an unterminated parameter error", err)
	}
	if _, err := goPathExpression("/items/{id}", nil); err == nil || !strings.Contains(err.Error(), "undocumented") {
		t.Fatalf("goPathExpression() = %v, want an undocumented parameter error", err)
	}
}

func TestUniqueArgName(t *testing.T) {
	if got := uniqueArgName("  ", map[string]bool{}); got != "value" {
		t.Fatalf("uniqueArgName() = %q, want value", got)
	}
	if got := uniqueArgName("ctx", map[string]bool{"ctx": true, "ctx2": true}); got != "ctx3" {
		t.Fatalf("uniqueArgName() = %q, want ctx3", got)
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
	success := func() *responseIR { return &responseIR{Status: "204"} }

	t.Run("duplicate method names", func(t *testing.T) {
		api := &apiIR{
			Info: openapi.Info{Title: "T", Version: "1"},
			Operations: []*operationIR{
				{ID: "get-item", Method: "GET", Path: "/a", Success: success()},
				{ID: "getItem", Method: "GET", Path: "/b", Success: success()},
			},
		}
		if _, err := buildGo(api, Options{}); err == nil || !strings.Contains(err.Error(), "both map to Go method") {
			t.Fatalf("buildGo() = %v", err)
		}
	})

	t.Run("duplicate parameter fields", func(t *testing.T) {
		api := &apiIR{
			Info: openapi.Info{Title: "T", Version: "1"},
			Operations: []*operationIR{{
				ID:     "getItem",
				Method: "GET",
				Path:   "/items",
				NonPathParameters: []*parameterIR{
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
		api := &apiIR{
			Info: openapi.Info{Title: "T", Version: "1"},
			Components: map[string]*openapi.Schema{
				"GetItemParams": {
					Type:       openapi.Type{openapi.TypeObject},
					Properties: map[string]*openapi.Schema{"value": stringSchema()},
				},
			},
			Operations: []*operationIR{
				{
					ID:     "getOther",
					Method: "GET",
					Path:   "/other",
					Success: &responseIR{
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
					NonPathParameters: []*parameterIR{{Name: "q", In: "query", Schema: stringSchema()}},
					Success:           success(),
				},
			},
		}
		if _, err := buildGo(api, Options{}); err == nil || !strings.Contains(err.Error(), "collides with") {
			t.Fatalf("buildGo() = %v", err)
		}
	})

	t.Run("untaggable parameter name", func(t *testing.T) {
		api := &apiIR{
			Info: openapi.Info{Title: "T", Version: "1"},
			Operations: []*operationIR{{
				ID:                "getItem",
				Method:            "GET",
				Path:              "/items",
				NonPathParameters: []*parameterIR{{Name: "a,b", In: "query", Schema: stringSchema()}},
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
			op   *operationIR
		}{
			{
				name: "path parameter",
				op: &operationIR{
					ID:             "getItem",
					Method:         "GET",
					Path:           "/items/{id}",
					PathParameters: []*parameterIR{{Name: "id", In: "path", Schema: badRef}},
					Success:        success(),
				},
			},
			{
				name: "query parameter",
				op: &operationIR{
					ID:                "getItem",
					Method:            "GET",
					Path:              "/items",
					NonPathParameters: []*parameterIR{{Name: "q", In: "query", Schema: badRef}},
					Success:           success(),
				},
			},
			{
				name: "request body",
				op: &operationIR{
					ID:     "getItem",
					Method: "POST",
					Path:   "/items",
					RequestBody: &requestBodyIR{
						Required:  true,
						MediaType: "application/json",
						Schema:    badRef,
					},
					Success: success(),
				},
			},
			{
				name: "response",
				op: &operationIR{
					ID:     "getItem",
					Method: "GET",
					Path:   "/items",
					Success: &responseIR{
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
				api := &apiIR{
					Info:       openapi.Info{Title: "T", Version: "1"},
					Components: components,
					Operations: []*operationIR{tt.op},
				}
				if _, err := buildGo(api, Options{}); err == nil || !strings.Contains(err.Error(), "unsupported type") {
					t.Fatalf("buildGo() = %v", err)
				}
			})
		}
	})
}

func TestRenderEmptyTitles(t *testing.T) {
	api := &apiIR{}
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

func TestGenerateDateTimeComponent(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Time API", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"Timestamp": {Type: openapi.Type{openapi.TypeString}, Format: "date-time"},
		}},
		Paths: openapi.Paths{
			"/time": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getTime",
				Responses:   openapi.Responses{"200": jsonResponse(&openapi.Schema{Ref: "#/components/schemas/Timestamp"})},
			}},
		},
	}

	dir := t.TempDir()
	if err := Generate(doc, Options{Out: dir, Package: "timeapi", Module: "example.com/sdk/timeapi"}); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "models.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "type Timestamp = time.Time") {
		t.Fatalf("date-time component is not an alias:\n%s", data)
	}
	compileGenerated(t, dir)
}

func TestGenerateModelsAlias(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Alias API", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"Text":  {Type: openapi.Type{openapi.TypeString}, Description: "Text\x01is a string."},
			"Alias": {Ref: "#/components/schemas/Text"},
		}},
		Paths: openapi.Paths{
			"/text": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getText",
				Responses:   openapi.Responses{"200": jsonResponse(&openapi.Schema{Ref: "#/components/schemas/Text"})},
			}},
			"/alias": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getAlias",
				Responses:   openapi.Responses{"200": jsonResponse(&openapi.Schema{Ref: "#/components/schemas/Alias"})},
			}},
		},
	}

	dir := t.TempDir()
	if err := Generate(doc, Options{Out: dir, Package: "aliasapi", Module: "example.com/sdk/aliasapi"}); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "models.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	for _, want := range []string{"type Alias = Text", "type Text string", "type Alias = Text\n\n"} {
		if !strings.Contains(source, want) {
			t.Errorf("generated models are missing %q:\n%s", want, source)
		}
	}
	compileGenerated(t, dir)
}

func TestBuildIR_NilEntries(t *testing.T) {
	doc := testDoc("getItem", jsonResponse(stringSchema()))
	doc.Paths["/items"].Parameters = []*openapi.Parameter{nil}
	if _, err := buildIR(doc, false); err != nil {
		t.Fatalf("buildIR() with a nil parameter = %v", err)
	}

	doc = testDoc("getItem", jsonResponse(stringSchema()))
	doc.Paths["/items"].Get.Responses = openapi.Responses{
		"200": nil,
		"204": {Description: "No Content"},
	}
	if _, err := buildIR(doc, false); err != nil {
		t.Fatalf("buildIR() with a nil response = %v", err)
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
