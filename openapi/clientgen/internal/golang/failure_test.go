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

func failureDocument() *openapi.Document {
	item := &openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"id"},
		Properties: map[string]*openapi.Schema{
			"id": {Type: openapi.Type{openapi.TypeString}},
		},
	}
	notFound := &openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"code"},
		Properties: map[string]*openapi.Schema{
			"code": {Type: openapi.Type{openapi.TypeString}},
		},
	}
	rangeError := &openapi.Schema{
		Type:       openapi.Type{openapi.TypeObject},
		Properties: map[string]*openapi.Schema{"detail": {Type: openapi.Type{openapi.TypeString}}},
	}
	problem := &openapi.Schema{
		Type:       openapi.Type{openapi.TypeObject},
		Properties: map[string]*openapi.Schema{"title": {Type: openapi.Type{openapi.TypeString}}},
	}
	mixed := &openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"id", "name"},
		Properties: map[string]*openapi.Schema{
			"id":   {Type: openapi.Type{openapi.TypeString}, ReadOnly: true},
			"name": {Type: openapi.Type{openapi.TypeString}},
		},
	}
	return &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Failure API", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"Item":       item,
			"NotFound":   notFound,
			"RangeError": rangeError,
			"Problem":    problem,
			"Mixed":      mixed,
		}},
		Paths: openapi.Paths{
			"/items/{id}": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getItem",
				Parameters: []*openapi.Parameter{{
					Name: "id", In: "path", Required: true,
					Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
				}},
				Responses: openapi.Responses{
					"200": {
						Description: "OK",
						Content: map[string]*openapi.MediaType{
							"application/json": {Schema: &openapi.Schema{Ref: "#/components/schemas/Item"}},
						},
					},
					"404": {
						Description: "Not Found",
						Content: map[string]*openapi.MediaType{
							"application/json": {Schema: &openapi.Schema{Ref: "#/components/schemas/NotFound"}},
						},
					},
					"409": {Description: "Conflict"},
					"410": {
						Description: "Expired",
						Content: map[string]*openapi.MediaType{
							"application/json": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "date-time"}},
						},
					},
					"422": {
						Description: "Unprocessable Entity",
						Content: map[string]*openapi.MediaType{
							"application/json": {Schema: &openapi.Schema{Ref: "#/components/schemas/Mixed"}},
						},
					},
					"4XX": {
						Description: "Other Client Error",
						Content: map[string]*openapi.MediaType{
							"application/json": {Schema: &openapi.Schema{Ref: "#/components/schemas/RangeError"}},
						},
					},
					"503": {
						Description: "Unavailable",
						Content: map[string]*openapi.MediaType{
							"text/plain": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
						},
					},
					"default": {
						Description: "Unexpected Error",
						Content: map[string]*openapi.MediaType{
							"application/json": {Schema: &openapi.Schema{AnyOf: []*openapi.Schema{
								{Ref: "#/components/schemas/Problem"},
								{Type: openapi.Type{openapi.TypeNull}},
							}}},
						},
					},
				},
			}},
			"/mixed": &openapi.PathItem{Post: &openapi.Operation{
				OperationID: "createMixed",
				RequestBody: &openapi.RequestBody{
					Required: true,
					Content: map[string]*openapi.MediaType{
						"application/json": {Schema: &openapi.Schema{Ref: "#/components/schemas/Mixed"}},
					},
				},
				Responses: openapi.Responses{"204": {Description: "No Content"}},
			}},
		},
	}
}

func TestGenerateFailureTypes(t *testing.T) {
	dir := t.TempDir()
	if err := clientgen.Generate(failureDocument(), clientgen.Options{
		Out:     dir,
		Package: "failureapi",
		Module:  "example.com/sdk/failureapi",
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
		"type GetItemError struct",
		"Base *zhclient.Error",
		"Status404 *NotFound",
		"Status422 *MixedOutput",
		"Status410 *time.Time",
		"Status4XX *RangeError",
		"type MixedInput struct",
		"type MixedOutput struct",
		"Status503 *string",
		"Default *Problem",
		"func (e *GetItemError) Error() string",
		"func (e *GetItemError) Unwrap() error",
		"func (e *GetItemError) DecodeError(base *zhclient.Error) error",
		"case base.StatusCode == 409",
		"case base.StatusCode >= 400 && base.StatusCode < 500",
	} {
		if !strings.Contains(normalized, want) {
			t.Errorf("models are missing %q:\n%s", want, models)
		}
	}

	const source = `package failureapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	zhclient "go.zerohttp.dev/client/v2"
)

func TestFailureTypes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/items/ok":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(` + "`" + `{"id":"1"}` + "`" + `))
		case "/items/missing":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(` + "`" + `{"code":"missing"}` + "`" + `))
		case "/items/empty":
			w.WriteHeader(http.StatusNotFound)
		case "/items/forbidden":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(` + "`" + `{"detail":"no"}` + "`" + `))
		case "/items/conflict":
			w.WriteHeader(http.StatusConflict)
		case "/items/mixed":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(` + "`" + `{"id":"m","name":"bad"}` + "`" + `))
		case "/mixed":
			w.WriteHeader(http.StatusNoContent)
		case "/items/unavailable":
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("down"))
		case "/items/broken":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("{"))
		case "/items/null":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("null"))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(` + "`" + `{"title":"boom"}` + "`" + `))
		}
	}))
	defer srv.Close()

	c, err := NewClient(zhclient.WithBaseURL(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	item, err := c.GetItem(ctx, "ok")
	if err != nil || item.ID != "1" {
		t.Fatalf("GetItem(ok) = %+v, %v", item, err)
	}

	_, err = c.GetItem(ctx, "missing")
	var apiErr *GetItemError
	if !errors.As(err, &apiErr) {
		t.Fatalf("missing error type = %T", err)
	}
	if !apiErr.Base.IsStatus(http.StatusNotFound) || apiErr.Status404 == nil || apiErr.Status404.Code != "missing" {
		t.Fatalf("missing error = %+v", apiErr)
	}
	var base *zhclient.Error
	if !errors.As(err, &base) || base.StatusCode != http.StatusNotFound {
		t.Fatalf("underlying error = %v", err)
	}

	_, err = c.GetItem(ctx, "empty")
	if !errors.As(err, &apiErr) || apiErr.Status404 != nil {
		t.Fatalf("empty error = %+v, %v", apiErr, err)
	}

	_, err = c.GetItem(ctx, "forbidden")
	if !errors.As(err, &apiErr) || apiErr.Status4XX == nil || apiErr.Status4XX.Detail == nil || *apiErr.Status4XX.Detail != "no" {
		t.Fatalf("range error = %+v, %v", apiErr, err)
	}

	_, err = c.GetItem(ctx, "conflict")
	if !errors.As(err, &apiErr) || !apiErr.Base.IsStatus(http.StatusConflict) {
		t.Fatalf("conflict error = %v", err)
	}

	_, err = c.GetItem(ctx, "mixed")
	if !errors.As(err, &apiErr) || apiErr.Status422 == nil || apiErr.Status422.ID != "m" {
		t.Fatalf("directional error = %+v, %v", apiErr, err)
	}
	if err := c.CreateMixed(ctx, &MixedInput{Name: "ok"}); err != nil {
		t.Fatalf("CreateMixed() error = %v", err)
	}

	_, err = c.GetItem(ctx, "unavailable")
	if !errors.As(err, &apiErr) || apiErr.Status503 == nil || *apiErr.Status503 != "down" {
		t.Fatalf("text error = %+v, %v", apiErr, err)
	}

	_, err = c.GetItem(ctx, "broken")
	var decodeErr *zhclient.DecodeError
	if !errors.As(err, &decodeErr) || decodeErr.StatusCode != http.StatusNotFound {
		t.Fatalf("broken error = %v", err)
	}

	_, err = c.GetItem(ctx, "null")
	if !errors.As(err, &apiErr) || apiErr.Default != nil {
		t.Fatalf("nullable default error = %+v, %v", apiErr, err)
	}

	_, err = c.GetItem(ctx, "other")
	if !errors.As(err, &apiErr) || apiErr.Default == nil || apiErr.Default.Title == nil || *apiErr.Default.Title != "boom" {
		t.Fatalf("default error = %+v, %v", apiErr, err)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "failure_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}

	clienttest.CompileGenerated(t, dir)
	clienttest.TestGenerated(t, dir)
}
