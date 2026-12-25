package engine

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

const componentRefPrefix = "#/components/schemas/"

// IsEmptySchema reports whether schema is nil or carries no constraints.
func IsEmptySchema(schema *openapi.Schema) bool {
	return schema == nil || reflect.DeepEqual(*schema, openapi.Schema{})
}

// ComponentNameFromRef returns the component name in an internal schema
// reference.
func ComponentNameFromRef(ref string) (string, error) {
	if !strings.HasPrefix(ref, componentRefPrefix) {
		return "", fmt.Errorf("external or unsupported $ref %q", ref)
	}
	name := strings.TrimPrefix(ref, componentRefPrefix)
	if name == "" {
		return "", fmt.Errorf("empty component reference %q", ref)
	}
	name = strings.ReplaceAll(name, "~1", "/")
	name = strings.ReplaceAll(name, "~0", "~")
	return name, nil
}

// IsNullSchema reports whether schema is the null type.
func IsNullSchema(schema *openapi.Schema) bool {
	return schema != nil &&
		schema.Ref == "" &&
		len(schema.Type) == 1 &&
		schema.Type[0] == openapi.TypeNull
}

// HasNullType reports whether types contains JSON null.
func HasNullType(types openapi.Type) bool {
	return slices.Contains(types, openapi.TypeNull)
}

// EscapePointerToken escapes one JSON Pointer token.
func EscapePointerToken(token string) string {
	token = strings.ReplaceAll(token, "~", "~0")
	return strings.ReplaceAll(token, "/", "~1")
}
