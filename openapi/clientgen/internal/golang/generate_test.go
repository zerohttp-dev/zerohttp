package golang_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/clienttest"
)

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
				Responses:   openapi.Responses{"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/Timestamp"})},
			}},
		},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Out: dir, Package: "timeapi", Module: "example.com/sdk/timeapi"}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "models.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "type Timestamp = time.Time") {
		t.Fatalf("date-time component is not an alias:\n%s", data)
	}
	clienttest.CompileGenerated(t, dir)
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
				Responses:   openapi.Responses{"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/Text"})},
			}},
			"/alias": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getAlias",
				Responses:   openapi.Responses{"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/Alias"})},
			}},
		},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Out: dir, Package: "aliasapi", Module: "example.com/sdk/aliasapi"}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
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
	clienttest.CompileGenerated(t, dir)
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
	if err := clientgen.Generate(doc, clientgen.Options{Out: dir, Package: "paramsapi", Module: "example.com/sdk/paramsapi"}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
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
	clienttest.CompileGenerated(t, dir)
}

func TestGenerateWriteErrors(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(stringSchema()))

	t.Run("output is file", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "out")
		if err := os.WriteFile(out, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		err := clientgen.Generate(doc, clientgen.Options{Out: out, Package: "api"})
		if err == nil || !strings.Contains(err.Error(), "create directory") {
			t.Fatalf("clientgen.Generate() = %v, want a create directory error", err)
		}
	})

	t.Run("generated file is directory", func(t *testing.T) {
		out := t.TempDir()
		if err := os.MkdirAll(filepath.Join(out, "client.gen.go"), 0o750); err != nil {
			t.Fatal(err)
		}
		err := clientgen.Generate(doc, clientgen.Options{Out: out, Package: "api"})
		if err == nil || !strings.Contains(err.Error(), "write") {
			t.Fatalf("clientgen.Generate() = %v, want a write error", err)
		}
	})

	t.Run("check read error", func(t *testing.T) {
		out := t.TempDir()
		if err := os.MkdirAll(filepath.Join(out, "client.gen.go"), 0o750); err != nil {
			t.Fatal(err)
		}
		err := clientgen.Generate(doc, clientgen.Options{Out: out, Package: "api", Check: true})
		if err == nil || !strings.Contains(err.Error(), "read") {
			t.Fatalf("clientgen.Generate(Check) = %v, want a read error", err)
		}
	})

	t.Run("stat error", func(t *testing.T) {
		out := t.TempDir()
		if err := os.Symlink("go.mod", filepath.Join(out, "go.mod")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		err := clientgen.Generate(doc, clientgen.Options{Out: out, Package: "api", Module: "example.com/sdk/api"})
		if err == nil || !strings.Contains(err.Error(), "stat") {
			t.Fatalf("clientgen.Generate() = %v, want a stat error", err)
		}
	})
}

func TestGenerateValidation(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(stringSchema()))

	if err := clientgen.Generate(nil, clientgen.Options{Out: t.TempDir(), Package: "api"}); err == nil || !strings.Contains(err.Error(), "nil document") {
		t.Fatalf("clientgen.Generate(nil) = %v", err)
	}
	if err := clientgen.Generate(doc, clientgen.Options{Package: "api"}); err == nil || !strings.Contains(err.Error(), "output directory") {
		t.Fatalf("clientgen.Generate(no out) = %v", err)
	}
	if err := clientgen.Generate(doc, clientgen.Options{Out: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "package name") {
		t.Fatalf("clientgen.Generate(no package) = %v", err)
	}
	if err := clientgen.Generate(doc, clientgen.Options{Out: t.TempDir(), Package: "api", Module: "bad module"}); err == nil || !strings.Contains(err.Error(), "module path") {
		t.Fatalf("clientgen.Generate(bad module) = %v", err)
	}

	bad := clienttest.TestDoc("getItem", clienttest.JSONResponse(stringSchema()))
	bad.Components.Schemas = map[string]*openapi.Schema{
		"Bad": {Type: openapi.Type{openapi.TypeString}, Examples: []any{make(chan int)}},
	}
	if err := clientgen.Generate(bad, clientgen.Options{Out: t.TempDir(), Package: "api"}); err == nil || !strings.Contains(err.Error(), "encode document") {
		t.Fatalf("clientgen.Generate(bad document) = %v", err)
	}
}

func TestGenerateNestedFormBodies(t *testing.T) {
	metadata := &openapi.Schema{
		Type: openapi.Type{openapi.TypeObject},
		Properties: map[string]*openapi.Schema{
			"role": {Type: openapi.Type{openapi.TypeString}},
		},
	}
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Form API", Version: "1.0.0"},
		Paths: openapi.Paths{
			"/form": &openapi.PathItem{Post: &openapi.Operation{
				OperationID: "submitForm",
				RequestBody: &openapi.RequestBody{Content: map[string]*openapi.MediaType{
					"application/x-www-form-urlencoded": {
						Schema: &openapi.Schema{
							Type: openapi.Type{openapi.TypeObject},
							Properties: map[string]*openapi.Schema{
								"metadata": metadata,
								"tags":     {Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
							},
						},
						Encoding: map[string]*openapi.Encoding{
							"tags": {Explode: boolPointer(false)},
						},
					},
				}},
				Responses: openapi.Responses{"204": {Description: "none"}},
			}},
			"/upload": &openapi.PathItem{Post: &openapi.Operation{
				OperationID: "upload",
				RequestBody: &openapi.RequestBody{Content: map[string]*openapi.MediaType{
					"multipart/form-data": {
						Schema: &openapi.Schema{
							Type: openapi.Type{openapi.TypeObject},
							Properties: map[string]*openapi.Schema{
								"metadata": metadata,
								"file":     {Type: openapi.Type{openapi.TypeString}, Format: "binary"},
								"tags":     {Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
							},
						},
						Encoding: map[string]*openapi.Encoding{
							"file": {ContentType: "application/pdf"},
							"tags": {Style: "pipeDelimited"},
						},
					},
				}},
				Responses: openapi.Responses{"204": {Description: "none"}},
			}},
		},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Out: dir, Package: "formapi", Module: "example.com/sdk/formapi"}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	for _, want := range []string{
		`zhclient.FormBody(body, zhclient.FormEncoding{Name: "tags", Separator: ","})`,
		`zhclient.MultipartBody(body, zhclient.FormEncoding{Name: "file", Separator: "", ContentType: "application/pdf"}, zhclient.FormEncoding{Name: "tags", Separator: "|"})`,
	} {
		if !strings.Contains(source, want) {
			t.Errorf("generated client is missing %q:\n%s", want, source)
		}
	}
	clienttest.CompileGenerated(t, dir)
}

func boolPointer(value bool) *bool { return &value }
