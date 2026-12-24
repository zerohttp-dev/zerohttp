package clientgen

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

var updateGolden = flag.Bool("clientgen.update", false, "update clientgen golden files")

func TestGenerateUsersAPI(t *testing.T) {
	doc := loadUsersDocument(t)
	dir := t.TempDir()

	err := Generate(doc, Options{
		Out:     dir,
		Package: "usersapi",
		Module:  "example.com/sdk/usersapi",
	})
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	assertGeneratedTree(t, dir, filepath.Join("testdata", "usersapi"))
	compileGenerated(t, dir)
	writeUsersRoundTripTest(t, dir)
	testGenerated(t, dir)
}

func TestGenerateDeterministic(t *testing.T) {
	doc := loadUsersDocument(t)
	first := t.TempDir()
	second := t.TempDir()

	for _, dir := range []string{first, second} {
		if err := Generate(doc, Options{
			Out:     dir,
			Package: "usersapi",
			Module:  "example.com/sdk/usersapi",
		}); err != nil {
			t.Fatalf("Generate() error = %v", err)
		}
	}

	firstFiles := readTree(t, first)
	secondFiles := readTree(t, second)
	if !slices.Equal(firstFiles, secondFiles) {
		t.Fatalf("file sets differ: %v and %v", firstFiles, secondFiles)
	}
	for _, rel := range firstFiles {
		firstData, err := os.ReadFile(filepath.Join(first, filepath.FromSlash(rel))) //nolint:gosec // test-controlled path
		if err != nil {
			t.Fatal(err)
		}
		secondData, err := os.ReadFile(filepath.Join(second, filepath.FromSlash(rel))) //nolint:gosec // test-controlled path
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(firstData, secondData) {
			t.Errorf("%s is not deterministic", rel)
		}
	}
}

func TestGenerateCheck(t *testing.T) {
	doc := loadUsersDocument(t)
	dir := t.TempDir()
	opts := Options{
		Out:     dir,
		Package: "usersapi",
		Module:  "example.com/sdk/usersapi",
	}

	if err := Generate(doc, opts); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	checkOpts := opts
	checkOpts.Check = true
	if err := Generate(doc, checkOpts); err != nil {
		t.Fatalf("Generate(Check) error = %v", err)
	}

	clientPath := filepath.Join(dir, "client.gen.go")
	appendFile(t, clientPath, "\n// drift\n")
	err := Generate(doc, checkOpts)
	if err == nil || !strings.Contains(err.Error(), "out of date") {
		t.Fatalf("Generate(Check) after edit = %v, want an out of date error", err)
	}

	if err := Generate(doc, opts); err != nil {
		t.Fatalf("regenerate after edit: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "models.gen.go")); err != nil {
		t.Fatal(err)
	}
	err = Generate(doc, checkOpts)
	if err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("Generate(Check) after delete = %v, want a missing file error", err)
	}

	if err := Generate(doc, opts); err != nil {
		t.Fatalf("regenerate after delete: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/custom\n\ngo 1.27.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Generate(doc, checkOpts); err != nil {
		t.Fatalf("Generate(Check) with a user-owned go.mod = %v, want nil", err)
	}

	if err := os.Remove(filepath.Join(dir, "go.mod")); err != nil {
		t.Fatal(err)
	}
	err = Generate(doc, checkOpts)
	if err == nil || !strings.Contains(err.Error(), "go.mod (missing)") {
		t.Fatalf("Generate(Check) without go.mod = %v, want a missing go.mod error", err)
	}
}

func TestGenerateNoOperations(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Empty API", Version: "1.0.0"},
		Paths:   openapi.Paths{},
	}
	dir := t.TempDir()

	if err := Generate(doc, Options{
		Out:     dir,
		Package: "emptyapi",
		Module:  "example.com/sdk/emptyapi",
	}); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	files := readTree(t, dir)
	for _, unwanted := range []string{"models.gen.go", "params.gen.go"} {
		if slices.Contains(files, unwanted) {
			t.Errorf("unexpected file %s", unwanted)
		}
	}

	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "ErrNotImplemented") {
		t.Error("client without operations should not declare ErrNotImplemented")
	}
	compileGenerated(t, dir)
}

func TestGenerateRequiresOperationID(t *testing.T) {
	doc := testDoc("", jsonResponse(&openapi.Schema{Type: openapi.Type{openapi.TypeString}}))
	err := Generate(doc, Options{Out: t.TempDir(), Package: "api"})
	if err == nil || !strings.Contains(err.Error(), "operationId is required") {
		t.Fatalf("Generate() = %v, want an operationId error", err)
	}
}

func TestGenerateDuplicateOperationIDs(t *testing.T) {
	doc := testDoc("same", jsonResponse(&openapi.Schema{Type: openapi.Type{openapi.TypeString}}))
	doc.Paths["/others"] = &openapi.PathItem{
		Get: &openapi.Operation{
			OperationID: "same",
			Responses: openapi.Responses{
				"200": jsonResponse(&openapi.Schema{Type: openapi.Type{openapi.TypeString}}),
			},
		},
	}

	err := Generate(doc, Options{Out: t.TempDir(), Package: "api"})
	if err == nil || !strings.Contains(err.Error(), "duplicate operationId") {
		t.Fatalf("Generate() = %v, want a duplicate operationId error", err)
	}
}

func TestGenerateUnsupportedLanguage(t *testing.T) {
	doc := testDoc("getItem", jsonResponse(&openapi.Schema{Type: openapi.Type{openapi.TypeString}}))
	err := Generate(doc, Options{Language: "typescript", Out: t.TempDir(), Package: "api"})
	if err == nil || !strings.Contains(err.Error(), "unsupported language") {
		t.Fatalf("Generate() = %v, want an unsupported language error", err)
	}
}

func TestGenerateRejectsInvalidPackage(t *testing.T) {
	doc := testDoc("getItem", jsonResponse(&openapi.Schema{Type: openapi.Type{openapi.TypeString}}))
	err := Generate(doc, Options{Out: t.TempDir(), Package: "users-api"})
	if err == nil || !strings.Contains(err.Error(), "not a valid Go package name") {
		t.Fatalf("Generate() = %v, want a package name error", err)
	}
}

func TestGenerateAllowAny(t *testing.T) {
	doc := testDoc("getRaw", jsonResponse(&openapi.Schema{}))
	dir := t.TempDir()

	err := Generate(doc, Options{Out: dir, Package: "api", Module: "example.com/sdk/api"})
	if err == nil || !strings.Contains(err.Error(), "unconstrained") {
		t.Fatalf("Generate() = %v, want an unconstrained schema error", err)
	}

	if err := Generate(doc, Options{
		Out:      dir,
		Package:  "api",
		Module:   "example.com/sdk/api",
		AllowAny: true,
	}); err != nil {
		t.Fatalf("Generate(AllowAny) error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "json.RawMessage") {
		t.Fatal("generated client does not use json.RawMessage")
	}
	compileGenerated(t, dir)
}

func TestGenerateRejectsUnsupportedSchemas(t *testing.T) {
	tests := []struct {
		name   string
		schema *openapi.Schema
		want   string
	}{
		{
			name: "oneOf",
			schema: &openapi.Schema{OneOf: []*openapi.Schema{
				{Type: openapi.Type{openapi.TypeString}},
				{Type: openapi.Type{openapi.TypeInteger}},
			}},
			want: "oneOf",
		},
		{
			name:   "external ref",
			schema: &openapi.Schema{Ref: "https://example.com/schemas/item.json"},
			want:   "external or unsupported $ref",
		},
		{
			name:   "missing component",
			schema: &openapi.Schema{Ref: "#/components/schemas/Missing"},
			want:   "missing component",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := testDoc("getItem", jsonResponse(tt.schema))
			err := Generate(doc, Options{Out: t.TempDir(), Package: "api"})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Generate() = %v, want error containing %q", err, tt.want)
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

func loadUsersDocument(t *testing.T) *openapi.Document {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "testdata", "users-api.json.golden"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var doc openapi.Document
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	return &doc
}

func testDoc(operationID string, response *openapi.Response) *openapi.Document {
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

func jsonResponse(schema *openapi.Schema) *openapi.Response {
	return &openapi.Response{
		Description: "OK",
		Content: map[string]*openapi.MediaType{
			"application/json": {Schema: schema},
		},
	}
}

func compileGenerated(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("go", "build", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK="+workspaceFor(t, dir))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated package does not build: %v\n%s", err, out)
	}
}

func testGenerated(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("go", "test", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK="+workspaceFor(t, dir))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated package tests failed: %v\n%s", err, out)
	}
}

func workspaceFor(t *testing.T, dir string) string {
	t.Helper()
	clientDir, err := filepath.Abs(filepath.Join("..", "..", "client"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(clientDir, "go.mod")); err != nil {
		t.Fatalf("client runtime module: %v", err)
	}
	work := filepath.Join(t.TempDir(), "go.work")
	content := fmt.Sprintf(
		"go 1.27.0\n\nuse (\n\t%s\n\t%s\n)\n",
		workPath(t, dir),
		workPath(t, clientDir),
	)
	if err := os.WriteFile(work, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	return work
}

func workPath(t *testing.T, path string) string {
	t.Helper()

	return strconv.Quote(filepath.ToSlash(canonicalTestPath(t, path)))
}

func canonicalTestPath(t *testing.T, path string) string {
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

func writeUsersRoundTripTest(t *testing.T, dir string) {
	t.Helper()
	const source = `package usersapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	zhclient "go.zerohttp.dev/client/v2"
)

func ptr[T any](v T) *T { return &v }

func TestGeneratedRoundTrip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/users":
			if got := r.URL.Query().Get("limit"); got != "2" {
				t.Errorf("limit = %q, want 2", got)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(UsersListResponse{
				Users: zhclient.Some([]UserResponse{{ID: ptr(int64(1)), Name: ptr("Ada"), Age: ptr(int64(36))}}),
			})
		case r.Method == http.MethodPost && r.URL.Path == "/users":
			var body UserCreateRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode request: %v", err)
			}
			if body.Name != "Grace" || body.Age == nil || *body.Age != 37 {
				t.Errorf("request body = %+v", body)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(UserResponse{ID: ptr(int64(2)), Name: ptr(body.Name), Age: body.Age})
		case r.Method == http.MethodGet && r.URL.Path == "/users/2":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(UserResponse{ID: ptr(int64(2)), Name: ptr("Grace"), Age: ptr(int64(37))})
		case r.Method == http.MethodDelete && r.URL.Path == "/users/2":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c, err := NewClient(zhclient.WithBaseURL(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	limit := int64(2)
	list, err := c.ListUsers(context.Background(), &ListUsersParams{Limit: &limit})
	if err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	users, ok := list.Users.Get()
	if !ok || len(users) != 1 || users[0].Name == nil || *users[0].Name != "Ada" {
		t.Fatalf("list = %+v", list)
	}
	created, err := c.CreateUser(context.Background(), &UserCreateRequest{Name: "Grace", Age: ptr(int64(37))})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if created.ID == nil || *created.ID != 2 || created.Name == nil || *created.Name != "Grace" {
		t.Fatalf("created = %+v", created)
	}
	got, err := c.GetUser(context.Background(), 2)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if got.ID == nil || *got.ID != 2 || got.Name == nil || *got.Name != "Grace" {
		t.Fatalf("got = %+v", got)
	}
	if err := c.DeleteUser(context.Background(), 2); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "roundtrip_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertGeneratedTree(t *testing.T, dir, goldenDir string) {
	t.Helper()

	generated := readTree(t, dir)
	if *updateGolden {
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
		for _, rel := range readTree(t, goldenDir) {
			if !slices.Contains(generated, rel) {
				if err := os.Remove(filepath.Join(goldenDir, filepath.FromSlash(rel))); err != nil {
					t.Fatal(err)
				}
			}
		}
		return
	}

	golden := readTree(t, goldenDir)
	if len(golden) == 0 {
		t.Fatalf("no golden files in %s; run go test ./openapi/clientgen -clientgen.update", goldenDir)
	}
	for _, rel := range generated {
		want, err := os.ReadFile(filepath.Join(goldenDir, filepath.FromSlash(rel))) //nolint:gosec // test-controlled path
		if err != nil {
			t.Errorf("%s: missing golden file (run with -clientgen.update)", rel)
			continue
		}
		got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel))) //nolint:gosec // test-controlled path
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s differs from golden (run with -clientgen.update)", rel)
		}
	}
	for _, rel := range golden {
		if !slices.Contains(generated, rel) {
			t.Errorf("golden file %s has no generated counterpart", rel)
		}
	}
}

func readTree(t *testing.T, root string) []string {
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

func appendFile(t *testing.T, path, text string) {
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
