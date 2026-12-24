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

func TestTypeBuilderRequiredFields(t *testing.T) {
	b := newTypeBuilder(map[string]*openapi.Schema{
		"Thing": {
			Type:     openapi.Type{openapi.TypeObject},
			Required: []string{"name"},
			Properties: map[string]*openapi.Schema{
				"name": stringSchema(),
				"age":  {Type: openapi.Type{openapi.TypeInteger}},
				"tags": arraySchema(stringSchema()),
			},
		},
	}, false)

	if _, err := b.ensureNamed("Thing", "ptr"); err != nil {
		t.Fatalf("ensureNamed() error = %v", err)
	}
	fields := make(map[string]fieldIR)
	for _, field := range b.types["Thing"].Fields {
		fields[field.Name] = field
	}

	if got := fields["Name"]; got.Type != "string" || got.Tag != "`json:\"name\"`" {
		t.Fatalf("required field = %+v", got)
	}
	if got := fields["Age"]; got.Type != "*int64" || got.Tag != "`json:\"age,omitempty\"`" {
		t.Fatalf("optional scalar = %+v", got)
	}
	if got := fields["Tags"]; got.Type != "zhclient.Optional[[]string]" || !got.Optional ||
		got.Tag != "`json:\"tags,omitempty\"`" {
		t.Fatalf("optional slice = %+v", got)
	}
}

func TestJSONFieldTag(t *testing.T) {
	tests := []struct {
		name      string
		property  string
		omitEmpty bool
		want      string
		wantErr   string
	}{
		{name: "plain", property: "name", want: "`json:\"name\"`"},
		{name: "omitempty", property: "name", omitEmpty: true, want: "`json:\"name,omitempty\"`"},
		{name: "dash", property: "-", want: "`json:\"-,\"`"},
		{name: "dash omitempty", property: "-", omitEmpty: true, want: "`json:\"-,omitempty\"`"},
		{name: "comma", property: "a,b", wantErr: "comma"},
		{name: "backtick", property: "a`b", wantErr: "backtick"},
		{name: "control", property: "a\nb", wantErr: "control"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := jsonFieldTag(tt.property, tt.omitEmpty)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("jsonFieldTag() = %q, %v, want a %s error", got, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("jsonFieldTag() = %q, want %q", got, tt.want)
			}
		})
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
