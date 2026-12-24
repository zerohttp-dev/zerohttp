package clientgen

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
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
					"200": jsonResponse(&openapi.Schema{Ref: "#/components/schemas/User"}),
				},
			}},
		},
	}
}

func TestGenerateEnums(t *testing.T) {
	dir := t.TempDir()
	if err := Generate(enumDocument(), Options{
		Out:     dir,
		Package: "enumapi",
		Module:  "example.com/sdk/enumapi",
	}); err != nil {
		t.Fatalf("Generate() error = %v", err)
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

	compileGenerated(t, dir)
	testGenerated(t, dir)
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
	if err := Generate(doc, Options{
		Out:     dir,
		Package: "enumparams",
		Module:  "example.com/sdk/enumparams",
	}); err != nil {
		t.Fatalf("Generate() error = %v", err)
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
	compileGenerated(t, dir)
}

func TestTypeBuilderEnumErrors(t *testing.T) {
	tests := []struct {
		name   string
		schema *openapi.Schema
		want   string
	}{
		{
			name:   "duplicate",
			schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Enum: []any{"a", "a"}},
			want:   "duplicate",
		},
		{
			name:   "mixed string",
			schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Enum: []any{"a", 1}},
			want:   "string enum value",
		},
		{
			name:   "fractional integer",
			schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}, Enum: []any{1.5}},
			want:   "not an integer",
		},
		{
			name: "int32 overflow",
			schema: &openapi.Schema{
				Type:   openapi.Type{openapi.TypeInteger},
				Format: "int32",
				Enum:   []any{float64(math.MaxInt32) + 1},
			},
			want: "does not fit",
		},
		{
			name: "float32 overflow",
			schema: &openapi.Schema{
				Type:   openapi.Type{openapi.TypeNumber},
				Format: "float",
				Enum:   []any{1e39},
			},
			want: "does not fit in float32",
		},
		{
			name:   "object",
			schema: &openapi.Schema{Type: openapi.Type{openapi.TypeObject}, Enum: []any{"a"}},
			want:   "enums on \"object\"",
		},
		{
			name:   "array",
			schema: &openapi.Schema{Type: openapi.Type{openapi.TypeArray}, Enum: []any{"a"}},
			want:   "enums on \"array\"",
		},
		{
			name:   "wrong boolean",
			schema: &openapi.Schema{Type: openapi.Type{openapi.TypeBoolean}, Enum: []any{"true"}},
			want:   "boolean enum value true has type string",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newTypeBuilder(map[string]*openapi.Schema{"Bad": tt.schema}, false)
			_, err := b.ensureNamed("Bad", "ptr")
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ensureNamed() = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestTypeBuilderEnumWithoutType(t *testing.T) {
	schema := &openapi.Schema{Enum: []any{"a"}}

	b := newTypeBuilder(map[string]*openapi.Schema{"Bad": schema}, false)
	if _, err := b.ensureNamed("Bad", "ptr"); err == nil || !strings.Contains(err.Error(), "no type") {
		t.Fatalf("ensureNamed() = %v, want an enum type error", err)
	}

	b = newTypeBuilder(map[string]*openapi.Schema{"Any": schema}, true)
	name, err := b.ensureNamed("Any", "ptr")
	if err != nil {
		t.Fatalf("ensureNamed() error = %v", err)
	}
	if def := b.types[name]; def == nil || def.Underlying != "json.RawMessage" {
		t.Fatalf("allow-any enum type = %+v, want json.RawMessage", def)
	}

	got, err := newTypeBuilder(nil, true).goType(schema, "Hint", "ptr")
	if err != nil || got != "json.RawMessage" {
		t.Fatalf("goType() = %q, %v, want json.RawMessage", got, err)
	}
}

func TestEnumPrimitiveType(t *testing.T) {
	tests := []struct {
		name    string
		schema  *openapi.Schema
		want    string
		wantErr bool
	}{
		{name: "string", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}, want: "string"},
		{name: "int32", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}, Format: "int32"}, want: "int32"},
		{name: "int64", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}, want: "int64"},
		{name: "float32", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeNumber}, Format: "float"}, want: "float32"},
		{name: "float64", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeNumber}}, want: "float64"},
		{name: "bool", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeBoolean}}, want: "bool"},
		{name: "object", schema: &openapi.Schema{Type: openapi.Type{openapi.TypeObject}}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := enumPrimitiveType(tt.schema, "ptr")
			if tt.wantErr {
				if err == nil {
					t.Fatalf("enumPrimitiveType() = %q, want an error", got)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("enumPrimitiveType() = %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}

func TestEnumInt(t *testing.T) {
	tests := []struct {
		name    string
		value   any
		want    int64
		wantErr bool
	}{
		{name: "int", value: int(1), want: 1},
		{name: "int8", value: int8(-2), want: -2},
		{name: "int16", value: int16(3), want: 3},
		{name: "int32", value: int32(4), want: 4},
		{name: "int64", value: int64(5), want: 5},
		{name: "uint", value: uint(6), want: 6},
		{name: "uint8", value: uint8(7), want: 7},
		{name: "uint16", value: uint16(8), want: 8},
		{name: "uint32", value: uint32(9), want: 9},
		{name: "uint64", value: uint64(10), want: 10},
		{name: "uintptr", value: uintptr(11), want: 11},
		{name: "float32", value: float32(12), want: 12},
		{name: "float64", value: float64(13), want: 13},
		{name: "fractional", value: 1.5, wantErr: true},
		{name: "uint64 overflow", value: uint64(math.MaxInt64) + 1, wantErr: true},
		{name: "string", value: "1", wantErr: true},
		{name: "nil", value: nil, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := enumInt(tt.value)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("enumInt(%v) = %d, want an error", tt.value, got)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("enumInt(%v) = %d, %v, want %d", tt.value, got, err, tt.want)
			}
		})
	}
}

func TestEnumFloat(t *testing.T) {
	tests := []struct {
		name    string
		value   any
		want    float64
		wantErr bool
	}{
		{name: "float32", value: float32(1.5), want: 1.5},
		{name: "float64", value: 2.5, want: 2.5},
		{name: "int", value: int(3), want: 3},
		{name: "int64", value: int64(4), want: 4},
		{name: "uint", value: uint(5), want: 5},
		{name: "uint64", value: uint64(6), want: 6},
		{name: "bool", value: true, wantErr: true},
		{name: "string", value: "1.5", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := enumFloat(tt.value)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("enumFloat(%v) = %v, want an error", tt.value, got)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("enumFloat(%v) = %v, %v, want %v", tt.value, got, err, tt.want)
			}
		})
	}
}

func TestEnumLiteralErrors(t *testing.T) {
	if _, _, err := enumLiteral("float64", true); err == nil {
		t.Fatal("enumLiteral() accepted a non-number float value")
	}
	if _, _, err := enumLiteral("unsupported", "x"); err == nil {
		t.Fatal("enumLiteral() accepted an unsupported underlying type")
	}
}

func TestGoTypeEnumUnsupportedKinds(t *testing.T) {
	for _, schema := range []*openapi.Schema{
		{Type: openapi.Type{openapi.TypeObject}, Enum: []any{"a"}},
		{Type: openapi.Type{openapi.TypeArray}, Enum: []any{"a"}},
	} {
		_, err := newTypeBuilder(nil, false).goType(schema, "Hint", "ptr")
		if err == nil || !strings.Contains(err.Error(), "enums on") {
			t.Fatalf("goType() = %v, want an enum kind error", err)
		}
	}
}

func TestTypeBuilderNullableEnum(t *testing.T) {
	b := newTypeBuilder(nil, false)
	got, err := b.goType(&openapi.Schema{
		AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeString}, Enum: []any{"a", "b"}},
			{Type: openapi.Type{openapi.TypeNull}},
		},
	}, "Status", "ptr")
	if err != nil {
		t.Fatalf("goType() error = %v", err)
	}
	if got != "*Status" {
		t.Fatalf("goType() = %q, want *Status", got)
	}
	if def := b.types["Status"]; def == nil || len(def.Enum) != 2 {
		t.Fatalf("enum type = %+v", b.types["Status"])
	}
}

func TestTypeBuilderNullableEnumNullMember(t *testing.T) {
	b := newTypeBuilder(nil, false)
	got, err := b.goType(&openapi.Schema{
		Type: openapi.Type{openapi.TypeString, openapi.TypeNull},
		Enum: []any{"active", nil, "inactive"},
	}, "Status", "ptr")
	if err != nil {
		t.Fatalf("goType() error = %v", err)
	}
	if got != "*Status" {
		t.Fatalf("goType() = %q, want *Status", got)
	}
	def := b.types["Status"]
	if def == nil || len(def.Enum) != 2 {
		t.Fatalf("enum type = %+v, want two constants", def)
	}
	if def.Enum[0].Name != "StatusActive" || def.Enum[1].Name != "StatusInactive" {
		t.Fatalf("enum constants = %v", def.Enum)
	}
}

func TestTypeBuilderWrapperEnum(t *testing.T) {
	for _, branches := range [][]*openapi.Schema{
		{
			{Type: openapi.Type{openapi.TypeString}},
			{Type: openapi.Type{openapi.TypeNull}},
		},
		{
			{Type: openapi.Type{openapi.TypeNull}},
			{Type: openapi.Type{openapi.TypeString}},
		},
	} {
		b := newTypeBuilder(nil, false)
		got, err := b.goType(&openapi.Schema{
			AnyOf: branches,
			Enum:  []any{"a", "b"},
		}, "Choice", "ptr")
		if err != nil {
			t.Fatalf("goType() error = %v", err)
		}
		if got != "*Choice" {
			t.Fatalf("goType() = %q, want *Choice", got)
		}
		if def := b.types["Choice"]; def == nil || len(def.Enum) != 2 {
			t.Fatalf("enum type = %+v, want two constants", def)
		}
	}
}

func TestTypeBuilderWrapperEnumConflict(t *testing.T) {
	_, err := newTypeBuilder(nil, false).goType(&openapi.Schema{
		AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeString}, Enum: []any{"a"}},
			{Type: openapi.Type{openapi.TypeNull}},
		},
		Enum: []any{"b"},
	}, "Choice", "ptr")
	if err == nil || !strings.Contains(err.Error(), "both a nullable wrapper and its branch") {
		t.Fatalf("goType() = %v, want a conflicting enum error", err)
	}
}

func TestTypeBuilderEnumNextToRef(t *testing.T) {
	_, err := newTypeBuilder(nil, false).goType(&openapi.Schema{
		Ref:  "#/components/schemas/Status",
		Enum: []any{"a"},
	}, "Status", "ptr")
	if err == nil || !strings.Contains(err.Error(), "next to $ref") {
		t.Fatalf("goType() = %v, want an enum next to $ref error", err)
	}

	b := newTypeBuilder(map[string]*openapi.Schema{
		"Alias": {Ref: "#/components/schemas/Status", Enum: []any{"a"}},
	}, false)
	if _, err := b.ensureNamed("Alias", "ptr"); err == nil || !strings.Contains(err.Error(), "next to $ref") {
		t.Fatalf("ensureNamed() = %v, want an enum next to $ref error", err)
	}
}

func TestEnumLiteralNamedValues(t *testing.T) {
	type namedString string
	type namedBool bool

	suffix, literal, err := enumLiteral("string", namedString("active"))
	if err != nil || suffix != "Active" || literal != `"active"` {
		t.Fatalf("enumLiteral(namedString) = %q, %q, %v", suffix, literal, err)
	}

	suffix, literal, err = enumLiteral("bool", namedBool(true))
	if err != nil || suffix != "True" || literal != "true" {
		t.Fatalf("enumLiteral(namedBool) = %q, %q, %v", suffix, literal, err)
	}

	_, _, err = enumLiteral("string", json.Number("1"))
	if err == nil || !strings.Contains(err.Error(), "has type json.Number") {
		t.Fatalf("enumLiteral(json.Number) = %v, want a string enum error", err)
	}

	_, _, err = enumLiteral("bool", "true")
	if err == nil || !strings.Contains(err.Error(), "boolean enum value true has type string") {
		t.Fatalf("enumLiteral(string) = %v, want the offending value in the error", err)
	}
}

func TestEnumLiteralFloatRange(t *testing.T) {
	tests := []struct {
		name       string
		underlying string
		value      any
		want       string
	}{
		{name: "float32 overflow", underlying: "float32", value: 1e39, want: "does not fit in float32"},
		{name: "float32 negative overflow", underlying: "float32", value: -1e39, want: "does not fit in float32"},
		{name: "nan", underlying: "float64", value: math.NaN(), want: "not a finite number"},
		{name: "positive infinity", underlying: "float64", value: math.Inf(1), want: "not a finite number"},
		{name: "negative infinity", underlying: "float64", value: math.Inf(-1), want: "not a finite number"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := enumLiteral(tt.underlying, tt.value)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("enumLiteral(%s, %v) = %v, want %q", tt.underlying, tt.value, err, tt.want)
			}
		})
	}

	if _, literal, err := enumLiteral("float32", float64(math.MaxFloat32)); err != nil {
		t.Fatalf("enumLiteral(MaxFloat32) error = %v", err)
	} else if literal != "3.4028235e+38" {
		t.Fatalf("enumLiteral(MaxFloat32) = %q", literal)
	}
}

func TestEnumIntExactAndRange(t *testing.T) {
	tests := []struct {
		name    string
		value   any
		want    int64
		wantErr string
	}{
		{name: "json max int64", value: json.Number("9223372036854775807"), want: math.MaxInt64},
		{name: "json above int64", value: json.Number("9223372036854775808"), wantErr: "out of int64 range"},
		{name: "json exact above float53", value: json.Number("9007199254740993"), want: 9007199254740993},
		{name: "json integral decimal", value: json.Number("2.0"), want: 2},
		{name: "json exponent", value: json.Number("1e3"), want: 1000},
		{name: "json fractional", value: json.Number("1.5"), wantErr: "not an integer"},
		{name: "json invalid", value: json.Number("nope"), wantErr: "has type json.Number"},
		{name: "float64 first past int64", value: float64(1 << 63), wantErr: "out of int64 range"},
		{name: "float64 min int64", value: float64(-1 << 63), want: math.MinInt64},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := enumInt(tt.value)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("enumInt(%v) = %d, %v, want %q", tt.value, got, err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("enumInt(%v) = %d, %v, want %d", tt.value, got, err, tt.want)
			}
		})
	}

	if got, err := enumFloat(json.Number("1.5")); err != nil || got != 1.5 {
		t.Fatalf("enumFloat(json.Number) = %v, %v, want 1.5", got, err)
	}
	if _, err := enumFloat(json.Number("nope")); err == nil {
		t.Fatal("enumFloat() accepted an invalid json.Number")
	}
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
	if err := Generate(&doc, Options{
		Out:     dir,
		Package: "bigenum",
		Module:  "example.com/sdk/bigenum",
	}); err != nil {
		t.Fatalf("Generate() error = %v", err)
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
	compileGenerated(t, dir)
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
				Responses:   openapi.Responses{"200": jsonResponse(&openapi.Schema{Ref: "#/components/schemas/User"})},
			}},
			"/user-role": {Get: &openapi.Operation{
				OperationID: "getUserRole",
				Responses:   openapi.Responses{"200": jsonResponse(&openapi.Schema{Ref: "#/components/schemas/UserRole"})},
			}},
			"/items": {Get: &openapi.Operation{
				OperationID: "getItem",
				Parameters: []*openapi.Parameter{{
					Name:   "q",
					In:     "query",
					Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
				}},
				Responses: openapi.Responses{"200": jsonResponse(&openapi.Schema{Ref: "#/components/schemas/GetItem"})},
			}},
			"/status": {Get: &openapi.Operation{
				OperationID: "getStatus",
				Responses:   openapi.Responses{"200": jsonResponse(&openapi.Schema{Ref: "#/components/schemas/Status"})},
			}},
			"/status-active": {Get: &openapi.Operation{
				OperationID: "getStatusActive",
				Responses:   openapi.Responses{"200": jsonResponse(&openapi.Schema{Ref: "#/components/schemas/StatusActive"})},
			}},
		},
	}

	dir := t.TempDir()
	if err := Generate(doc, Options{
		Out:     dir,
		Package: "enumnames",
		Module:  "example.com/sdk/enumnames",
	}); err != nil {
		t.Fatalf("Generate() error = %v", err)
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

	compileGenerated(t, dir)
}

func TestReserveComponentsError(t *testing.T) {
	tests := []struct {
		name       string
		components map[string]*openapi.Schema
	}{
		{
			name:       "client API name",
			components: map[string]*openapi.Schema{"Client": {Type: openapi.Type{openapi.TypeObject}}},
		},
		{
			name: "duplicate Go name",
			components: map[string]*openapi.Schema{
				"Status": {Type: openapi.Type{openapi.TypeString}},
				"status": {Type: openapi.Type{openapi.TypeString}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := newTypeBuilder(tt.components, false).reserveComponents()
			if err == nil || !strings.Contains(err.Error(), "already used by") {
				t.Fatalf("reserveComponents() = %v, want a name collision", err)
			}
		})
	}
}

func TestGoTypeBaseEnumNextToRef(t *testing.T) {
	_, err := newTypeBuilder(nil, false).goTypeBase(&openapi.Schema{
		Ref:  "#/components/schemas/Status",
		Enum: []any{"a"},
	}, "Status", "ptr")
	if err == nil || !strings.Contains(err.Error(), "next to $ref") {
		t.Fatalf("goTypeBase() = %v, want an enum next to $ref error", err)
	}
}
