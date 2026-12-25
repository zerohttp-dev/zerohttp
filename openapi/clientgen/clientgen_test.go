package clientgen

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/clienttest"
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

func TestGoNamingHelpers(t *testing.T) {
	if got := GoExported("user_id"); got != "UserID" {
		t.Fatalf("GoExported() = %q, want UserID", got)
	}
	if got := GoLocal("user_id"); got != "userID" {
		t.Fatalf("GoLocal() = %q, want userID", got)
	}
}
