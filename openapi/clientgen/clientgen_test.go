package clientgen

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/clienttest"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

func TestGenerateOptionsValidation(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(clienttest.StringSchema()))

	tests := []struct {
		name string
		doc  *openapi.Document
		opts Options
		want string
	}{
		{name: "nil document", opts: Options{Out: t.TempDir(), Package: "api"}, want: "nil document"},
		{name: "missing output", doc: doc, opts: Options{Package: "api"}, want: "output directory"},
		{name: "missing package", doc: doc, opts: Options{Out: t.TempDir()}, want: "package name"},
		{name: "invalid package", doc: doc, opts: Options{Out: t.TempDir(), Package: "users-api"}, want: "not a valid Go package name"},
		{name: "invalid module", doc: doc, opts: Options{Out: t.TempDir(), Package: "api", Module: "bad module"}, want: "module path"},
		{name: "unsupported language", doc: doc, opts: Options{Language: "typescript", Out: t.TempDir(), Package: "api"}, want: "unsupported language"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Generate(tt.doc, tt.opts)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Generate() = %v, want error containing %q", err, tt.want)
			}
		})
	}
}

func TestGenerateDispatchesLanguages(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(clienttest.StringSchema()))

	tests := []struct {
		name     string
		opts     Options
		wantFile string
		wantLock string
	}{
		{
			name:     "go",
			opts:     Options{Out: "", Package: "api"},
			wantFile: "client.gen.go",
			wantLock: "go",
		},
		{
			name:     "typescript",
			opts:     Options{Language: "ts"},
			wantFile: "client.gen.ts",
			wantLock: "ts",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			opts := tt.opts
			opts.Out = dir
			if err := Generate(doc, opts); err != nil {
				t.Fatalf("Generate() error = %v", err)
			}
			if _, err := os.Stat(filepath.Join(dir, tt.wantFile)); err != nil {
				t.Fatalf("generated file: %v", err)
			}

			data, err := os.ReadFile(filepath.Join(dir, "zhclient.lock")) //nolint:gosec // test-controlled path
			if err != nil {
				t.Fatal(err)
			}
			var lock lockFile
			if err := json.Unmarshal(data, &lock); err != nil {
				t.Fatal(err)
			}
			if lock.Language != tt.wantLock {
				t.Fatalf("lock language = %q, want %q", lock.Language, tt.wantLock)
			}
		})
	}
}

func TestGenerateDocumentIsOptIn(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(clienttest.StringSchema()))
	want, err := doc.JSON()
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(want)

	for _, language := range []string{"go", "ts"} {
		t.Run(language, func(t *testing.T) {
			dir := t.TempDir()
			if err := Generate(doc, Options{
				Language:        language,
				Out:             dir,
				Package:         "api",
				IncludeDocument: true,
			}); err != nil {
				t.Fatalf("Generate() error = %v", err)
			}

			got, err := os.ReadFile(filepath.Join(dir, "openapi.json")) //nolint:gosec // test-controlled path
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("openapi.json = %q, want %q", got, want)
			}
			lockData, err := os.ReadFile(filepath.Join(dir, "zhclient.lock")) //nolint:gosec // test-controlled path
			if err != nil {
				t.Fatal(err)
			}
			var lock lockFile
			if err := json.Unmarshal(lockData, &lock); err != nil {
				t.Fatal(err)
			}
			if lock.SpecSHA256 != hex.EncodeToString(sum[:]) {
				t.Fatalf("lock specSha256 = %q, want the openapi.json hash", lock.SpecSHA256)
			}
		})
	}
}

func TestGenerateOmitsDocumentByDefault(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(clienttest.StringSchema()))
	dir := t.TempDir()
	if err := Generate(doc, Options{Out: dir, Package: "api"}); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "openapi.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("openapi.json error = %v, want not exist", err)
	}
}

func TestGenerateCheckDetectsDrift(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(clienttest.StringSchema()))

	for _, language := range []string{"go", "ts"} {
		t.Run(language, func(t *testing.T) {
			dir := t.TempDir()
			opts := Options{Language: language, Out: dir, Package: "api"}
			if err := Generate(doc, opts); err != nil {
				t.Fatalf("Generate() error = %v", err)
			}

			check := opts
			check.Check = true
			if err := Generate(doc, check); err != nil {
				t.Fatalf("Generate(Check) error = %v", err)
			}

			name := "client.gen.go"
			if language == "ts" {
				name = "client.gen.ts"
			}
			clienttest.AppendFile(t, filepath.Join(dir, name), "\n// drift\n")
			if err := Generate(doc, check); err == nil || !strings.Contains(err.Error(), "out of date") {
				t.Fatalf("Generate(Check) after edit = %v, want an out of date error", err)
			}
		})
	}
}

func TestGenerateRemovesStaleFiles(t *testing.T) {
	withModel := clienttest.TestDoc("getItem", clienttest.JSONResponse(
		&openapi.Schema{Ref: "#/components/schemas/Item"},
	))
	withModel.Components.Schemas = map[string]*openapi.Schema{
		"Item": {
			Type: openapi.Type{openapi.TypeObject},
			Properties: map[string]*openapi.Schema{
				"id": clienttest.StringSchema(),
			},
		},
	}
	plain := clienttest.TestDoc("getItem", clienttest.JSONResponse(clienttest.StringSchema()))

	t.Run("conditional file", func(t *testing.T) {
		dir := t.TempDir()
		opts := Options{Out: dir, Package: "api"}
		if err := Generate(withModel, opts); err != nil {
			t.Fatalf("Generate() error = %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, "models.gen.go")); err != nil {
			t.Fatalf("models.gen.go: %v", err)
		}

		if err := Generate(plain, opts); err != nil {
			t.Fatalf("Generate() error = %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, "models.gen.go")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("models.gen.go error = %v, want not exist", err)
		}
	})

	t.Run("language switch", func(t *testing.T) {
		dir := t.TempDir()
		if err := Generate(withModel, Options{Out: dir, Package: "api"}); err != nil {
			t.Fatalf("Generate(go) error = %v", err)
		}
		if err := Generate(withModel, Options{Language: "ts", Out: dir}); err != nil {
			t.Fatalf("Generate(ts) error = %v", err)
		}
		for _, name := range []string{"client.gen.go", "models.gen.go"} {
			if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("%s error = %v, want not exist", name, err)
			}
		}
		if _, err := os.Stat(filepath.Join(dir, "models.gen.ts")); err != nil {
			t.Fatalf("models.gen.ts: %v", err)
		}
	})
}

func TestGenerateCheckDetectsStaleFiles(t *testing.T) {
	withModel := clienttest.TestDoc("getItem", clienttest.JSONResponse(
		&openapi.Schema{Ref: "#/components/schemas/Item"},
	))
	withModel.Components.Schemas = map[string]*openapi.Schema{
		"Item": {
			Type: openapi.Type{openapi.TypeObject},
			Properties: map[string]*openapi.Schema{
				"id": clienttest.StringSchema(),
			},
		},
	}
	plain := clienttest.TestDoc("getItem", clienttest.JSONResponse(clienttest.StringSchema()))

	source := t.TempDir()
	if err := Generate(withModel, Options{Out: source, Package: "api"}); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	dir := t.TempDir()
	if err := Generate(plain, Options{Out: dir, Package: "api"}); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(source, "models.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "models.gen.go"), data, 0o600); err != nil { //nolint:gosec // test-controlled path
		t.Fatal(err)
	}
	err = Generate(plain, Options{Out: dir, Package: "api", Check: true})
	if err == nil || !strings.Contains(err.Error(), "models.gen.go (stale)") {
		t.Fatalf("Generate(Check) = %v, want a stale file error", err)
	}
}

func TestValidModulePath(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{"example.com/sdk/api", true},
		{"example.com/sdk/api/v2", true},
		{"example", true},
		{"", false},
		{"/example", false},
		{"example/", false},
		{"example//api", false},
		{"example/../api", false},
		{"example/api\"bad", false},
		{"example/api bad", false},
	}

	for _, tt := range tests {
		if got := validModulePath(tt.path); got != tt.want {
			t.Errorf("validModulePath(%q) = %v, want %v", tt.path, got, tt.want)
		}
	}
}

func TestGenerateRejectsVersionInjection(t *testing.T) {
	for _, version := range []string{
		"3.1.0\nconst pwned = 1; //",
		"3.1.0\u2028const pwned = 1; //",
	} {
		doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(clienttest.StringSchema()))
		doc.OpenAPI = version
		err := Generate(doc, Options{Out: t.TempDir(), Package: "api"})
		if err == nil || !strings.Contains(err.Error(), "line separator") {
			t.Fatalf("Generate() with %q = %v, want a control character error", version, err)
		}
	}
}

func TestGenerateSanitizesInfoMetadata(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(clienttest.StringSchema()))
	doc.Info.Title = "Widgets\n//go:generate echo pwned"
	doc.Info.Version = "1.0.0\n//go:generate echo pwned"
	dir := t.TempDir()
	if err := Generate(doc, Options{Out: dir, Package: "api"}); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	for _, name := range []string{"doc.gen.go", "client.gen.go"} {
		data, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // test-controlled generated path
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "\n//go:generate") {
			t.Fatalf("%s contains an injected directive:\n%s", name, data)
		}
	}
}

func TestGoNamingHelpers(t *testing.T) {
	if got := GoExported("user_id"); got != "UserID" {
		t.Fatalf("GoExported() = %q, want UserID", got)
	}
	if got := GoLocal("user_id"); got != "userID" {
		t.Fatalf("GoLocal() = %q, want userID", got)
	}
}

func TestGenerateWritesGoMod(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(clienttest.StringSchema()))
	dir := t.TempDir()
	opts := Options{Out: dir, Package: "api", Module: "example.com/api"}
	if err := Generate(doc, opts); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	path := filepath.Join(dir, "go.mod")
	data, err := os.ReadFile(path) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	want := "module example.com/api\n\ngo 1.27.0\n\nrequire go.zerohttp.dev/client/v2 v2.5.0\n"
	if string(data) != want {
		t.Fatalf("go.mod = %q, want %q", data, want)
	}

	clienttest.AppendFile(t, path, "\n// local change\n")
	if err := Generate(doc, opts); err != nil {
		t.Fatalf("Generate() with existing go.mod error = %v", err)
	}
	data, err = os.ReadFile(path) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "// local change") {
		t.Fatalf("Generate() overwrote an existing go.mod:\n%s", data)
	}

	check := opts
	check.Check = true
	if err := Generate(doc, check); err != nil {
		t.Fatalf("Generate(Check) with local go.mod error = %v", err)
	}

	tsDir := t.TempDir()
	if err := Generate(doc, Options{
		Language: "ts",
		Out:      tsDir,
		Module:   "example.com/api",
	}); err != nil {
		t.Fatalf("Generate(ts) error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(tsDir, "go.mod")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("TypeScript output wrote go.mod: %v", err)
	}
}

func TestGenerateCheckProblems(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(clienttest.StringSchema()))
	opts := Options{Out: t.TempDir(), Package: "api", Check: true}
	if err := Generate(doc, Options{Out: opts.Out, Package: "api"}); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	if err := os.Remove(filepath.Join(opts.Out, "client.gen.go")); err != nil {
		t.Fatal(err)
	}
	if err := Generate(doc, opts); err == nil || !strings.Contains(err.Error(), "client.gen.go (missing)") {
		t.Fatalf("Generate(Check) with missing file = %v, want a missing error", err)
	}

	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "client.gen.go"), 0o750); err != nil {
		t.Fatal(err)
	}
	opts.Out = dir
	if err := Generate(doc, opts); err == nil || !strings.Contains(err.Error(), "read") {
		t.Fatalf("Generate(Check) with unreadable file = %v, want a read error", err)
	}
}

func TestWriteGeneratedFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "go.mod")
	if err := os.WriteFile(path, []byte("custom\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	files := []engine.File{{
		Path:         "go.mod",
		Data:         []byte("generated\n"),
		OnlyIfAbsent: true,
	}}

	if err := writeGeneratedFiles(dir, "go", files, true); err != nil {
		t.Fatalf("writeGeneratedFiles(Check) error = %v", err)
	}
	if err := writeGeneratedFiles(dir, "go", files, false); err != nil {
		t.Fatalf("writeGeneratedFiles() error = %v", err)
	}
	data, err := os.ReadFile(path) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "custom\n" {
		t.Fatalf("writeGeneratedFiles() overwrote OnlyIfAbsent file: %q", data)
	}

	outFile := filepath.Join(t.TempDir(), "out")
	if err := os.WriteFile(outFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	file := engine.File{Path: "go.mod", Data: []byte("x"), OnlyIfAbsent: true}
	if err := writeGeneratedFiles(outFile, "go", []engine.File{file}, false); err == nil ||
		!strings.Contains(err.Error(), "stat") {
		t.Fatalf("writeGeneratedFiles() stat error = %v", err)
	}
	if err := writeGeneratedFiles(outFile, "go", []engine.File{{Path: "client.gen.go", Data: []byte("x")}}, false); err == nil ||
		!strings.Contains(err.Error(), "create directory") {
		t.Fatalf("writeGeneratedFiles() mkdir error = %v", err)
	}

	blocked := t.TempDir()
	if err := os.Mkdir(filepath.Join(blocked, "client.gen.go"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := writeGeneratedFiles(blocked, "go", []engine.File{{Path: "client.gen.go", Data: []byte("x")}}, false); err == nil ||
		!strings.Contains(err.Error(), "write") {
		t.Fatalf("writeGeneratedFiles() write error = %v", err)
	}
}

func TestGenerateEncodeDocumentError(t *testing.T) {
	response := clienttest.JSONResponse(clienttest.StringSchema())
	response.Content["application/json"].Example = func() {}
	doc := clienttest.TestDoc("getItem", response)

	err := Generate(doc, Options{Out: t.TempDir(), Package: "api"})
	if err == nil || !strings.Contains(err.Error(), "encode document") {
		t.Fatalf("Generate() = %v, want an encode error", err)
	}
}

func TestGenerateRendererError(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(&openapi.Schema{
		Boolean: new(false),
	}))

	err := Generate(doc, Options{Out: t.TempDir(), Package: "api"})
	if err == nil || !strings.Contains(err.Error(), "false schemas") {
		t.Fatalf("Generate() = %v, want a renderer error", err)
	}
}

func TestGenerateRequestMediaType(t *testing.T) {
	schema := &openapi.Schema{
		Type: openapi.Type{openapi.TypeObject},
		Properties: map[string]*openapi.Schema{
			"name": {Type: openapi.Type{openapi.TypeString}},
		},
	}
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Media API", Version: "1.0.0"},
		Paths: openapi.Paths{
			"/items": &openapi.PathItem{
				Post: &openapi.Operation{
					OperationID: "createItem",
					RequestBody: &openapi.RequestBody{Content: map[string]*openapi.MediaType{
						"application/json":                  {Schema: schema},
						"application/x-www-form-urlencoded": {Schema: schema},
					}},
					Responses: openapi.Responses{"204": &openapi.Response{Description: "none"}},
				},
			},
		},
	}

	tests := []struct {
		language   string
		file       string
		formMarker string
		jsonMarker string
	}{
		{language: "go", file: "client.gen.go", formMarker: "zhclient.FormBody(body)", jsonMarker: "req.JSON = body"},
		{language: "ts", file: "client.gen.ts", formMarker: "formBody(body)", jsonMarker: "jsonBody(body)"},
	}
	for _, tt := range tests {
		t.Run(tt.language, func(t *testing.T) {
			dir := t.TempDir()
			if err := Generate(doc, Options{
				Language:         tt.language,
				Out:              dir,
				Package:          "api",
				RequestMediaType: "application/x-www-form-urlencoded",
			}); err != nil {
				t.Fatalf("Generate() error = %v", err)
			}
			data, err := os.ReadFile(filepath.Join(dir, tt.file)) //nolint:gosec // test-controlled path
			if err != nil {
				t.Fatal(err)
			}
			client := string(data)
			if !strings.Contains(client, tt.formMarker) {
				t.Fatalf("preferred output missing %q:\n%s", tt.formMarker, client)
			}
			if strings.Contains(client, tt.jsonMarker) {
				t.Fatalf("preferred output still contains %q:\n%s", tt.jsonMarker, client)
			}

			defaultDir := t.TempDir()
			if err := Generate(doc, Options{
				Language: tt.language,
				Out:      defaultDir,
				Package:  "api",
			}); err != nil {
				t.Fatalf("Generate(default) error = %v", err)
			}
			data, err = os.ReadFile(filepath.Join(defaultDir, tt.file)) //nolint:gosec // test-controlled path
			if err != nil {
				t.Fatal(err)
			}
			defaultClient := string(data)
			if !strings.Contains(defaultClient, tt.jsonMarker) {
				t.Fatalf("default output missing %q:\n%s", tt.jsonMarker, defaultClient)
			}
			if strings.Contains(defaultClient, tt.formMarker) {
				t.Fatalf("default output contains %q:\n%s", tt.formMarker, defaultClient)
			}
		})
	}
}
