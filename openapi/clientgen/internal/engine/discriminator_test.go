package engine

import (
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func TestDiscriminatorValueMapping(t *testing.T) {
	dog := &openapi.Schema{Type: openapi.Type{openapi.TypeObject}}
	components := map[string]*openapi.Schema{"Dog": dog}
	disc := &openapi.Discriminator{
		PropertyName: "kind",
		Mapping:      map[string]string{"dog": "#/components/schemas/Dog"},
	}
	value, err := DiscriminatorValue(
		dog, "#/components/schemas/Dog", "Dog", disc, components, "schema",
	)
	if err != nil || value != "dog" {
		t.Fatalf("DiscriminatorValue() = %q, %v, want dog", value, err)
	}

	disc.Mapping["canine"] = "Dog"
	if _, err := DiscriminatorValue(
		dog, "#/components/schemas/Dog", "Dog", disc, components, "schema",
	); err == nil || !strings.Contains(err.Error(), "multiple values") {
		t.Fatalf("DiscriminatorValue() error = %v, want a multiple values error", err)
	}
}
