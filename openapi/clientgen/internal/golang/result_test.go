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

func resultDocument() *openapi.Document {
	user := &openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"id", "name"},
		Properties: map[string]*openapi.Schema{
			"id":   {Type: openapi.Type{openapi.TypeString}},
			"name": {Type: openapi.Type{openapi.TypeString}},
		},
	}
	job := &openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"id"},
		Properties: map[string]*openapi.Schema{
			"id": {Type: openapi.Type{openapi.TypeString}},
		},
	}
	return &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Result API", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"User": user,
			"Job":  job,
		}},
		Paths: openapi.Paths{
			"/users/{id}": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getUser",
				Parameters: []*openapi.Parameter{{
					Name: "id", In: "path", Required: true,
					Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
				}},
				Responses: openapi.Responses{
					"200": {
						Description: "OK",
						Headers: map[string]*openapi.Header{
							"ETag":         {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
							"X-Rate-Limit": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}, Format: "int32"}},
							"X-Expires": {
								Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "date-time"},
							},
							"X-Enabled": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeBoolean}}},
						},
						Content: map[string]*openapi.MediaType{
							"application/json": {Schema: &openapi.Schema{Ref: "#/components/schemas/User"}},
						},
					},
					"202": {
						Description: "Accepted",
						Content: map[string]*openapi.MediaType{
							"application/json": {Schema: &openapi.Schema{Ref: "#/components/schemas/Job"}},
						},
					},
					"203": {
						Description: "Nullable",
						Content: map[string]*openapi.MediaType{
							"application/json": {Schema: &openapi.Schema{AnyOf: []*openapi.Schema{
								{Ref: "#/components/schemas/Job"},
								{Type: openapi.Type{openapi.TypeNull}},
							}}},
						},
					},
					"204": {Description: "No Content"},
					"206": {
						Description: "Date",
						Content: map[string]*openapi.MediaType{
							"application/json": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "date-time"}},
						},
					},
				},
			}},
			"/simple": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getSimple",
				Responses: openapi.Responses{
					"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/User"}),
				},
			}},
			"/nullable": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getNullable",
				Responses: openapi.Responses{
					"200": {
						Description: "Nullable",
						Content: map[string]*openapi.MediaType{
							"application/json": {Schema: &openapi.Schema{AnyOf: []*openapi.Schema{
								{Ref: "#/components/schemas/User"},
								{Type: openapi.Type{openapi.TypeNull}},
							}}},
						},
					},
				},
			}},
			"/nullable/value": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getNullableValue",
				Responses: openapi.Responses{
					"200": {
						Description: "Nullable",
						Content: map[string]*openapi.MediaType{
							"application/json": {Schema: &openapi.Schema{AnyOf: []*openapi.Schema{
								{Ref: "#/components/schemas/User"},
								{Type: openapi.Type{openapi.TypeNull}},
							}}},
						},
					},
				},
			}},
			"/headered": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getHeadered",
				Responses: openapi.Responses{
					"200": {
						Description: "OK",
						Headers: map[string]*openapi.Header{
							"ETag": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
						},
						Content: map[string]*openapi.MediaType{
							"application/json": {Schema: &openapi.Schema{Ref: "#/components/schemas/User"}},
						},
					},
				},
			}},
		},
	}
}

func TestGenerateResultTypes(t *testing.T) {
	dir := t.TempDir()
	if err := clientgen.Generate(resultDocument(), clientgen.Options{
		Out:     dir,
		Package: "resultapi",
		Module:  "example.com/sdk/resultapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	modelsData, err := os.ReadFile(filepath.Join(dir, "models.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	models := string(modelsData)
	normalized := strings.Join(strings.Fields(models), " ")
	for _, want := range []string{
		"type GetUserResult struct",
		"StatusCode int",
		"Header http.Header",
		"ETag string",
		"XRateLimit int32",
		"XExpires time.Time",
		"XEnabled bool",
		"Status200 *User",
		"Status202 *Job",
		"Status203 *Job",
		"Status206 *time.Time",
		"func (r *GetUserResult) DecodeResponse(status int, header http.Header, body []byte) error",
		"strconv.ParseInt(value, 10, 32)",
		"time.Parse(time.RFC3339, value)",
		"strconv.ParseBool(value)",
		"type GetHeaderedResult struct",
	} {
		if !strings.Contains(normalized, want) {
			t.Errorf("models are missing %q:\n%s", want, models)
		}
	}

	clientData, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	client := string(clientData)
	normalizedClient := strings.Join(strings.Fields(client), " ")
	for _, want := range []string{
		"GetUser(ctx context.Context, id string) (*GetUserResult, error)",
		"GetSimple(ctx context.Context) (*User, error)",
		"GetHeadered(ctx context.Context) (*GetHeaderedResult, error)",
		"GetNullable(ctx context.Context) (*User, error)",
	} {
		if !strings.Contains(normalizedClient, want) {
			t.Errorf("client is missing %q:\n%s", want, client)
		}
	}

	const source = `package resultapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	zhclient "go.zerohttp.dev/client/v2"
)

func TestResultTypes(t *testing.T) {
	expires := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users/ok":
			w.Header().Set("ETag", "v1")
			w.Header().Set("X-Rate-Limit", "10")
			w.Header().Set("X-Expires", expires.Format(time.RFC3339))
			w.Header().Set("X-Enabled", "true")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(` + "`" + `{"id":"1","name":"Ada"}` + "`" + `))
		case "/users/accepted":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(` + "`" + `{"id":"job"}` + "`" + `))
		case "/users/nullable":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNonAuthoritativeInfo)
			_, _ = w.Write([]byte(` + "`" + `{"id":"nullable"}` + "`" + `))
		case "/users/nullable-null":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNonAuthoritativeInfo)
			_, _ = w.Write([]byte(` + "`" + `null` + "`" + `))
		case "/users/none":
			w.WriteHeader(http.StatusNoContent)
		case "/users/bad-header":
			w.Header().Set("X-Rate-Limit", "not-a-number")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(` + "`" + `{"id":"1","name":"Ada"}` + "`" + `))
		case "/simple":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(` + "`" + `{"id":"1","name":"Ada"}` + "`" + `))
		case "/headered":
			w.Header().Set("ETag", "v2")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(` + "`" + `{"id":"1","name":"Ada"}` + "`" + `))
		case "/nullable":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("null"))
		case "/nullable/value":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(` + "`" + `{"id":"1","name":"Ada"}` + "`" + `))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c, err := NewClient(zhclient.WithBaseURL(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	result, err := c.GetUser(ctx, "ok")
	if err != nil {
		t.Fatalf("GetUser() error = %v", err)
	}
	if result.StatusCode != 200 || result.ETag != "v1" || result.XRateLimit != 10 || !result.XEnabled {
		t.Fatalf("result = %+v", result)
	}
	if !result.XExpires.Equal(expires) {
		t.Fatalf("XExpires = %v", result.XExpires)
	}
	if result.Status200 == nil || result.Status200.Name != "Ada" {
		t.Fatalf("Status200 = %+v", result.Status200)
	}

	result, err = c.GetUser(ctx, "accepted")
	if err != nil {
		t.Fatalf("GetUser(accepted) error = %v", err)
	}
	if result.StatusCode != 202 || result.Status202 == nil || result.Status202.ID != "job" {
		t.Fatalf("accepted result = %+v", result)
	}

	result, err = c.GetUser(ctx, "nullable")
	if err != nil {
		t.Fatalf("GetUser(nullable) error = %v", err)
	}
	if result.Status203 == nil || result.Status203.ID != "nullable" {
		t.Fatalf("nullable result = %+v", result)
	}

	result, err = c.GetUser(ctx, "nullable-null")
	if err != nil {
		t.Fatalf("GetUser(nullable-null) error = %v", err)
	}
	if result.Status203 != nil {
		t.Fatalf("nullable-null result = %+v", result)
	}

	result, err = c.GetUser(ctx, "none")
	if err != nil {
		t.Fatalf("GetUser(none) error = %v", err)
	}
	if result.StatusCode != 204 || result.Status200 != nil || result.Status202 != nil {
		t.Fatalf("none result = %+v", result)
	}

	_, err = c.GetUser(ctx, "bad-header")
	var decodeErr *zhclient.DecodeError
	if !errors.As(err, &decodeErr) || decodeErr.StatusCode != 200 {
		t.Fatalf("bad header error = %v", err)
	}

	user, err := c.GetSimple(ctx)
	if err != nil || user.Name != "Ada" {
		t.Fatalf("GetSimple() = %+v, %v", user, err)
	}
	headered, err := c.GetHeadered(ctx)
	if err != nil || headered.ETag != "v2" || headered.Status200 == nil {
		t.Fatalf("GetHeadered() = %+v, %v", headered, err)
	}
	nullable, err := c.GetNullable(ctx)
	if err != nil || nullable != nil {
		t.Fatalf("GetNullable() = %+v, %v", nullable, err)
	}
	nullable, err = c.GetNullableValue(ctx)
	if err != nil || nullable == nil || nullable.Name != "Ada" {
		t.Fatalf("GetNullableValue() = %+v, %v", nullable, err)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "result_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}

	clienttest.CompileGenerated(t, dir)
	clienttest.TestGenerated(t, dir)
}
