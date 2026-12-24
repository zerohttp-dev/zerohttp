package openapi

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

type exampleJSONMarshaler struct{}

func (exampleJSONMarshaler) MarshalJSON() ([]byte, error) {
	return []byte(`"json"`), nil
}

type exampleTextMarshaler string

func (v exampleTextMarshaler) MarshalText() ([]byte, error) {
	return []byte("text:" + string(v)), nil
}

func TestExampleValue(t *testing.T) {
	duration := 5 * time.Second
	tests := []struct {
		name    string
		typ     reflect.Type
		tag     string
		want    any
		wantErr string
	}{
		{name: "nil type", typ: nil, tag: "x", wantErr: "nil type"},
		{name: "string", typ: reflect.TypeFor[string](), tag: "hello", want: "hello"},
		{name: "int", typ: reflect.TypeFor[int](), tag: "42", want: int64(42)},
		{name: "int pointer", typ: reflect.TypeFor[*int](), tag: "7", want: int64(7)},
		{name: "int out of range", typ: reflect.TypeFor[int8](), tag: "300", wantErr: "invalid integer"},
		{name: "uint", typ: reflect.TypeFor[uint](), tag: "42", want: uint64(42)},
		{name: "uint negative", typ: reflect.TypeFor[uint](), tag: "-1", wantErr: "invalid unsigned integer"},
		{name: "float", typ: reflect.TypeFor[float64](), tag: "1.5", want: 1.5},
		{name: "float invalid", typ: reflect.TypeFor[float64](), tag: "x", wantErr: "invalid number"},
		{name: "bool", typ: reflect.TypeFor[bool](), tag: "true", want: true},
		{name: "bool invalid", typ: reflect.TypeFor[bool](), tag: "maybe", wantErr: "invalid bool"},
		{name: "time", typ: reflect.TypeFor[time.Time](), tag: "2026-12-24T00:00:00Z", want: "2026-12-24T00:00:00Z"},
		{name: "duration", typ: reflect.TypeFor[time.Duration](), tag: "5s", want: int64(duration)},
		{name: "duration integer", typ: reflect.TypeFor[time.Duration](), tag: "123", want: int64(123)},
		{name: "duration invalid", typ: reflect.TypeFor[time.Duration](), tag: "soon", wantErr: "invalid duration"},
		{name: "raw message", typ: reflect.TypeFor[json.RawMessage](), tag: `{"a":1}`, want: map[string]any{"a": float64(1)}},
		{name: "raw message string", typ: reflect.TypeFor[json.RawMessage](), tag: "raw", want: "raw"},
		{name: "ip", typ: reflect.TypeFor[net.IP](), tag: "127.0.0.1", want: "127.0.0.1"},
		{name: "url", typ: reflect.TypeFor[url.URL](), tag: "https://example.com", want: "https://example.com"},
		{name: "json marshaler", typ: reflect.TypeFor[exampleJSONMarshaler](), tag: `{"a":1}`, want: map[string]any{"a": float64(1)}},
		{name: "json marshaler fallback", typ: reflect.TypeFor[exampleJSONMarshaler](), tag: "raw", want: "raw"},
		{name: "text marshaler", typ: reflect.TypeFor[exampleTextMarshaler](), tag: "text", want: "text"},
		{name: "bytes", typ: reflect.TypeFor[[]byte](), tag: "aGVsbG8=", want: "aGVsbG8="},
		{name: "slice", typ: reflect.TypeFor[[]string](), tag: `["a","b"]`, want: []any{"a", "b"}},
		{name: "slice invalid", typ: reflect.TypeFor[[]string](), tag: "not-json", wantErr: "invalid JSON"},
		{name: "array", typ: reflect.TypeFor[[2]int](), tag: `[1,2]`, want: []any{float64(1), float64(2)}},
		{name: "map", typ: reflect.TypeFor[map[string]int](), tag: `{"a":1}`, want: map[string]any{"a": float64(1)}},
		{name: "struct", typ: reflect.TypeFor[struct{}](), tag: `{}`, want: map[string]any{}},
		{name: "interface", typ: reflect.TypeFor[any](), tag: `{"a":1}`, want: map[string]any{"a": float64(1)}},
		{name: "interface fallback", typ: reflect.TypeFor[any](), tag: "raw", want: "raw"},
		{name: "unsupported", typ: reflect.TypeFor[chan int](), tag: "x", wantErr: "unsupported type"},
		{name: "complex", typ: reflect.TypeFor[complex64](), tag: "x", wantErr: "unsupported type"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := exampleValue(tt.typ, tt.tag)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("exampleValue() = %v, %v, want error %q", got, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("exampleValue() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("exampleValue() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestExampleValueForSchema(t *testing.T) {
	tests := []struct {
		name    string
		schema  *Schema
		tag     string
		want    any
		wantErr string
	}{
		{name: "nil schema", schema: nil, tag: "raw", want: "raw"},
		{name: "nil schema json", schema: nil, tag: `{"a":1}`, want: map[string]any{"a": float64(1)}},
		{name: "string", schema: &Schema{Type: Type{TypeString}}, tag: "hello", want: "hello"},
		{name: "integer", schema: &Schema{Type: Type{TypeInteger}}, tag: "42", want: int64(42)},
		{name: "integer invalid", schema: &Schema{Type: Type{TypeInteger}}, tag: "x", wantErr: "invalid integer"},
		{name: "number", schema: &Schema{Type: Type{TypeNumber}}, tag: "1.5", want: 1.5},
		{name: "number invalid", schema: &Schema{Type: Type{TypeNumber}}, tag: "x", wantErr: "invalid number"},
		{name: "boolean", schema: &Schema{Type: Type{TypeBoolean}}, tag: "true", want: true},
		{name: "boolean invalid", schema: &Schema{Type: Type{TypeBoolean}}, tag: "maybe", wantErr: "invalid bool"},
		{name: "array", schema: &Schema{Type: Type{TypeArray}}, tag: `[1,2]`, want: []any{float64(1), float64(2)}},
		{name: "object", schema: &Schema{Type: Type{TypeObject}}, tag: `{"a":1}`, want: map[string]any{"a": float64(1)}},
		{name: "array invalid", schema: &Schema{Type: Type{TypeArray}}, tag: "x", wantErr: "invalid JSON"},
		{name: "default", schema: &Schema{Type: Type{TypeNull}}, tag: `{"a":1}`, want: map[string]any{"a": float64(1)}},
		{name: "string nullable", schema: &Schema{Type: Type{TypeString, TypeNull}}, tag: "x", want: "x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := exampleValueForSchema(tt.schema, tt.tag)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("exampleValueForSchema() = %v, %v, want error %q", got, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("exampleValueForSchema() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("exampleValueForSchema() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestExampleValueRegisteredSchema(t *testing.T) {
	typ := reflect.TypeFor[exampleTextMarshaler]()
	set := NewSchemaSet()
	set.registered[typ] = &Schema{Ref: Ref("Amount")}
	set.schemas["Amount"] = &Schema{Type: Type{TypeInteger}}

	got, err := set.exampleValue(typ, "12")
	if err != nil {
		t.Fatal(err)
	}
	if got != int64(12) {
		t.Fatalf("exampleValue() = %#v, want int64(12)", got)
	}

	got, err = set.exampleValue(reflect.TypeFor[*exampleTextMarshaler](), "13")
	if err != nil {
		t.Fatal(err)
	}
	if got != int64(13) {
		t.Fatalf("pointer exampleValue() = %#v, want int64(13)", got)
	}

	set.registered[typ] = nil
	got, err = set.exampleValue(typ, "raw")
	if err != nil {
		t.Fatal(err)
	}
	if got != "raw" {
		t.Fatalf("nil registered exampleValue() = %#v", got)
	}
}

func TestResolveSchema(t *testing.T) {
	set := NewSchemaSet()
	set.schemas["A"] = &Schema{Type: Type{TypeString}}
	set.schemas["B"] = &Schema{Ref: Ref("A")}

	got := set.resolveSchema(&Schema{Ref: Ref("B")})
	if got == nil || !reflect.DeepEqual(got.Type, Type{TypeString}) {
		t.Fatalf("resolveSchema() = %+v, want A", got)
	}

	missing := &Schema{Ref: Ref("Missing")}
	if got := set.resolveSchema(missing); got != missing {
		t.Fatalf("resolveSchema(missing) = %+v, want the original", got)
	}

	remote := &Schema{Ref: "https://example.com/schema.json"}
	if got := set.resolveSchema(remote); got != remote {
		t.Fatalf("resolveSchema(remote) = %+v, want the original", got)
	}

	if got := set.resolveSchema(nil); got != nil {
		t.Fatalf("resolveSchema(nil) = %+v", got)
	}

	for i := range 17 {
		set.schemas[fmt.Sprintf("C%d", i)] = &Schema{
			Ref: fmt.Sprintf("#/components/schemas/C%d", i+1),
		}
	}
	set.schemas["C17"] = &Schema{Type: Type{TypeInteger}}
	got = set.resolveSchema(&Schema{Ref: "#/components/schemas/C0"})
	if got == nil || got.Type != nil || !strings.HasPrefix(got.Ref, "#/components/schemas/C") {
		t.Fatalf("resolveSchema(deep) = %+v, want a reference before the depth limit", got)
	}
}

func TestJSONOrString(t *testing.T) {
	if got := jsonOrString(`{"a":1}`); !reflect.DeepEqual(got, map[string]any{"a": float64(1)}) {
		t.Fatalf("jsonOrString(json) = %#v", got)
	}
	if got := jsonOrString("raw"); got != "raw" {
		t.Fatalf("jsonOrString(raw) = %#v", got)
	}
}

func TestDecodeExampleJSON(t *testing.T) {
	got, err := decodeExampleJSON(`{"a":1}`)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, map[string]any{"a": float64(1)}) {
		t.Fatalf("decodeExampleJSON() = %#v", got)
	}
	if _, err := decodeExampleJSON("not-json"); err == nil || !strings.Contains(err.Error(), "invalid JSON") {
		t.Fatalf("decodeExampleJSON() = %v, want an invalid JSON error", err)
	}
}
