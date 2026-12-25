package golang_test

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/clienttest"
)

func TestGenerateUsersAPI(t *testing.T) {
	doc := clienttest.LoadUsersDocument(t)
	dir := t.TempDir()

	err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "usersapi",
		Module:  "example.com/sdk/usersapi",
	})
	if err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	clienttest.AssertGeneratedTree(t, dir, clienttest.Fixture(t, "usersapi"), *updateGolden)
	clienttest.CompileGenerated(t, dir)
	writeUsersRoundTripTest(t, dir)
	clienttest.TestGenerated(t, dir)
}

func TestGenerateDeterministic(t *testing.T) {
	doc := clienttest.LoadUsersDocument(t)
	first := t.TempDir()
	second := t.TempDir()

	for _, dir := range []string{first, second} {
		if err := clientgen.Generate(doc, clientgen.Options{
			Out:     dir,
			Package: "usersapi",
			Module:  "example.com/sdk/usersapi",
		}); err != nil {
			t.Fatalf("clientgen.Generate() error = %v", err)
		}
	}

	firstFiles := clienttest.ReadTree(t, first)
	secondFiles := clienttest.ReadTree(t, second)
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
	doc := clienttest.LoadUsersDocument(t)
	dir := t.TempDir()
	opts := clientgen.Options{
		Out:     dir,
		Package: "usersapi",
		Module:  "example.com/sdk/usersapi",
	}

	if err := clientgen.Generate(doc, opts); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	checkOpts := opts
	checkOpts.Check = true
	if err := clientgen.Generate(doc, checkOpts); err != nil {
		t.Fatalf("clientgen.Generate(Check) error = %v", err)
	}

	clientPath := filepath.Join(dir, "client.gen.go")
	clienttest.AppendFile(t, clientPath, "\n// drift\n")
	err := clientgen.Generate(doc, checkOpts)
	if err == nil || !strings.Contains(err.Error(), "out of date") {
		t.Fatalf("clientgen.Generate(Check) after edit = %v, want an out of date error", err)
	}

	if err := clientgen.Generate(doc, opts); err != nil {
		t.Fatalf("regenerate after edit: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "models.gen.go")); err != nil {
		t.Fatal(err)
	}
	err = clientgen.Generate(doc, checkOpts)
	if err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("clientgen.Generate(Check) after delete = %v, want a missing file error", err)
	}

	if err := clientgen.Generate(doc, opts); err != nil {
		t.Fatalf("regenerate after delete: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/custom\n\ngo 1.27.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := clientgen.Generate(doc, checkOpts); err != nil {
		t.Fatalf("clientgen.Generate(Check) with a user-owned go.mod = %v, want nil", err)
	}

	if err := os.Remove(filepath.Join(dir, "go.mod")); err != nil {
		t.Fatal(err)
	}
	err = clientgen.Generate(doc, checkOpts)
	if err == nil || !strings.Contains(err.Error(), "go.mod (missing)") {
		t.Fatalf("clientgen.Generate(Check) without go.mod = %v, want a missing go.mod error", err)
	}
}

func TestGenerateNoOperations(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Empty API", Version: "1.0.0"},
		Paths:   openapi.Paths{},
	}
	dir := t.TempDir()

	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "emptyapi",
		Module:  "example.com/sdk/emptyapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	files := clienttest.ReadTree(t, dir)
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
	clienttest.CompileGenerated(t, dir)
}

func TestGenerateRequiresOperationID(t *testing.T) {
	doc := clienttest.TestDoc("", clienttest.JSONResponse(&openapi.Schema{Type: openapi.Type{openapi.TypeString}}))
	err := clientgen.Generate(doc, clientgen.Options{Out: t.TempDir(), Package: "api"})
	if err == nil || !strings.Contains(err.Error(), "operationId is required") {
		t.Fatalf("clientgen.Generate() = %v, want an operationId error", err)
	}
}

func TestGenerateDuplicateOperationIDs(t *testing.T) {
	doc := clienttest.TestDoc("same", clienttest.JSONResponse(&openapi.Schema{Type: openapi.Type{openapi.TypeString}}))
	doc.Paths["/others"] = &openapi.PathItem{
		Get: &openapi.Operation{
			OperationID: "same",
			Responses: openapi.Responses{
				"200": clienttest.JSONResponse(&openapi.Schema{Type: openapi.Type{openapi.TypeString}}),
			},
		},
	}

	err := clientgen.Generate(doc, clientgen.Options{Out: t.TempDir(), Package: "api"})
	if err == nil || !strings.Contains(err.Error(), "duplicate operationId") {
		t.Fatalf("clientgen.Generate() = %v, want a duplicate operationId error", err)
	}
}

func TestGenerateUnsupportedLanguage(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(&openapi.Schema{Type: openapi.Type{openapi.TypeString}}))
	err := clientgen.Generate(doc, clientgen.Options{Language: "typescript", Out: t.TempDir(), Package: "api"})
	if err == nil || !strings.Contains(err.Error(), "unsupported language") {
		t.Fatalf("clientgen.Generate() = %v, want an unsupported language error", err)
	}
}

func TestGenerateRejectsInvalidPackage(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(&openapi.Schema{Type: openapi.Type{openapi.TypeString}}))
	err := clientgen.Generate(doc, clientgen.Options{Out: t.TempDir(), Package: "users-api"})
	if err == nil || !strings.Contains(err.Error(), "not a valid Go package name") {
		t.Fatalf("clientgen.Generate() = %v, want a package name error", err)
	}
}

func TestGenerateAllowAny(t *testing.T) {
	doc := clienttest.TestDoc("getRaw", clienttest.JSONResponse(&openapi.Schema{}))
	dir := t.TempDir()

	err := clientgen.Generate(doc, clientgen.Options{Out: dir, Package: "api", Module: "example.com/sdk/api"})
	if err == nil || !strings.Contains(err.Error(), "unconstrained") {
		t.Fatalf("clientgen.Generate() = %v, want an unconstrained schema error", err)
	}

	if err := clientgen.Generate(doc, clientgen.Options{
		Out:      dir,
		Package:  "api",
		Module:   "example.com/sdk/api",
		AllowAny: true,
	}); err != nil {
		t.Fatalf("clientgen.Generate(AllowAny) error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "json.RawMessage") {
		t.Fatal("generated client does not use json.RawMessage")
	}
	clienttest.CompileGenerated(t, dir)
}

func TestGenerateRejectsUnsupportedSchemas(t *testing.T) {
	tests := []struct {
		name   string
		schema *openapi.Schema
		want   string
	}{
		{
			name:   "not",
			schema: &openapi.Schema{Not: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
			want:   "not",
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
			doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(tt.schema))
			err := clientgen.Generate(doc, clientgen.Options{Out: t.TempDir(), Package: "api"})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("clientgen.Generate() = %v, want error containing %q", err, tt.want)
			}
		})
	}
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
