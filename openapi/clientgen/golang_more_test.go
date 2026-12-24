package clientgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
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
	op := &operationIR{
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

func TestDefaultServerURL(t *testing.T) {
	tests := []struct {
		name string
		api  *apiIR
		want string
	}{
		{name: "none", api: &apiIR{}},
		{name: "empty", api: &apiIR{Servers: []openapi.Server{{URL: ""}}}},
		{name: "trimmed", api: &apiIR{Servers: []openapi.Server{{URL: " https://api.example.com "}}}, want: "https://api.example.com"},
		{name: "variables", api: &apiIR{Servers: []openapi.Server{{URL: "https://{region}.example.com"}}}},
		{name: "control", api: &apiIR{Servers: []openapi.Server{{URL: "https://api.example.com\x00"}}}},
		{name: "invalid", api: &apiIR{Servers: []openapi.Server{{URL: "://bad"}}}},
		{name: "unsupported scheme", api: &apiIR{Servers: []openapi.Server{{URL: "ftp://example.com"}}}},
		{name: "missing host", api: &apiIR{Servers: []openapi.Server{{URL: "http://"}}}},
		{name: "valid", api: &apiIR{Servers: []openapi.Server{{URL: "https://api.example.com/v1"}}}, want: "https://api.example.com/v1"},
		{name: "localhost", api: &apiIR{Servers: []openapi.Server{{URL: "http://localhost:8080"}}}, want: "http://localhost:8080"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := defaultServerURL(tt.api); got != tt.want {
				t.Fatalf("defaultServerURL() = %q, want %q", got, tt.want)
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

func TestGenerateParameterBranches(t *testing.T) {
	ids := &openapi.Schema{
		Type:  openapi.Type{openapi.TypeArray},
		Items: stringSchema(),
	}
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Parameters API", Version: "1.0.0"},
		Components: openapi.Components{
			Schemas: map[string]*openapi.Schema{"IDs": ids},
		},
		Paths: openapi.Paths{
			"/items/{id}": &openapi.PathItem{
				Get: &openapi.Operation{
					OperationID: "getItem",
					Parameters: []*openapi.Parameter{
						{Name: "id", In: "path", Schema: stringSchema()},
						{Name: "q", In: "query", Schema: stringSchema()},
						{Name: "q-req", In: "query", Required: true, Schema: stringSchema()},
						{Name: "tags", In: "query", Schema: &openapi.Schema{Ref: "#/components/schemas/IDs"}},
						{Name: "X-Scalar", In: "header", Schema: stringSchema()},
						{Name: "X-Array", In: "header", Schema: &openapi.Schema{Ref: "#/components/schemas/IDs"}},
						{Name: "X-Required", In: "header", Required: true, Schema: stringSchema()},
						{Name: "pref", In: "cookie", Schema: stringSchema()},
						{Name: "prefs", In: "cookie", Schema: &openapi.Schema{Ref: "#/components/schemas/IDs"}},
						{Name: "required-cookie", In: "cookie", Required: true, Schema: stringSchema()},
					},
					Responses: openapi.Responses{"204": {Description: "No Content"}},
				},
			},
		},
	}
	dir := t.TempDir()
	if err := Generate(doc, Options{Out: dir, Package: "paramsapi", Module: "example.com/sdk/paramsapi"}); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	for _, want := range []string{
		`if params.Q != nil`,
		`query.Set("q-req", zhclient.Value(params.QReq))`,
		`for _, value := range *params.Tags`,
		`if params.XScalar != nil`,
		`if params.XArray != nil`,
		`header.Set("X-Array", zhclient.JoinValues(*params.XArray))`,
		`header.Set("X-Required", zhclient.Value(params.XRequired))`,
		`if params.Pref != nil`,
		`cookies = append(cookies, &http.Cookie{Name: "prefs", Value: zhclient.Value(value)})`,
		`cookies = append(cookies, &http.Cookie{Name: "required-cookie", Value: zhclient.Value(params.RequiredCookie)})`,
	} {
		if !strings.Contains(source, want) {
			t.Errorf("generated client is missing %q", want)
		}
	}
	compileGenerated(t, dir)
}

func TestGenerateWriteErrors(t *testing.T) {
	doc := testDoc("getItem", jsonResponse(stringSchema()))

	t.Run("output is file", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "out")
		if err := os.WriteFile(out, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		err := Generate(doc, Options{Out: out, Package: "api"})
		if err == nil || !strings.Contains(err.Error(), "create directory") {
			t.Fatalf("Generate() = %v, want a create directory error", err)
		}
	})

	t.Run("generated file is directory", func(t *testing.T) {
		out := t.TempDir()
		if err := os.MkdirAll(filepath.Join(out, "client.gen.go"), 0o750); err != nil {
			t.Fatal(err)
		}
		err := Generate(doc, Options{Out: out, Package: "api"})
		if err == nil || !strings.Contains(err.Error(), "write") {
			t.Fatalf("Generate() = %v, want a write error", err)
		}
	})

	t.Run("check read error", func(t *testing.T) {
		out := t.TempDir()
		if err := os.MkdirAll(filepath.Join(out, "client.gen.go"), 0o750); err != nil {
			t.Fatal(err)
		}
		err := Generate(doc, Options{Out: out, Package: "api", Check: true})
		if err == nil || !strings.Contains(err.Error(), "read") {
			t.Fatalf("Generate(Check) = %v, want a read error", err)
		}
	})

	t.Run("stat error", func(t *testing.T) {
		out := t.TempDir()
		if err := os.Symlink("go.mod", filepath.Join(out, "go.mod")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		err := Generate(doc, Options{Out: out, Package: "api", Module: "example.com/sdk/api"})
		if err == nil || !strings.Contains(err.Error(), "stat") {
			t.Fatalf("Generate() = %v, want a stat error", err)
		}
	})
}

func TestGenerateValidation(t *testing.T) {
	doc := testDoc("getItem", jsonResponse(stringSchema()))

	if err := Generate(nil, Options{Out: t.TempDir(), Package: "api"}); err == nil || !strings.Contains(err.Error(), "nil document") {
		t.Fatalf("Generate(nil) = %v", err)
	}
	if err := Generate(doc, Options{Package: "api"}); err == nil || !strings.Contains(err.Error(), "output directory") {
		t.Fatalf("Generate(no out) = %v", err)
	}
	if err := Generate(doc, Options{Out: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "package name") {
		t.Fatalf("Generate(no package) = %v", err)
	}
	if err := Generate(doc, Options{Out: t.TempDir(), Package: "api", Module: "bad module"}); err == nil || !strings.Contains(err.Error(), "module path") {
		t.Fatalf("Generate(bad module) = %v", err)
	}

	bad := testDoc("getItem", jsonResponse(stringSchema()))
	bad.Components.Schemas = map[string]*openapi.Schema{
		"Bad": {Type: openapi.Type{openapi.TypeString}, Examples: []any{make(chan int)}},
	}
	if err := Generate(bad, Options{Out: t.TempDir(), Package: "api"}); err == nil || !strings.Contains(err.Error(), "encode document") {
		t.Fatalf("Generate(bad document) = %v", err)
	}
}
