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

func stringSchema() *openapi.Schema {
	return &openapi.Schema{Type: openapi.Type{openapi.TypeString}}
}

func arraySchema(items *openapi.Schema) *openapi.Schema {
	return &openapi.Schema{
		Type:  openapi.Type{openapi.TypeArray},
		Items: items,
	}
}

func objectSchema() *openapi.Schema {
	return &openapi.Schema{
		Type: openapi.Type{openapi.TypeObject},
		Properties: map[string]*openapi.Schema{
			"name": stringSchema(),
		},
	}
}

func TestGenerateParameters(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Things API", Version: "1.0.0"},
		Servers: []openapi.Server{{URL: "http://localhost:8080"}},
		Components: openapi.Components{
			Schemas: map[string]*openapi.Schema{
				"ThingCreate": {
					Type: openapi.Type{openapi.TypeObject},
					Properties: map[string]*openapi.Schema{
						"name": stringSchema(),
					},
				},
				"ThingResponse": {
					Type: openapi.Type{openapi.TypeObject},
					Properties: map[string]*openapi.Schema{
						"id":   stringSchema(),
						"name": stringSchema(),
					},
				},
			},
		},
		Paths: openapi.Paths{
			"/things/{id}": &openapi.PathItem{
				Get: &openapi.Operation{
					OperationID: "getThing",
					Parameters: []*openapi.Parameter{
						{
							Name:     "id",
							In:       "path",
							Required: true,
							Schema:   stringSchema(),
						},
						{
							Name:   "status",
							In:     "query",
							Schema: arraySchema(stringSchema()),
						},
						{
							Name:   "X-Ids",
							In:     "header",
							Schema: arraySchema(&openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}),
						},
						{
							Name:   "prefs",
							In:     "cookie",
							Schema: arraySchema(stringSchema()),
						},
					},
					Responses: openapi.Responses{
						"200": {
							Description: "OK",
							Content: map[string]*openapi.MediaType{
								"application/json": {Schema: &openapi.Schema{Ref: "#/components/schemas/ThingResponse"}},
							},
						},
					},
				},
			},
			"/things": &openapi.PathItem{
				Post: &openapi.Operation{
					OperationID: "createThing",
					RequestBody: &openapi.RequestBody{
						Required: false,
						Content: map[string]*openapi.MediaType{
							"application/json": {Schema: &openapi.Schema{Ref: "#/components/schemas/ThingCreate"}},
						},
					},
					Responses: openapi.Responses{
						"201": {
							Description: "Created",
							Content: map[string]*openapi.MediaType{
								"application/json": {Schema: &openapi.Schema{Ref: "#/components/schemas/ThingResponse"}},
							},
						},
					},
				},
			},
		},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "thingsapi",
		Module:  "example.com/sdk/thingsapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	clienttest.CompileGenerated(t, dir)
	writeThingsRoundTripTest(t, dir)
	clienttest.TestGenerated(t, dir)
}

func writeThingsRoundTripTest(t *testing.T, dir string) {
	t.Helper()
	const source = `package thingsapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	zhclient "go.zerohttp.dev/client/v2"
)

func ptr[T any](v T) *T { return &v }

func TestGeneratedParameters(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/things/a%2Fb":
			if calls.Add(1) == 1 {
				if got := r.URL.Query()["status"]; !slices.Equal(got, []string{"active", "pending"}) {
					t.Errorf("status = %v", got)
				}
				if got := r.Header.Get("X-Ids"); got != "1,2" {
					t.Errorf("X-Ids = %q, want 1,2", got)
				}
				var prefs []string
				for _, cookie := range r.Cookies() {
					if cookie.Name == "prefs" {
						prefs = append(prefs, cookie.Value)
					}
				}
				if !slices.Equal(prefs, []string{"a", "b"}) {
					t.Errorf("prefs = %v", prefs)
				}
			} else {
				if got := r.URL.Query().Get("status"); got != "" {
					t.Errorf("status without params = %q", got)
				}
				if got := r.Header.Get("X-Ids"); got != "" {
					t.Errorf("X-Ids without params = %q", got)
				}
				for _, cookie := range r.Cookies() {
					if cookie.Name == "prefs" {
						t.Errorf("unexpected prefs cookie %q", cookie.Value)
					}
				}
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(ThingResponse{ID: ptr("a/b")})
		case r.Method == http.MethodPost && r.URL.Path == "/things":
			body, _ := io.ReadAll(r.Body)
			if string(body) == "null" {
				t.Error("nil optional body was encoded as null")
			}
			if len(body) > 0 {
				var created ThingCreate
				if err := json.Unmarshal(body, &created); err != nil {
					t.Errorf("decode body: %v", err)
				}
				if created.Name == nil || *created.Name != "Grace" {
					t.Errorf("name = %v", created.Name)
				}
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(ThingResponse{ID: ptr("1"), Name: ptr("Grace")})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c, err := NewClient(zhclient.WithBaseURL(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	thing, err := c.GetThing(context.Background(), "a/b", &GetThingParams{
		Status: []string{"active", "pending"},
		XIds:   []int64{1, 2},
		Prefs:  []string{"a", "b"},
	})
	if err != nil {
		t.Fatalf("GetThing: %v", err)
	}
	if thing.ID == nil || *thing.ID != "a/b" {
		t.Fatalf("thing = %+v", thing)
	}
	if _, err := c.GetThing(context.Background(), "a/b", nil); err != nil {
		t.Fatalf("GetThing without params: %v", err)
	}
	if _, err := c.CreateThing(context.Background(), nil); err != nil {
		t.Fatalf("CreateThing without body: %v", err)
	}
	if _, err := c.CreateThing(context.Background(), &ThingCreate{Name: ptr("Grace")}); err != nil {
		t.Fatalf("CreateThing: %v", err)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "roundtrip_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestGenerateParameterValidation(t *testing.T) {
	tests := []struct {
		name  string
		path  string
		param *openapi.Parameter
		want  string
	}{
		{
			name:  "object cookie",
			path:  "/items",
			param: &openapi.Parameter{Name: "filter", In: "cookie", Schema: objectSchema()},
			want:  "object cookie parameters are not supported",
		},
		{
			name:  "array path",
			path:  "/items/{ids}",
			param: &openapi.Parameter{Name: "ids", In: "path", Schema: arraySchema(stringSchema())},
			want:  "array path parameters are not supported",
		},
		{
			name:  "style",
			path:  "/items",
			param: &openapi.Parameter{Name: "q", In: "query", Style: "deepObject", Schema: stringSchema()},
			want:  "style",
		},
		{
			name: "array explode",
			path: "/items",
			param: &openapi.Parameter{
				Name: "q", In: "query", Style: "spaceDelimited", Explode: new(true),
				Schema: arraySchema(stringSchema()),
			},
			want: "explode=false",
		},
		{
			name:  "allowReserved",
			path:  "/items",
			param: &openapi.Parameter{Name: "q", In: "header", AllowReserved: true, Schema: stringSchema()},
			want:  "only supported for query parameters",
		},
		{
			name:  "unconstrained",
			path:  "/items",
			param: &openapi.Parameter{Name: "q", In: "query", Schema: &openapi.Schema{}},
			want:  "unconstrained",
		},
		{
			name: "nested array",
			path: "/items",
			param: &openapi.Parameter{
				Name:   "q",
				In:     "query",
				Schema: arraySchema(arraySchema(stringSchema())),
			},
			want: "nested array",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := &openapi.Document{
				OpenAPI: "3.1.0",
				Info:    openapi.Info{Title: "Test API", Version: "1.0.0"},
				Paths: openapi.Paths{
					tt.path: &openapi.PathItem{
						Get: &openapi.Operation{
							OperationID: "getItem",
							Parameters:  []*openapi.Parameter{tt.param},
							Responses: openapi.Responses{
								"200": clienttest.JSONResponse(stringSchema()),
							},
						},
					},
				},
			}
			err := clientgen.Generate(doc, clientgen.Options{Out: t.TempDir(), Package: "api"})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("clientgen.Generate() = %v, want error containing %q", err, tt.want)
			}
		})
	}
}

func TestGenerateRejectsNullablePathParameter(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Test API", Version: "1.0.0"},
		Paths: openapi.Paths{
			"/items/{id}": &openapi.PathItem{
				Get: &openapi.Operation{
					OperationID: "getItem",
					Parameters: []*openapi.Parameter{
						{
							Name:   "id",
							In:     "path",
							Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString, openapi.TypeNull}},
						},
					},
					Responses: openapi.Responses{"200": clienttest.JSONResponse(stringSchema())},
				},
			},
		},
	}
	err := clientgen.Generate(doc, clientgen.Options{Out: t.TempDir(), Package: "api"})
	if err == nil || !strings.Contains(err.Error(), "nullable") {
		t.Fatalf("clientgen.Generate() = %v, want a nullable path parameter error", err)
	}
}

func TestGenerateNoDefaultServer(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(stringSchema()))
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Out: dir, Package: "api", Module: "example.com/sdk/api"}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "DefaultBaseURL") {
		t.Error("generated client has a default base URL without a server")
	}
	if !strings.Contains(string(data), "WithBaseURL option is required") {
		t.Error("generated client does not document the required base URL")
	}
	clienttest.CompileGenerated(t, dir)
}

func TestGenerateServerVariables(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(stringSchema()))
	doc.Servers = []openapi.Server{{
		URL: "https://{region}.example.com",
		Variables: map[string]*openapi.ServerVariable{
			"region": {Default: "eu"},
		},
	}}
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Out: dir, Package: "api", Module: "example.com/sdk/api"}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `DefaultBaseURL = "https://eu.example.com"`) {
		t.Errorf("generated client is missing the expanded default URL:\n%s", data)
	}
}

func TestGenerateUnresolvedServerVariable(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(stringSchema()))
	doc.Servers = []openapi.Server{{URL: "https://{region}.example.com"}}
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Out: dir, Package: "api", Module: "example.com/sdk/api"}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "DefaultBaseURL") {
		t.Error("generated client has a default base URL with an unresolved server variable")
	}
}

func TestGenerateOperationServerOverride(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(stringSchema()))
	doc.Servers = []openapi.Server{{URL: "https://api.example.com"}}
	doc.Paths["/items"].Get.Servers = []openapi.Server{{URL: "/v2"}}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Out: dir, Package: "api", Module: "example.com/sdk/api"}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `BaseURL: "https://api.example.com/v2"`) {
		t.Errorf("generated client is missing the operation base URL:\n%s", data)
	}
}

func TestGenerateCustomContentType(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(stringSchema()))
	doc.Paths["/items"] = &openapi.PathItem{
		Post: &openapi.Operation{
			OperationID: "patchItem",
			RequestBody: &openapi.RequestBody{
				Required: true,
				Content: map[string]*openapi.MediaType{
					"application/merge-patch+json": {
						Schema: &openapi.Schema{
							Type:       openapi.Type{openapi.TypeObject},
							Properties: map[string]*openapi.Schema{"name": stringSchema()},
						},
					},
				},
			},
			Responses: openapi.Responses{"204": {Description: "No Content"}},
		},
	}
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Out: dir, Package: "api", Module: "example.com/sdk/api"}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `ContentType: "application/merge-patch+json"`) {
		t.Error("generated client does not set the documented content type")
	}
	clienttest.CompileGenerated(t, dir)
}

func TestGenerateCustomAccept(t *testing.T) {
	doc := clienttest.TestDoc("getItem", &openapi.Response{
		Description: "OK",
		Content: map[string]*openapi.MediaType{
			"application/vnd.api+json": {Schema: objectSchema()},
		},
	})
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Out: dir, Package: "api", Module: "example.com/sdk/api"}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `Accept: "application/vnd.api+json"`) {
		t.Error("generated client does not set the documented accept type")
	}
	clienttest.CompileGenerated(t, dir)
}

func TestGenerateRejectsRuntimeMethodShadowing(t *testing.T) {
	doc := clienttest.TestDoc("refresh", clienttest.JSONResponse(stringSchema()))
	err := clientgen.Generate(doc, clientgen.Options{Out: t.TempDir(), Package: "api"})
	if err == nil || !strings.Contains(err.Error(), "shadows the embedded runtime Client method") {
		t.Fatalf("clientgen.Generate() = %v, want a shadowing error", err)
	}
}

func TestGenerateOptionalNullableJSONBody(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(stringSchema()))
	doc.Paths["/items"] = &openapi.PathItem{
		Post: &openapi.Operation{
			OperationID: "createItem",
			RequestBody: &openapi.RequestBody{
				Content: map[string]*openapi.MediaType{
					"application/json": {Schema: &openapi.Schema{
						Type: openapi.Type{openapi.TypeString, openapi.TypeNull},
					}},
				},
			},
			Responses: openapi.Responses{"204": {Description: "No Content"}},
		},
	}
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "api",
		Module:  "example.com/sdk/api",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	for _, want := range []string{"body zhclient.Optional[", "if body.IsSet()"} {
		if !strings.Contains(source, want) {
			t.Fatalf("generated client is missing %q:\n%s", want, source)
		}
	}
	clienttest.CompileGenerated(t, dir)
}

func TestGenerateRejectsClientMethodName(t *testing.T) {
	doc := clienttest.TestDoc("client", clienttest.JSONResponse(stringSchema()))
	err := clientgen.Generate(doc, clientgen.Options{Out: t.TempDir(), Package: "api"})
	if err == nil || !strings.Contains(err.Error(), "conflicts with the generated Client type") {
		t.Fatalf("clientgen.Generate() = %v, want a Client method name error", err)
	}
}

func TestGenerateScalarExplodeIgnored(t *testing.T) {
	doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(stringSchema()))
	doc.Paths["/items"].Get.Parameters = []*openapi.Parameter{
		{Name: "q", In: "query", Explode: new(false), Schema: stringSchema()},
	}
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Out: dir, Package: "api", Module: "example.com/sdk/api"}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	clienttest.CompileGenerated(t, dir)
}

func TestGenerateReservedPathArgumentNames(t *testing.T) {
	names := []string{"zhclient", "http", "url", "context", "json", "time", "req", "out", "path"}
	path := "/items"
	parameters := make([]*openapi.Parameter, 0, len(names))
	for _, name := range names {
		path += "/{" + name + "}"
		parameters = append(parameters, &openapi.Parameter{
			Name:     name,
			In:       "path",
			Required: true,
			Schema:   stringSchema(),
		})
	}
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Test API", Version: "1.0.0"},
		Paths: openapi.Paths{
			path: &openapi.PathItem{
				Get: &openapi.Operation{
					OperationID: "getItem",
					Parameters:  parameters,
					Responses:   openapi.Responses{"200": clienttest.JSONResponse(stringSchema())},
				},
			},
		},
	}
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Out: dir, Package: "api", Module: "example.com/sdk/api"}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	clienttest.CompileGenerated(t, dir)
}

func TestGenerateRecursiveSchema(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Tree API", Version: "1.0.0"},
		Components: openapi.Components{
			Schemas: map[string]*openapi.Schema{
				"Node": {
					Type: openapi.Type{openapi.TypeObject},
					Properties: map[string]*openapi.Schema{
						"name":  stringSchema(),
						"child": {Ref: "#/components/schemas/Node"},
					},
				},
			},
		},
		Paths: openapi.Paths{
			"/node": &openapi.PathItem{
				Get: &openapi.Operation{
					OperationID: "getNode",
					Responses: openapi.Responses{
						"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/Node"}),
					},
				},
			},
		},
	}
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Out: dir, Package: "nodeapi", Module: "example.com/sdk/nodeapi"}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "models.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "Child *Node") {
		t.Errorf("recursive field is not a pointer:\n%s", data)
	}
	clienttest.CompileGenerated(t, dir)
}

func TestGenerateMutualRecursion(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Graph API", Version: "1.0.0"},
		Components: openapi.Components{
			Schemas: map[string]*openapi.Schema{
				"A": {
					Type: openapi.Type{openapi.TypeObject},
					Properties: map[string]*openapi.Schema{
						"b": {Ref: "#/components/schemas/B"},
					},
				},
				"B": {
					Type: openapi.Type{openapi.TypeObject},
					Properties: map[string]*openapi.Schema{
						"a": {Ref: "#/components/schemas/A"},
					},
				},
			},
		},
		Paths: openapi.Paths{
			"/a": &openapi.PathItem{
				Get: &openapi.Operation{
					OperationID: "getA",
					Responses: openapi.Responses{
						"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/A"}),
					},
				},
			},
		},
	}
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Out: dir, Package: "graphapi", Module: "example.com/sdk/graphapi"}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	clienttest.CompileGenerated(t, dir)
}

func TestGeneratePackageNames(t *testing.T) {
	for _, name := range []string{"api", "client", "zhclient"} {
		t.Run(name, func(t *testing.T) {
			doc := clienttest.TestDoc("getItem", clienttest.JSONResponse(stringSchema()))
			dir := t.TempDir()
			if err := clientgen.Generate(doc, clientgen.Options{
				Out:     dir,
				Package: name,
				Module:  "example.com/sdk/" + name,
			}); err != nil {
				t.Fatalf("clientgen.Generate() error = %v", err)
			}
			clienttest.CompileGenerated(t, dir)
		})
	}
}
