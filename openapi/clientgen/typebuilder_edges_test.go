package clientgen

import (
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func TestTypeBuilderGoTypeNilSchema(t *testing.T) {
	got, err := newTypeBuilder(nil, true).goType(nil, "Hint", "ptr")
	if err != nil || got != "json.RawMessage" {
		t.Fatalf("goType(nil) = %q, %v", got, err)
	}
	if _, err := newTypeBuilder(nil, false).goType(nil, "Hint", "ptr"); err == nil {
		t.Fatal("goType(nil) succeeded without -allow-any")
	}
}

func TestTypeBuilderGoTypeErrors(t *testing.T) {
	t.Run("inline struct", func(t *testing.T) {
		_, err := newTypeBuilder(nil, false).goType(&openapi.Schema{
			Type:       openapi.Type{openapi.TypeObject},
			Properties: map[string]*openapi.Schema{"bad": {Type: openapi.Type{"wat"}}},
		}, "Hint", "ptr")
		if err == nil || !strings.Contains(err.Error(), "unsupported type") {
			t.Fatalf("goType() = %v", err)
		}
	})
	t.Run("union", func(t *testing.T) {
		_, err := newTypeBuilder(nil, false).goType(&openapi.Schema{
			Type: openapi.Type{openapi.TypeString, openapi.TypeInteger},
		}, "Hint", "ptr")
		if err == nil || !strings.Contains(err.Error(), "union type") {
			t.Fatalf("goType() = %v", err)
		}
	})
	t.Run("additionalProperties", func(t *testing.T) {
		_, err := newTypeBuilder(nil, false).goType(&openapi.Schema{
			Type:                 openapi.Type{openapi.TypeObject},
			AdditionalProperties: &openapi.Schema{Type: openapi.Type{"wat"}},
		}, "Hint", "ptr")
		if err == nil || !strings.Contains(err.Error(), "unsupported type") {
			t.Fatalf("goType() = %v", err)
		}
	})
	t.Run("items", func(t *testing.T) {
		_, err := newTypeBuilder(nil, false).goType(&openapi.Schema{
			Type:  openapi.Type{openapi.TypeArray},
			Items: &openapi.Schema{Type: openapi.Type{"wat"}},
		}, "Hint", "ptr")
		if err == nil || !strings.Contains(err.Error(), "unsupported type") {
			t.Fatalf("goType() = %v", err)
		}
	})
}

func TestTypeBuilderUniqueInlineNameEmpty(t *testing.T) {
	b := newTypeBuilder(nil, false)
	if got := b.uniqueInlineName("", "/first"); got != "Value" {
		t.Fatalf("uniqueInlineName() = %q, want Value", got)
	}
	if got := b.uniqueInlineName("", "/second"); got != "Value2" {
		t.Fatalf("uniqueInlineName() = %q, want Value2", got)
	}
}

func TestTypeBuilderEnsureRefError(t *testing.T) {
	if _, err := newTypeBuilder(nil, false).ensureRef("not-a-ref", "ptr"); err == nil {
		t.Fatal("ensureRef() accepted an invalid reference")
	}
}

func TestTypeBuilderFillNamedErrors(t *testing.T) {
	integer := func() *openapi.Schema { return &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}} }
	boolean := func() *openapi.Schema { return &openapi.Schema{Type: openapi.Type{openapi.TypeBoolean}} }

	tests := []struct {
		name   string
		schema *openapi.Schema
		want   string
	}{
		{
			name:   "bad ref",
			schema: &openapi.Schema{Ref: "other.json#/components/schemas/Thing"},
			want:   "external",
		},
		{
			name:   "invalid anyOf",
			schema: &openapi.Schema{AnyOf: []*openapi.Schema{stringSchema(), integer(), boolean()}},
			want:   "anyOf",
		},
		{
			name:   "nullable",
			schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString, openapi.TypeNull}},
			want:   "nullable",
		},
		{
			name: "bad property",
			schema: &openapi.Schema{
				Type:       openapi.Type{openapi.TypeObject},
				Properties: map[string]*openapi.Schema{"bad": {Type: openapi.Type{"wat"}}},
			},
			want: "unsupported type",
		},
		{
			name: "bad additionalProperties",
			schema: &openapi.Schema{
				Type:                 openapi.Type{openapi.TypeObject},
				AdditionalProperties: &openapi.Schema{Type: openapi.Type{"wat"}},
			},
			want: "unsupported type",
		},
		{
			name:   "bad items",
			schema: &openapi.Schema{Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{"wat"}}},
			want:   "unsupported type",
		},
		{
			name:   "unsupported type",
			schema: &openapi.Schema{Type: openapi.Type{"wat"}},
			want:   "unsupported type",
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

func TestTypeBuilderPrimitiveTypeError(t *testing.T) {
	if _, err := newTypeBuilder(nil, false).primitiveType(&openapi.Schema{Type: openapi.Type{"wat"}}, "ptr"); err == nil {
		t.Fatal("primitiveType() accepted an unsupported type")
	}
}

func TestComponentNameFromRef(t *testing.T) {
	tests := []struct {
		ref     string
		want    string
		wantErr string
	}{
		{ref: "", wantErr: "external or unsupported"},
		{ref: "https://example.com/schema.json", wantErr: "external or unsupported"},
		{ref: "#/components/schemas/", wantErr: "empty component reference"},
		{ref: "#/components/schemas/Thing", want: "Thing"},
		{ref: "#/components/schemas/A~1B", want: "A/B"},
		{ref: "#/components/schemas/A~0B", want: "A~B"},
	}
	for _, tt := range tests {
		got, err := componentNameFromRef(tt.ref)
		if tt.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("componentNameFromRef(%q) = %q, %v, want a %s error", tt.ref, got, err, tt.wantErr)
			}
			continue
		}
		if err != nil {
			t.Fatalf("componentNameFromRef(%q) error = %v", tt.ref, err)
		}
		if got != tt.want {
			t.Fatalf("componentNameFromRef(%q) = %q, want %q", tt.ref, got, tt.want)
		}
	}
}
