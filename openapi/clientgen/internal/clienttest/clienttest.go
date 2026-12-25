// Package clienttest provides black-box test helpers for generated clients.
package clienttest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

// Dir returns the absolute path to the clientgen package directory.
func Dir(t testing.TB) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("clienttest: locate source file")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

// Fixture returns a path below the clientgen testdata directory.
func Fixture(t testing.TB, elems ...string) string {
	t.Helper()
	parts := append([]string{Dir(t), "testdata"}, elems...)
	return filepath.Join(parts...)
}

// LoadDocument reads and decodes an OpenAPI document below the clientgen
// testdata directory.
func LoadDocument(t testing.TB, elems ...string) *openapi.Document {
	t.Helper()
	data, err := os.ReadFile(Fixture(t, elems...)) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var doc openapi.Document
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	return &doc
}

// LoadUsersDocument returns the users API conformance document.
func LoadUsersDocument(t testing.TB) *openapi.Document {
	t.Helper()
	path := filepath.Join(Dir(t), "..", "testdata", "users-api.json.golden")
	data, err := os.ReadFile(path) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var doc openapi.Document
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	return &doc
}

// JSONResponse returns a 200 JSON response with schema.
func JSONResponse(schema *openapi.Schema) *openapi.Response {
	return &openapi.Response{
		Description: "OK",
		Content: map[string]*openapi.MediaType{
			"application/json": {Schema: schema},
		},
	}
}

// TestDoc returns a one-operation document for generated-client tests.
func TestDoc(operationID string, response *openapi.Response) *openapi.Document {
	return &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Test API", Version: "1.0.0"},
		Paths: openapi.Paths{
			"/items": &openapi.PathItem{
				Get: &openapi.Operation{
					OperationID: operationID,
					Responses:   openapi.Responses{"200": response},
				},
			},
		},
	}
}

// StringSchema returns a string schema.
func StringSchema() *openapi.Schema {
	return &openapi.Schema{Type: openapi.Type{openapi.TypeString}}
}

// ArraySchema returns an array schema with items.
func ArraySchema(items *openapi.Schema) *openapi.Schema {
	return &openapi.Schema{
		Type:  openapi.Type{openapi.TypeArray},
		Items: items,
	}
}

// CompileGenerated builds a generated Go client package.
func CompileGenerated(t testing.TB, dir string) {
	t.Helper()
	cmd := exec.Command("go", "build", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK="+WorkspaceFor(t, dir))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated package does not build: %v\n%s", err, out)
	}
}

// TestGenerated runs the tests of a generated Go client package.
func TestGenerated(t testing.TB, dir string) {
	t.Helper()
	cmd := exec.Command("go", "test", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK="+WorkspaceFor(t, dir))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated package tests failed: %v\n%s", err, out)
	}
}

// WorkspaceFor writes a go.work file that connects a generated module to the
// client runtime and returns its path.
func WorkspaceFor(t testing.TB, dir string) string {
	t.Helper()
	clientDir := filepath.Join(Dir(t), "..", "..", "client")
	if _, err := os.Stat(filepath.Join(clientDir, "go.mod")); err != nil {
		t.Fatalf("client runtime module: %v", err)
	}
	work := filepath.Join(t.TempDir(), "go.work")
	content := fmt.Sprintf(
		"go 1.27.0\n\nuse (\n\t%s\n\t%s\n)\n",
		WorkPath(t, dir),
		WorkPath(t, clientDir),
	)
	if err := os.WriteFile(work, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return work
}

// WorkPath returns path as a quoted go.work use entry.
func WorkPath(t testing.TB, path string) string {
	t.Helper()
	return strconv.Quote(filepath.ToSlash(CanonicalPath(t, path)))
}

// CanonicalPath resolves symlinks in path.
func CanonicalPath(t testing.TB, path string) string {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

// AssertGeneratedTree compares dir with goldenDir. When update is true, it
// rewrites goldenDir from dir instead.
func AssertGeneratedTree(t testing.TB, dir, goldenDir string, update bool) {
	t.Helper()

	generated := ReadTree(t, dir)
	if update {
		if err := os.MkdirAll(goldenDir, 0o750); err != nil {
			t.Fatal(err)
		}
		for _, rel := range generated {
			data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel))) //nolint:gosec // test-controlled path
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(goldenDir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0o600); err != nil { //nolint:gosec // golden paths are generated file names
				t.Fatal(err)
			}
		}
		for _, rel := range ReadTree(t, goldenDir) {
			if !slices.Contains(generated, rel) {
				if err := os.Remove(filepath.Join(goldenDir, filepath.FromSlash(rel))); err != nil {
					t.Fatal(err)
				}
			}
		}
		return
	}

	golden := ReadTree(t, goldenDir)
	if len(golden) == 0 {
		t.Fatalf("no golden files in %s; run generation with update enabled", goldenDir)
	}
	for _, rel := range generated {
		want, err := os.ReadFile(filepath.Join(goldenDir, filepath.FromSlash(rel))) //nolint:gosec // test-controlled path
		if err != nil {
			t.Errorf("%s: missing golden file", rel)
			continue
		}
		got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel))) //nolint:gosec // test-controlled path
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s differs from golden", rel)
		}
	}
	for _, rel := range golden {
		if !slices.Contains(generated, rel) {
			t.Errorf("golden file %s has no generated counterpart", rel)
		}
	}
}

// ReadTree returns every file below root as a sorted slash path.
func ReadTree(t testing.TB, root string) []string {
	t.Helper()

	var files []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("walk %s: %v", root, err)
	}
	sort.Strings(files)
	return files
}

// AppendFile appends text to path.
func AppendFile(t testing.TB, path, text string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			t.Errorf("close %s: %v", path, err)
		}
	}()
	if _, err := file.WriteString(text); err != nil {
		t.Fatal(err)
	}
}
