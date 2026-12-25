package golang

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

// rawUnionType creates a type that preserves an ambiguous union value as raw
// JSON. It backs anyOf and multi-type schemas without a discriminator.
func (b *typeBuilder) rawUnionType(hint, ptr string) string {
	name := b.uniqueInlineName(hint, ptr)
	def := &typeIR{Name: name}
	b.setRawUnion(def)
	b.types[name] = def
	return name
}

// setRawUnion marks def as a raw JSON union.
func (b *typeBuilder) setRawUnion(def *typeIR) {
	def.Kind = typeUnion
	def.Union = &unionIR{Raw: true}
	if def.Doc == "" {
		def.Doc = def.Name + " preserves a union value as raw JSON."
	}
}

// unionType creates an inline union type.
func (b *typeBuilder) unionType(
	schema *openapi.Schema,
	hint, ptr string,
	dir engine.Direction,
) (string, error) {
	name := b.uniqueInlineName(hint, ptr)
	def := &typeIR{Name: name, Doc: schema.Description}
	b.types[name] = def
	if err := b.buildUnion(def, schema, ptr, dir); err != nil {
		return "", err
	}
	return name, nil
}

// buildUnion fills a type definition for a oneOf schema. A discriminator
// produces a typed union with an interface over its variants; otherwise the
// raw JSON value is preserved without guessing a variant.
func (b *typeBuilder) buildUnion(
	def *typeIR,
	schema *openapi.Schema,
	ptr string,
	dir engine.Direction,
) error {
	if len(schema.OneOf) == 0 {
		return fmt.Errorf("clientgen: %s: oneOf has no variants", ptr)
	}
	def.Kind = typeUnion

	disc := schema.Discriminator
	if disc == nil || strings.TrimSpace(disc.PropertyName) == "" {
		def.Union = &unionIR{Raw: true}
		if def.Doc == "" {
			def.Doc = def.Name + " preserves a union value as raw JSON."
		}
		return nil
	}
	tag, err := jsonFieldTag(disc.PropertyName, false)
	if err != nil {
		return fmt.Errorf("clientgen: %s: discriminator property: %w", ptr, err)
	}

	interfaceName := b.uniqueInlineName(def.Name+"Variant", ptr+"/discriminator")
	union := &unionIR{
		Interface:        interfaceName,
		Marker:           "is" + interfaceName,
		Discriminator:    disc.PropertyName,
		DiscriminatorTag: tag,
	}

	values := make(map[string]bool, len(schema.OneOf))
	types := make(map[string]bool, len(schema.OneOf))
	for i, variant := range schema.OneOf {
		variantPtr := ptr + "/oneOf/" + strconv.Itoa(i)
		typeName, component, variantSchema, err := b.unionVariant(
			variant,
			def.Name+"Variant"+strconv.Itoa(i+1),
			variantPtr,
			dir,
		)
		if err != nil {
			return err
		}
		if types[typeName] {
			return fmt.Errorf("clientgen: %s: oneOf repeats variant %s", ptr, typeName)
		}
		types[typeName] = true

		value, err := discriminatorValue(
			variantSchema,
			variant.Ref,
			component,
			disc,
			b.components,
			variantPtr,
		)
		if err != nil {
			return err
		}
		if values[value] {
			return fmt.Errorf("clientgen: %s: duplicate discriminator value %q", ptr, value)
		}
		values[value] = true
		union.Variants = append(union.Variants, unionVariantIR{Type: typeName, Value: value})
	}

	def.Union = union
	if def.Doc == "" {
		def.Doc = fmt.Sprintf("%s is a discriminated union on %q.", def.Name, disc.PropertyName)
	}
	return nil
}

// unionVariant returns the generated type, component name, and schema for a
// oneOf member.
func (b *typeBuilder) unionVariant(
	schema *openapi.Schema,
	hint, ptr string,
	dir engine.Direction,
) (typeName, component string, variantSchema *openapi.Schema, err error) {
	if schema == nil {
		return "", "", nil, fmt.Errorf("clientgen: %s: oneOf variant is null", ptr)
	}
	if schema.Ref != "" {
		component, err = engine.ComponentNameFromRef(schema.Ref)
		if err != nil {
			return "", "", nil, fmt.Errorf("clientgen: %s: %w", ptr, err)
		}
		variantSchema = b.components[component]
		if variantSchema == nil {
			return "", "", nil, fmt.Errorf(
				"clientgen: %s: reference to missing component %q",
				ptr, component,
			)
		}
		key, keyErr := b.nameKey(component, dir)
		if keyErr != nil {
			return "", "", nil, keyErr
		}
		if b.filling[key] {
			return "", "", nil, fmt.Errorf("clientgen: %s: oneOf variant %q is recursive", ptr, component)
		}
		typeName, err = b.ensureNamedDir(component, ptr, dir)
		if err != nil {
			return "", "", nil, err
		}
		def := b.types[typeName]
		if def == nil || def.Kind != typeStruct {
			return "", "", nil, fmt.Errorf(
				"clientgen: %s: oneOf variant %q must be an object",
				ptr, component,
			)
		}
		return typeName, component, variantSchema, nil
	}

	if len(schema.AllOf) > 0 {
		variantSchema, err = engine.MergeAllOf(schema, b.components, ptr)
		if err != nil {
			return "", "", nil, err
		}
		schema = variantSchema
	}
	types := b.effectiveTypes(schema)
	if len(types) != 1 || types[0] != openapi.TypeObject {
		return "", "", nil, fmt.Errorf("clientgen: %s: oneOf variant must be an object", ptr)
	}
	typeName, err = b.inlineStructType(schema, hint, ptr, dir)
	if err != nil {
		return "", "", nil, err
	}
	return typeName, "", schema, nil
}

// discriminatorValue resolves the value that selects a variant. Mapping wins,
// then a single-value enum or const on the discriminator property, then the
// component name.
func discriminatorValue(
	schema *openapi.Schema,
	ref, component string,
	disc *openapi.Discriminator,
	components map[string]*openapi.Schema,
	ptr string,
) (string, error) {
	if len(disc.Mapping) > 0 {
		keys := make([]string, 0, len(disc.Mapping))
		for key := range disc.Mapping {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		var matches []string
		for _, key := range keys {
			if mappingRefMatches(disc.Mapping[key], ref, component) {
				matches = append(matches, key)
			}
		}
		switch len(matches) {
		case 1:
			return matches[0], nil
		case 0:
			// Fall through to the schema value, then the component name.
		default:
			return "", fmt.Errorf(
				"clientgen: %s: mapping has multiple values for variant %q",
				ptr, component,
			)
		}
	}

	if schema != nil {
		if len(schema.AllOf) > 0 {
			merged, err := engine.MergeAllOf(schema, components, ptr)
			if err != nil {
				return "", err
			}
			schema = merged
		}
		if property := schema.Properties[disc.PropertyName]; property != nil {
			if property.Const != nil {
				value, ok := property.Const.(string)
				if !ok {
					return "", fmt.Errorf(
						"clientgen: %s: discriminator const is not a string",
						ptr,
					)
				}
				return value, nil
			}
			if len(property.Enum) == 1 {
				value, ok := property.Enum[0].(string)
				if !ok {
					return "", fmt.Errorf(
						"clientgen: %s: discriminator enum value is not a string",
						ptr,
					)
				}
				return value, nil
			}
		}
	}

	if component != "" {
		return component, nil
	}
	return "", fmt.Errorf(
		"clientgen: %s: cannot determine the discriminator value for an inline variant; add a mapping",
		ptr,
	)
}

func mappingRefMatches(value, ref, component string) bool {
	if value == ref || value == component {
		return true
	}
	if name, err := engine.ComponentNameFromRef(value); err == nil {
		return name == component
	}
	return false
}
