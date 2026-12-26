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

func TestGenerateModelFieldMethodCollisions(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Collisions", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"Envelope": {
				Type:     openapi.Type{openapi.TypeObject},
				Required: []string{"marshalJSON", "unmarshalJSON"},
				Properties: map[string]*openapi.Schema{
					"marshalJSON":   clienttest.StringSchema(),
					"unmarshalJSON": clienttest.StringSchema(),
				},
				AdditionalProperties: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
			},
		}},
		Paths: openapi.Paths{"/envelope": {Get: &openapi.Operation{
			OperationID: "getEnvelope",
			Responses: openapi.Responses{
				"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/Envelope"}),
			},
		}}},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "collisions",
		Module:  "example.com/sdk/collisions",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "models.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	models := string(data)
	normalized := strings.Join(strings.Fields(models), " ")
	for _, want := range []string{
		"MarshalJSONField string `json:\"marshalJSON\"`",
		"UnmarshalJSONField string `json:\"unmarshalJSON\"`",
		"func (m Envelope) MarshalJSON()",
		"func (m *Envelope) UnmarshalJSON(data []byte) error",
	} {
		if !strings.Contains(normalized, want) {
			t.Errorf("models are missing %q:\n%s", want, models)
		}
	}

	clienttest.CompileGenerated(t, dir)
}

func TestGenerateByteParametersAndMultipart(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Bytes", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"Digest": {Type: openapi.Type{openapi.TypeString}, Format: "byte"},
		}},
		Paths: openapi.Paths{
			"/upload": {Post: &openapi.Operation{
				OperationID: "upload",
				RequestBody: &openapi.RequestBody{
					Required: true,
					Content: map[string]*openapi.MediaType{
						"multipart/form-data": {Schema: &openapi.Schema{
							Type: openapi.Type{openapi.TypeObject},
							Properties: map[string]*openapi.Schema{
								"digest": {Ref: "#/components/schemas/Digest"},
								"file":   {Type: openapi.Type{openapi.TypeString}, Format: "binary"},
							},
						}},
					},
				},
				Responses: openapi.Responses{"204": {Description: "No Content"}},
			}},
			"/items": {Get: &openapi.Operation{
				OperationID: "listItems",
				Parameters: []*openapi.Parameter{
					{Name: "queryData", In: "query", Schema: &openapi.Schema{
						Type: openapi.Type{openapi.TypeString}, Format: "byte",
					}},
					{Name: "X-Data", In: "header", Schema: &openapi.Schema{
						Type: openapi.Type{openapi.TypeString}, Format: "byte",
					}},
					{Name: "cookieData", In: "cookie", Schema: &openapi.Schema{
						Type: openapi.Type{openapi.TypeString}, Format: "byte",
					}},
					{Name: "filter", In: "query", Style: "deepObject", Explode: new(true), Schema: &openapi.Schema{
						Type: openapi.Type{openapi.TypeObject},
						Properties: map[string]*openapi.Schema{
							"digest": {Type: openapi.Type{openapi.TypeString}, Format: "byte"},
						},
					}},
				},
				Responses: openapi.Responses{"204": {Description: "No Content"}},
			}},
		},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "bytesapi",
		Module:  "example.com/sdk/bytesapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	client := string(data)
	normalized := strings.Join(strings.Fields(client), " ")
	for _, want := range []string{
		`zhclient.FormEncoding{Name: "digest", Separator: "", Base64: true}`,
		"if params.QueryData != nil {",
		"if params.XData != nil {",
		"if params.CookieData != nil {",
	} {
		if !strings.Contains(normalized, want) {
			t.Errorf("client.gen.go is missing %q:\n%s", want, client)
		}
	}
	if strings.Contains(client, `Name: "file"`) {
		t.Errorf("binary member should not use a base64 form encoding:\n%s", client)
	}

	clienttest.CompileGenerated(t, dir)
}

func TestGenerateResponseHeaderMethodCollision(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Headers", Version: "1.0.0"},
		Paths: openapi.Paths{"/items": {Get: &openapi.Operation{
			OperationID: "getItem",
			Responses: openapi.Responses{"200": {
				Description: "OK",
				Headers: map[string]*openapi.Header{
					"Decode-Response": {Schema: clienttest.StringSchema()},
				},
				Content: map[string]*openapi.MediaType{
					"application/json": {Schema: clienttest.StringSchema()},
				},
			}},
		}}},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "headers",
		Module:  "example.com/sdk/headers",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "models.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	results := string(data)
	normalized := strings.Join(strings.Fields(results), " ")
	if !strings.Contains(normalized, "DecodeResponse2 string") {
		t.Errorf("results are missing the renamed header field:\n%s", results)
	}
	if !strings.Contains(normalized, "func (r *GetItemResult) DecodeResponse(") {
		t.Errorf("results are missing DecodeResponse:\n%s", results)
	}

	clienttest.CompileGenerated(t, dir)
}
