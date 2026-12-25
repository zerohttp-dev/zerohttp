package golang_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/clienttest"
)

func enumDocument() *openapi.Document {
	status := &openapi.Schema{
		Type: openapi.Type{openapi.TypeString},
		Enum: []any{"active", "inactive"},
	}
	user := &openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"status"},
		Properties: map[string]*openapi.Schema{
			"status": {Ref: "#/components/schemas/Status"},
			"role": {
				Type: openapi.Type{openapi.TypeString},
				Enum: []any{"admin", "user"},
			},
			"level": {
				Type:   openapi.Type{openapi.TypeInteger},
				Format: "int32",
				Enum:   []any{float64(1), float64(2)},
			},
			"enabled": {
				Type: openapi.Type{openapi.TypeBoolean},
				Enum: []any{true, false},
			},
			"ratio": {
				Type: openapi.Type{openapi.TypeNumber},
				Enum: []any{1.5, 2.5},
			},
			"when": {
				Type:   openapi.Type{openapi.TypeString},
				Format: "date-time",
				Enum:   []any{"2026-01-01T00:00:00Z", "2026-06-01T00:00:00Z"},
			},
			"kind": {
				Type: openapi.Type{openapi.TypeString},
				Enum: []any{"a-b", "a_b", ""},
			},
		},
	}
	return &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Enum API", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"Status": status,
			"User":   user,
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

func TestGenerateEnums(t *testing.T) {
	dir := t.TempDir()
	if err := clientgen.Generate(enumDocument(), clientgen.Options{
		Out:     dir,
		Package: "enumapi",
		Module:  "example.com/sdk/enumapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "models.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	models := string(data)
	for _, want := range []string{
		"type Status string",
		"StatusActive",
		"StatusInactive",
		"type UserRole string",
		"UserRoleAdmin",
		"type UserLevel int32",
		"UserLevelN1",
		"type UserEnabled bool",
		"UserEnabledTrue",
		"type UserRatio float64",
		"UserRatioN1_5",
		"type UserWhen string",
		"type UserKind string",
		"UserKindAB",
		"UserKindAB2",
		"UserKindEmpty",
	} {
		if !strings.Contains(models, want) {
			t.Errorf("models are missing %q:\n%s", want, models)
		}
	}

	const source = `package enumapi

import (
	"encoding/json"
	"testing"
)

func TestEnums(t *testing.T) {
	input := []byte("{\"status\":\"active\",\"role\":\"admin\",\"level\":2,\"enabled\":true,\"ratio\":1.5,\"when\":\"2026-01-01T00:00:00Z\",\"kind\":\"a_b\"}")
	var user User
	if err := json.Unmarshal(input, &user); err != nil {
		t.Fatal(err)
	}
	if user.Status != StatusActive {
		t.Errorf("status = %q", user.Status)
	}
	if user.Role == nil || *user.Role != UserRoleAdmin {
		t.Errorf("role = %v", user.Role)
	}
	if user.Level == nil || *user.Level != UserLevelN2 {
		t.Errorf("level = %v", user.Level)
	}
	if user.Enabled == nil || *user.Enabled != UserEnabledTrue {
		t.Errorf("enabled = %v", user.Enabled)
	}
	if user.Ratio == nil || *user.Ratio != UserRatioN1_5 {
		t.Errorf("ratio = %v", user.Ratio)
	}
	if user.When == nil || string(*user.When) != "2026-01-01T00:00:00Z" {
		t.Errorf("when = %v", user.When)
	}
	if user.Kind == nil || *user.Kind != UserKindAB2 {
		t.Errorf("kind = %v", user.Kind)
	}

	data, err := json.Marshal(User{Status: StatusInactive})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(data), "{\"status\":\"inactive\"}"; got != want {
		t.Fatalf("Marshal() = %s, want %s", got, want)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "enum_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}

	clienttest.CompileGenerated(t, dir)
	clienttest.TestGenerated(t, dir)
}

func TestGenerateEnumParameters(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Enum Params", Version: "1.0.0"},
		Paths: openapi.Paths{
			"/items/{status}": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getItem",
				Parameters: []*openapi.Parameter{
					{
						Name:     "status",
						In:       "path",
						Required: true,
						Schema: &openapi.Schema{
							Type: openapi.Type{openapi.TypeString},
							Enum: []any{"active", "inactive"},
						},
					},
					{
						Name: "sort",
						In:   "query",
						Schema: &openapi.Schema{
							Type: openapi.Type{openapi.TypeString},
							Enum: []any{"asc", "desc"},
						},
					},
				},
				Responses: openapi.Responses{"204": {Description: "No Content"}},
			}},
		},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "enumparams",
		Module:  "example.com/sdk/enumparams",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "models.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	models := string(data)
	for _, want := range []string{
		"type GetItemStatusPath string",
		"GetItemStatusPathActive",
		"type GetItemParamsSort string",
		"GetItemParamsSortAsc",
	} {
		if !strings.Contains(models, want) {
			t.Errorf("models are missing %q:\n%s", want, models)
		}
	}
	clienttest.CompileGenerated(t, dir)
}

func TestGenerateLargeIntegerEnum(t *testing.T) {
	const spec = `{
		"openapi": "3.1.0",
		"info": {"title": "Big Enums", "version": "1.0.0"},
		"components": {"schemas": {
			"Big": {"type": "integer", "enum": [9223372036854775807, 9007199254740993]}
		}},
		"paths": {"/big": {"get": {
			"operationId": "getBig",
			"responses": {"200": {"description": "OK", "content": {"application/json": {
				"schema": {"$ref": "#/components/schemas/Big"}
			}}}}
		}}}
	}`

	var doc openapi.Document
	if err := json.Unmarshal([]byte(spec), &doc); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}

	dir := t.TempDir()
	if err := clientgen.Generate(&doc, clientgen.Options{
		Out:     dir,
		Package: "bigenum",
		Module:  "example.com/sdk/bigenum",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "models.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	models := string(data)
	for _, want := range []string{
		"BigN9223372036854775807",
		"BigN9007199254740993",
	} {
		if !strings.Contains(models, want) {
			t.Errorf("models are missing %q:\n%s", want, models)
		}
	}
	clienttest.CompileGenerated(t, dir)
}

func TestGenerateEnumNameReservation(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Enum Names", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"User": {
				Type: openapi.Type{openapi.TypeObject},
				Properties: map[string]*openapi.Schema{
					"role": {Type: openapi.Type{openapi.TypeString}, Enum: []any{"admin"}},
				},
			},
			"UserRole": {
				Type: openapi.Type{openapi.TypeObject},
				Properties: map[string]*openapi.Schema{
					"name": {Type: openapi.Type{openapi.TypeString}},
				},
			},
			"GetItem": {
				Type: openapi.Type{openapi.TypeString},
				Enum: []any{"params", "other"},
			},
			"Status": {
				Type: openapi.Type{openapi.TypeString},
				Enum: []any{"active"},
			},
			"StatusActive": {
				Type: openapi.Type{openapi.TypeObject},
				Properties: map[string]*openapi.Schema{
					"value": {Type: openapi.Type{openapi.TypeString}},
				},
			},
		}},
		Paths: openapi.Paths{
			"/users": {Get: &openapi.Operation{
				OperationID: "getUser",
				Responses:   openapi.Responses{"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/User"})},
			}},
			"/user-role": {Get: &openapi.Operation{
				OperationID: "getUserRole",
				Responses:   openapi.Responses{"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/UserRole"})},
			}},
			"/items": {Get: &openapi.Operation{
				OperationID: "getItem",
				Parameters: []*openapi.Parameter{{
					Name:   "q",
					In:     "query",
					Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
				}},
				Responses: openapi.Responses{"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/GetItem"})},
			}},
			"/status": {Get: &openapi.Operation{
				OperationID: "getStatus",
				Responses:   openapi.Responses{"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/Status"})},
			}},
			"/status-active": {Get: &openapi.Operation{
				OperationID: "getStatusActive",
				Responses:   openapi.Responses{"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/StatusActive"})},
			}},
		},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "enumnames",
		Module:  "example.com/sdk/enumnames",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	modelsData, err := os.ReadFile(filepath.Join(dir, "models.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	models := string(modelsData)
	for _, want := range []string{
		"type UserRole struct",
		"type UserRole2 string",
		"UserRole2Admin",
		"type StatusActive struct",
		"type Status string",
		"StatusActive2",
		"GetItemParams2",
	} {
		if !strings.Contains(models, want) {
			t.Errorf("models are missing %q:\n%s", want, models)
		}
	}

	paramsData, err := os.ReadFile(filepath.Join(dir, "params.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(paramsData), "type GetItemParams struct") {
		t.Errorf("params are missing GetItemParams:\n%s", paramsData)
	}

	clienttest.CompileGenerated(t, dir)
}
