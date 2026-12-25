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

func allOfDocument() *openapi.Document {
	base := &openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"id"},
		Properties: map[string]*openapi.Schema{
			"id":   {Type: openapi.Type{openapi.TypeString}},
			"name": {Type: openapi.Type{openapi.TypeString}},
		},
	}
	audited := &openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"createdAt"},
		Properties: map[string]*openapi.Schema{
			"createdAt": {Type: openapi.Type{openapi.TypeString}, Format: "date-time"},
		},
	}
	user := &openapi.Schema{
		AllOf: []*openapi.Schema{
			{Ref: "#/components/schemas/Base"},
			{Ref: "#/components/schemas/Audited"},
			{
				Type:     openapi.Type{openapi.TypeObject},
				Required: []string{"role"},
				Properties: map[string]*openapi.Schema{
					"role": {Type: openapi.Type{openapi.TypeString}},
				},
			},
		},
	}
	return &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "AllOf API", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"Base":    base,
			"Audited": audited,
			"User":    user,
		}},
		Paths: openapi.Paths{
			"/user": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getUser",
				Responses: openapi.Responses{
					"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/User"}),
				},
			}},
		},
	}
}

func TestGenerateAllOf(t *testing.T) {
	dir := t.TempDir()
	if err := clientgen.Generate(allOfDocument(), clientgen.Options{
		Out:     dir,
		Package: "allofapi",
		Module:  "example.com/sdk/allofapi",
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
		"type User struct",
		"ID string",
		"Name *string",
		"CreatedAt time.Time",
		"Role string",
	} {
		if !strings.Contains(normalized, want) {
			t.Errorf("models are missing %q:\n%s", want, models)
		}
	}

	clienttest.CompileGenerated(t, dir)
}

func TestGenerateAllOfMergesDuplicateProperties(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "AllOf API", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"Base": {
				Type: openapi.Type{openapi.TypeObject},
				Properties: map[string]*openapi.Schema{
					"name": {Type: openapi.Type{openapi.TypeString}, MaxLength: new(50)},
				},
			},
			"User": {
				AllOf: []*openapi.Schema{
					{Ref: "#/components/schemas/Base"},
					{
						Type: openapi.Type{openapi.TypeObject},
						Properties: map[string]*openapi.Schema{
							"name": {Type: openapi.Type{openapi.TypeString}, MinLength: new(2)},
						},
					},
				},
			},
		}},
		Paths: openapi.Paths{
			"/user": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getUser",
				Responses: openapi.Responses{
					"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/User"}),
				},
			}},
		},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "allofapi",
		Module:  "example.com/sdk/allofapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	clienttest.CompileGenerated(t, dir)
}

func TestGenerateAllOfConflicts(t *testing.T) {
	tests := []struct {
		name string
		doc  *openapi.Document
		want string
	}{
		{
			name: "property type",
			doc: allOfErrorDocument(&openapi.Schema{
				AllOf: []*openapi.Schema{
					{
						Type: openapi.Type{openapi.TypeObject},
						Properties: map[string]*openapi.Schema{
							"id": {Type: openapi.Type{openapi.TypeString}},
						},
					},
					{
						Type: openapi.Type{openapi.TypeObject},
						Properties: map[string]*openapi.Schema{
							"id": {Type: openapi.Type{openapi.TypeInteger}},
						},
					},
				},
			}),
			want: "disagree on type",
		},
		{
			name: "required type",
			doc: allOfErrorDocument(&openapi.Schema{
				AllOf: []*openapi.Schema{
					{Type: openapi.Type{openapi.TypeString}},
					{Type: openapi.Type{openapi.TypeInteger}},
				},
			}),
			want: "disagree on type",
		},
		{
			name: "reference cycle",
			doc: func() *openapi.Document {
				doc := allOfErrorDocument(&openapi.Schema{
					AllOf: []*openapi.Schema{{Ref: "#/components/schemas/Bad"}},
				})
				doc.Components.Schemas["Other"] = &openapi.Schema{
					AllOf: []*openapi.Schema{{Ref: "#/components/schemas/Bad"}},
				}
				return doc
			}(),
			want: "cycle",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := clientgen.Generate(tt.doc, clientgen.Options{
				Out:     t.TempDir(),
				Package: "allofapi",
				Module:  "example.com/sdk/allofapi",
			})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("clientgen.Generate() = %v, want %q", err, tt.want)
			}
		})
	}
}

func allOfErrorDocument(schema *openapi.Schema) *openapi.Document {
	return &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "AllOf API", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"Bad": schema,
		}},
		Paths: openapi.Paths{
			"/bad": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getBad",
				Responses: openapi.Responses{
					"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/Bad"}),
				},
			}},
		},
	}
}
