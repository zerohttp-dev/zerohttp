package golang_test

import (
	"os"
	"path/filepath"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/clienttest"
)

// TestGeneratedWireConformance runs the Go client against the same wire
// fixture the generated TypeScript runtime test uses.
func TestGeneratedWireConformance(t *testing.T) {
	doc := clienttest.LoadDocument(t, "typescript", "parity.json")
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "parity",
		Module:  "example.com/parity",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	wire, err := os.ReadFile(clienttest.Fixture(t, "typescript", "wire.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "wire.json"), wire, 0o600); err != nil { //nolint:gosec // test-controlled path
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(dir, "conformance_test.go"),
		[]byte(goConformanceTest),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	clienttest.TestGenerated(t, dir)
}

const goConformanceTest = `package parity

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"sync"
	"testing"

	zhclient "go.zerohttp.dev/client/v2"
)

type wireCase struct {
	Method     string            ` + "`json:\"method\"`" + `
	Path       string            ` + "`json:\"path\"`" + `
	Query      string            ` + "`json:\"query\"`" + `
	Headers    map[string]string ` + "`json:\"headers\"`" + `
	JSONBody   json.RawMessage   ` + "`json:\"jsonBody\"`" + `
	Body       string            ` + "`json:\"body\"`" + `
	BodyBase64 string            ` + "`json:\"bodyBase64\"`" + `
	Multipart  *wireMultipart    ` + "`json:\"multipart\"`" + `
}

type wireMultipart struct {
	Name  string                     ` + "`json:\"name\"`" + `
	Files map[string]json.RawMessage ` + "`json:\"files\"`" + `
}

type captured struct {
	method string
	path   string
	query  string
	header http.Header
	body   []byte
}

func TestWireConformance(t *testing.T) {
	raw, err := os.ReadFile("wire.json")
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]wireCase
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var capturedRequests []captured
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		capturedRequests = append(capturedRequests, captured{
			method: r.Method,
			path:   r.URL.Path,
			query:  r.URL.RawQuery,
			header: r.Header.Clone(),
			body:   body,
		})
		mu.Unlock()

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/users":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("[]"))
		case r.Method == http.MethodPost && r.URL.Path == "/users":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte("{\"id\":1,\"name\":\"Ada\"}"))
		case r.URL.Path == "/conditional/9":
			w.Header().Set("ETag", "\"tag\"")
			w.WriteHeader(http.StatusNotModified)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()

	client, err := NewClient(
		zhclient.WithBaseURL(server.URL),
		zhclient.WithSecurityBearerToken("bearerAuth", "token"),
		zhclient.WithSecurityBearerToken("oauth", "named"),
	)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	page, perPage := int64(2), int64(10)
	role, active := "admin", true
	min, max := int64(1), int64(5)
	rawValue, session, trace := "a/b:c", "s", "trace"
	if _, err := client.ListUsers(ctx, &ListUsersParams{
		Page:    &page,
		PerPage: &perPage,
		Filter:  &ListUsersParamsFilter{Role: &role, Active: &active},
		Tags:    []string{"a", "b"},
		Csv:     []string{"x", "y"},
		Raw:     &rawValue,
		Session: &session,
		Flags:   []string{"f1", "f2"},
		XTrace:  &trace,
		XFilter: &ListUsersParamsXFilter{Min: &min, Max: &max},
	}); err != nil {
		t.Fatal(err)
	}

	idempotency := "fixed"
	if _, err := client.CreateUser(ctx, &CreateUserParams{
		IdempotencyKey: &idempotency,
	}, &User{ID: 1, Name: "Ada"}); err != nil {
		t.Fatal(err)
	}

	name := "Ada"
	if err := client.SubmitForm(ctx, &SubmitFormRequest{
		Name: &name,
		Tags: zhclient.Some([]string{"a", "b"}),
	}); err != nil {
		t.Fatal(err)
	}

	if err := client.Upload(ctx, &UploadRequest{
		Name:        &name,
		Avatar:      []byte("hello"),
		Attachments: zhclient.Some([][]byte{[]byte("world")}),
	}); err != nil {
		t.Fatal(err)
	}

	ifNoneMatch := "W/\"2\""
	result, err := client.GetConditional(ctx, 9, &GetConditionalParams{IfNoneMatch: &ifNoneMatch})
	if err != nil {
		t.Fatal(err)
	}
	if !result.NotModified {
		t.Fatal("expected a 304 result")
	}

	if err := client.SubmitBlob(ctx, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}

	if len(capturedRequests) != 6 {
		t.Fatalf("captured %d requests, want 6", len(capturedRequests))
	}
	assertRequest(t, capturedRequests[0], wire["listUsers"])
	assertRequest(t, capturedRequests[1], wire["createUser"])
	assertRequest(t, capturedRequests[2], wire["submitForm"])
	assertRequest(t, capturedRequests[3], wire["upload"])
	assertRequest(t, capturedRequests[4], wire["getConditional"])
	assertRequest(t, capturedRequests[5], wire["submitBlob"])
}

func assertRequest(t *testing.T, got captured, want wireCase) {
	t.Helper()
	if got.method != want.Method {
		t.Errorf("method = %q, want %q", got.method, want.Method)
	}
	if got.path != want.Path {
		t.Errorf("path = %q, want %q", got.path, want.Path)
	}
	if got.query != want.Query {
		t.Errorf("query = %q, want %q", got.query, want.Query)
	}
	for name, value := range want.Headers {
		if actual := got.header.Get(name); actual != value {
			t.Errorf("header %s = %q, want %q", name, actual, value)
		}
	}
	switch {
	case len(want.JSONBody) > 0:
		var actualValue, wantValue any
		if err := json.Unmarshal(got.body, &actualValue); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		if err := json.Unmarshal(want.JSONBody, &wantValue); err != nil {
			t.Fatalf("decode fixture body: %v", err)
		}
		if !reflect.DeepEqual(actualValue, wantValue) {
			t.Errorf("JSON body = %s, want %s", got.body, want.JSONBody)
		}
	case want.Body != "":
		if string(got.body) != want.Body {
			t.Errorf("body = %q, want %q", got.body, want.Body)
		}
	case want.BodyBase64 != "":
		if base64.StdEncoding.EncodeToString(got.body) != want.BodyBase64 {
			t.Errorf("body base64 = %q, want %q", base64.StdEncoding.EncodeToString(got.body), want.BodyBase64)
		}
	case want.Multipart != nil:
		assertMultipart(t, got, want.Multipart)
	}
}

func assertMultipart(t *testing.T, got captured, want *wireMultipart) {
	t.Helper()
	_, params, err := mime.ParseMediaType(got.header.Get("Content-Type"))
	if err != nil {
		t.Fatalf("parse multipart content type: %v", err)
	}
	reader := multipart.NewReader(bytes.NewReader(got.body), params["boundary"])
	fields := make(map[string]string)
	files := make(map[string][][]byte)
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read multipart part: %v", err)
		}
		data, err := io.ReadAll(part)
		if err != nil {
			t.Fatalf("read multipart data: %v", err)
		}
		if part.FileName() == "" {
			fields[part.FormName()] = string(data)
			continue
		}
		files[part.FormName()] = append(files[part.FormName()], data)
	}
	if fields["name"] != want.Name {
		t.Errorf("multipart name = %q, want %q", fields["name"], want.Name)
	}
	for name, raw := range want.Files {
		values, err := fixtureFiles(raw)
		if err != nil {
			t.Fatalf("decode fixture file %s: %v", name, err)
		}
		gotFiles := files[name]
		if len(gotFiles) != len(values) {
			t.Errorf("multipart file %s count = %d, want %d", name, len(gotFiles), len(values))
			continue
		}
		for i, value := range values {
			decoded, err := base64.StdEncoding.DecodeString(value)
			if err != nil {
				t.Fatalf("decode fixture file %s: %v", name, err)
			}
			if !bytes.Equal(gotFiles[i], decoded) {
				t.Errorf("multipart file %s[%d] = %q, want %q", name, i, gotFiles[i], decoded)
			}
		}
	}
}

func fixtureFiles(raw json.RawMessage) ([]string, error) {
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		return []string{one}, nil
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return nil, err
	}
	return many, nil
}
`
