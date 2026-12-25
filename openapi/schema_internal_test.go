package openapi

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi/testdata/alpha"
	"go.zerohttp.dev/zerohttp/v2/openapi/testdata/beta"
)

func componentHashName(t reflect.Type, base string) string {
	sum := sha256.Sum256([]byte(t.PkgPath() + "|" + t.String()))
	return fmt.Sprintf("%s_%x", qualifiedComponentName(t, base), sum[:8])
}

func TestSchema_RegisterPanics(t *testing.T) {
	tests := []struct {
		name   string
		schema *Schema
		typ    reflect.Type
		want   string
	}{
		{name: "nil type", typ: nil, schema: &Schema{}, want: "nil type"},
		{name: "nil schema", typ: reflect.TypeFor[testRegisteredMoney](), schema: nil, want: "nil schema"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				got := recover()
				if got == nil || !strings.Contains(fmt.Sprint(got), tt.want) {
					t.Fatalf("Register() panic = %v, want %q", got, tt.want)
				}
			}()
			NewSchemaSet().Register(tt.typ, tt.schema)
		})
	}
}

func TestSchema_RegisterInitializesMap(t *testing.T) {
	set := NewSchemaSet()
	set.registered = nil
	typ := reflect.TypeFor[testRegisteredMoney]()
	set.Register(typ, &Schema{Type: Type{TypeInteger}})

	if set.registered[typ] == nil {
		t.Fatal("Register() did not initialize the registration map")
	}
}

func TestSchema_ProviderInitializesMap(t *testing.T) {
	set := NewSchemaSet()
	set.registered = nil

	got, err := set.SchemaOf(testSchemaProviderValue{})
	if err != nil {
		t.Fatalf("SchemaOf() error = %v", err)
	}
	if got.Ref != Ref("testSchemaProviderValue") {
		t.Fatalf("ref = %q", got.Ref)
	}
	if set.registered[reflect.TypeFor[testSchemaProviderValue]()] == nil {
		t.Fatal("provider schema was not recorded")
	}
}

func TestSchema_ComponentNameManualQualifiedCollision(t *testing.T) {
	typ := reflect.TypeFor[alpha.Thing]()
	set := NewSchemaSet()
	set.contested["Thing"] = true
	set.byName["alpha.Thing"] = nil

	name, err := set.componentName(typ)
	if err != nil {
		t.Fatalf("componentName() error = %v", err)
	}
	if !strings.HasPrefix(name, "alpha.Thing_") {
		t.Fatalf("componentName() = %q, want an alpha.Thing hash name", name)
	}
	if !set.contested["alpha.Thing"] {
		t.Fatal("qualified name was not contested")
	}
}

func TestSchema_ComponentNameAnonymous(t *testing.T) {
	name, err := NewSchemaSet().componentName(reflect.TypeOf(struct{}{}))
	if err != nil {
		t.Fatalf("componentName() error = %v", err)
	}
	if name != "Schema" {
		t.Fatalf("componentName() = %q, want Schema", name)
	}
}

func TestSchema_ComponentNameErrors(t *testing.T) {
	typ := reflect.TypeFor[alpha.Thing]()
	contested := func() *SchemaSet {
		set := NewSchemaSet()
		set.contested["Thing"] = true
		set.contested["alpha.Thing"] = true
		set.contested[componentHashName(typ, "Thing")] = true
		return set
	}

	t.Run("ref", func(t *testing.T) {
		if _, err := contested().ref(typ); err == nil {
			t.Fatal("ref() succeeded with every candidate name contested")
		}
	})
	t.Run("registered", func(t *testing.T) {
		if _, err := contested().registeredSchema(typ, &Schema{Type: Type{TypeString}}); err == nil {
			t.Fatal("registeredSchema() succeeded with every candidate name contested")
		}
	})
}

func TestSchema_ContestNameHashError(t *testing.T) {
	existing := reflect.TypeFor[alpha.Thing]()
	set := NewSchemaSet()
	set.contested[componentHashName(existing, "Thing")] = true

	if _, err := set.contestName(existing, reflect.TypeFor[beta.Thing](), "Thing", "Thing"); err == nil {
		t.Fatal("contestName() succeeded with the hash name contested")
	}
}

func TestSchema_HashedComponentNameError(t *testing.T) {
	typ := reflect.TypeFor[alpha.Thing]()
	set := NewSchemaSet()
	set.contested[componentHashName(typ, "Thing")] = true

	if _, err := set.hashedComponentName(typ, "Thing"); err == nil {
		t.Fatal("hashedComponentName() succeeded with the hash name contested")
	}
}

func TestQualifiedComponentNameBuiltin(t *testing.T) {
	if got := qualifiedComponentName(reflect.TypeFor[string](), "String"); got != "String" {
		t.Fatalf("qualifiedComponentName() = %q, want String", got)
	}
}

func TestSchema_FieldNameFallback(t *testing.T) {
	type withoutName struct {
		Value string `json:",omitempty"`
	}

	set := NewSchemaSet()
	schemaOf(t, set, withoutName{})
	component := set.Schemas()["withoutName"]
	if component == nil || component.Properties["Value"] == nil {
		t.Fatalf("component = %+v", component)
	}
}

func TestSchemaBoolean(t *testing.T) {
	var allowed Schema
	if err := json.Unmarshal([]byte("true"), &allowed); err != nil {
		t.Fatalf("Unmarshal(true) error = %v", err)
	}
	if !allowed.IsBoolean() || !allowed.IsTrue() {
		t.Fatalf("true schema = %+v", allowed)
	}

	var denied Schema
	if err := json.Unmarshal([]byte("false"), &denied); err != nil {
		t.Fatalf("Unmarshal(false) error = %v", err)
	}
	if !denied.IsBoolean() || !denied.IsFalse() {
		t.Fatalf("false schema = %+v", denied)
	}

	for _, tt := range []struct {
		schema Schema
		want   string
	}{
		{schema: allowed, want: "true"},
		{schema: denied, want: "false"},
	} {
		data, err := json.Marshal(tt.schema)
		if err != nil {
			t.Fatalf("Marshal() error = %v", err)
		}
		if string(data) != tt.want {
			t.Fatalf("Marshal() = %s, want %s", data, tt.want)
		}
	}

	if err := json.Unmarshal([]byte(`{"type":"string"}`), &allowed); err != nil {
		t.Fatalf("Unmarshal(object) error = %v", err)
	}
	if allowed.Boolean != nil || allowed.Type[0] != TypeString {
		t.Fatalf("object schema = %+v", allowed)
	}
}
