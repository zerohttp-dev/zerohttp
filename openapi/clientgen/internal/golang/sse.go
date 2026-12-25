package golang

import (
	"fmt"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

// sseDecodeFor returns the runtime decoder expression for an event data
// schema. String schemas decode the raw data so plain text events do not have
// to be JSON literals; every other schema decodes JSON.
func (g *goBuilder) sseDecodeFor(schema *openapi.Schema, ptr, goType string) (string, error) {
	resolved, err := g.tb.sseSchema(schema, ptr, 0)
	if err != nil {
		return "", err
	}
	if resolved != nil && len(resolved.OneOf) == 0 && len(resolved.AnyOf) == 0 {
		types := g.tb.effectiveTypes(resolved)
		if len(types) == 1 && types[0] == openapi.TypeString {
			return g.tb.sseStringDecoder(resolved, goType), nil
		}
	}
	return "zhsse.JSON[" + goType + "]", nil
}

// sseStringDecoder returns the decoder for a string schema. The Go type
// decides between a plain string, a defined string type, and a date-time.
func (b *typeBuilder) sseStringDecoder(schema *openapi.Schema, goType string) string {
	nullable := strings.HasPrefix(goType, "*")
	base := strings.TrimPrefix(goType, "*")
	var decode string
	switch {
	case schema.Format == "byte" || schema.Format == "binary":
		if base == "[]byte" {
			decode = "zhsse.Bytes"
		} else {
			decode = "zhsse.Raw[" + base + "]"
		}
	case b.sseTimeType(base):
		decode = "zhsse.Time"
	case base == "string":
		decode = "zhsse.String"
	default:
		decode = "zhsse.Text[" + base + "]"
	}
	if nullable {
		return "zhsse.Ptr(" + decode + ")"
	}
	return decode
}

// sseTimeType reports whether goType is time.Time or an alias chain that ends
// at time.Time.
func (b *typeBuilder) sseTimeType(goType string) bool {
	seen := make(map[string]bool)
	for !seen[goType] {
		seen[goType] = true
		def := b.types[goType]
		if def == nil || def.Kind != typeAlias {
			return goType == "time.Time"
		}
		goType = def.Underlying
	}
	return false
}

// sseSchema resolves references, allOf merges, and nullable wrappers so the
// decoder follows the declared wire type.
func (b *typeBuilder) sseSchema(
	schema *openapi.Schema,
	ptr string,
	depth int,
) (*openapi.Schema, error) {
	if schema == nil || depth > engine.MaxSchemaDepth {
		return schema, nil
	}
	if len(schema.AllOf) > 0 {
		merged, err := engine.MergeAllOf(schema, b.components, ptr)
		if err != nil {
			return nil, err
		}
		schema = merged
	}
	if schema.Ref != "" {
		name, err := engine.ComponentNameFromRef(schema.Ref)
		if err != nil {
			return nil, fmt.Errorf("clientgen: %s: %w", ptr, err)
		}
		target := b.components[name]
		if target == nil {
			return nil, fmt.Errorf("clientgen: %s: reference to missing component %q", ptr, name)
		}
		return b.sseSchema(target, ptr, depth+1)
	}
	if len(schema.OneOf) == 0 &&
		(engine.NullableAnyOf(schema) ||
			(len(schema.AnyOf) == 0 && engine.HasNullType(schema.Type))) {
		base, _, err := b.unwrapNullable(schema, ptr)
		if err != nil {
			return nil, err
		}
		return b.sseSchema(base, ptr, depth+1)
	}
	return schema, nil
}
