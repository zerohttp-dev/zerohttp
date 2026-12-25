package golang

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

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
