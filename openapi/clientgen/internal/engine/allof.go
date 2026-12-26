package engine

import (
	"fmt"
	"reflect"
	"sort"
	"strconv"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

const MaxSchemaDepth = 64

// MergeAllOf flattens an allOf schema into a single schema. Object properties
// and required members are unioned; conflicting constraints are errors.
func MergeAllOf(schema *openapi.Schema, components map[string]*openapi.Schema, ptr string) (*openapi.Schema, error) {
	if schema == nil || len(schema.AllOf) == 0 {
		return schema, nil
	}

	parts, err := flattenSchema(schema, components, ptr, 0, map[string]bool{})
	if err != nil {
		return nil, err
	}

	merged := &openapi.Schema{}
	anyTrue := false
	for _, part := range parts {
		if part.IsTrue() {
			anyTrue = true
		}
		if err := mergeSchemaInto(merged, part, components, ptr, 0); err != nil {
			return nil, err
		}
	}
	if anyTrue && IsEmptySchema(merged) {
		value := true
		merged.Boolean = &value
	}
	return merged, nil
}

// flattenSchema resolves references and allOf members into a list of schemas
// whose constraints are combined by mergeSchemaInto.
func flattenSchema(
	schema *openapi.Schema,
	components map[string]*openapi.Schema,
	ptr string,
	depth int,
	refs map[string]bool,
) ([]*openapi.Schema, error) {
	if schema == nil {
		return nil, fmt.Errorf("clientgen: %s: allOf member is null", ptr)
	}
	if depth > MaxSchemaDepth {
		return nil, fmt.Errorf("clientgen: %s: schema reference is too deep or cyclic", ptr)
	}

	var parts []*openapi.Schema
	own := *schema
	own.Ref = ""
	own.AllOf = nil

	if schema.Ref != "" {
		name, err := ComponentNameFromRef(schema.Ref)
		if err != nil {
			return nil, fmt.Errorf("clientgen: %s: %w", ptr, err)
		}
		target, ok := components[name]
		if !ok || target == nil {
			return nil, fmt.Errorf("clientgen: %s: reference to missing component %q", ptr, name)
		}
		if refs[name] {
			return nil, fmt.Errorf("clientgen: %s: allOf reference cycle through component %q", ptr, name)
		}
		refs[name] = true
		nested, err := flattenSchema(target, components, ptr, depth+1, refs)
		delete(refs, name)
		if err != nil {
			return nil, err
		}
		parts = append(parts, nested...)
	}

	if len(schema.AllOf) > 0 {
		parts = append(parts, &own)
		for i, branch := range schema.AllOf {
			nested, err := flattenSchema(
				branch,
				components,
				ptr+"/allOf/"+strconv.Itoa(i),
				depth+1,
				refs,
			)
			if err != nil {
				return nil, err
			}
			parts = append(parts, nested...)
		}
	} else {
		parts = append(parts, &own)
	}
	return parts, nil
}

func mergeSchemaInto(
	dst, src *openapi.Schema,
	components map[string]*openapi.Schema,
	ptr string,
	depth int,
) error {
	if src == nil {
		return nil
	}
	if depth > MaxSchemaDepth {
		return fmt.Errorf("clientgen: %s: allOf is nested too deeply", ptr)
	}
	if dst.IsFalse() {
		return nil
	}
	if src.Boolean != nil {
		if *src.Boolean {
			// True contributes no constraints.
			return nil
		}
		// False makes the whole allOf unsatisfiable.
		value := false
		dst.Boolean = &value
		return nil
	}
	if dst.IsTrue() {
		// A true branch merged before this one adds nothing.
		dst.Boolean = nil
	}

	if len(src.Type) > 0 {
		switch {
		case len(dst.Type) == 0:
			dst.Type = append(openapi.Type(nil), src.Type...)
		default:
			intersection := intersectTypes(dst.Type, src.Type)
			if len(intersection) == 0 {
				return mergeConflict(ptr, "type")
			}
			dst.Type = intersection
		}
	}

	if src.Title != "" && dst.Title == "" {
		dst.Title = src.Title
	}
	if src.Description != "" && dst.Description == "" {
		dst.Description = src.Description
	}
	mergeString := func(field, value string, target *string) error {
		if value == "" || *target == value {
			return nil
		}
		if *target != "" {
			return mergeConflict(ptr, field)
		}
		*target = value
		return nil
	}
	if err := mergeString("format", src.Format, &dst.Format); err != nil {
		return err
	}
	if err := mergeString("pattern", src.Pattern, &dst.Pattern); err != nil {
		return err
	}
	if err := mergeString("contentEncoding", src.ContentEncoding, &dst.ContentEncoding); err != nil {
		return err
	}
	if err := mergeString("contentMediaType", src.ContentMediaType, &dst.ContentMediaType); err != nil {
		return err
	}

	if src.Deprecated {
		dst.Deprecated = true
	}
	if src.UniqueItems {
		dst.UniqueItems = true
	}
	if src.ReadOnly {
		dst.ReadOnly = true
	}
	if src.WriteOnly {
		dst.WriteOnly = true
	}

	if len(src.Enum) > 0 {
		if len(dst.Enum) == 0 {
			dst.Enum = append([]any(nil), src.Enum...)
		} else {
			intersection := make([]any, 0, len(dst.Enum))
			for _, value := range dst.Enum {
				for _, other := range src.Enum {
					if reflect.DeepEqual(value, other) {
						intersection = append(intersection, value)
						break
					}
				}
			}
			if len(intersection) == 0 {
				return mergeConflict(ptr, "enum")
			}
			dst.Enum = intersection
		}
	}
	if src.Const != nil {
		if dst.Const == nil {
			dst.Const = src.Const
		} else if !reflect.DeepEqual(dst.Const, src.Const) {
			return mergeConflict(ptr, "const")
		}
	}
	if src.Default != nil && dst.Default == nil {
		dst.Default = src.Default
	}
	if len(src.Examples) > 0 && len(dst.Examples) == 0 {
		dst.Examples = append([]any(nil), src.Examples...)
	}

	if err := mergeLowerNumber("minimum", src.Minimum, &dst.Minimum, ptr); err != nil {
		return err
	}
	if err := mergeUpperNumber("maximum", src.Maximum, &dst.Maximum, ptr); err != nil {
		return err
	}
	if err := mergeLowerNumber("exclusiveMinimum", src.ExclusiveMinimum, &dst.ExclusiveMinimum, ptr); err != nil {
		return err
	}
	if err := mergeUpperNumber("exclusiveMaximum", src.ExclusiveMaximum, &dst.ExclusiveMaximum, ptr); err != nil {
		return err
	}
	if err := mergeNumber("multipleOf", src.MultipleOf, &dst.MultipleOf, ptr); err != nil {
		return err
	}
	if err := mergeLowerInt("minLength", src.MinLength, &dst.MinLength, ptr); err != nil {
		return err
	}
	if err := mergeUpperInt("maxLength", src.MaxLength, &dst.MaxLength, ptr); err != nil {
		return err
	}
	if err := mergeLowerInt("minItems", src.MinItems, &dst.MinItems, ptr); err != nil {
		return err
	}
	if err := mergeUpperInt("maxItems", src.MaxItems, &dst.MaxItems, ptr); err != nil {
		return err
	}
	if err := mergeLowerInt("minProperties", src.MinProperties, &dst.MinProperties, ptr); err != nil {
		return err
	}
	if err := mergeUpperInt("maxProperties", src.MaxProperties, &dst.MaxProperties, ptr); err != nil {
		return err
	}

	if len(src.Required) > 0 {
		required := make(map[string]bool, len(dst.Required)+len(src.Required))
		for _, name := range dst.Required {
			required[name] = true
		}
		for _, name := range src.Required {
			required[name] = true
		}
		dst.Required = dst.Required[:0]
		for name := range required {
			dst.Required = append(dst.Required, name)
		}
		sort.Strings(dst.Required)
	}

	if src.Properties != nil {
		if dst.Properties == nil {
			dst.Properties = make(map[string]*openapi.Schema, len(src.Properties))
		}
		names := make([]string, 0, len(src.Properties))
		for name := range src.Properties {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			property := src.Properties[name]
			existing, ok := dst.Properties[name]
			if !ok {
				dst.Properties[name] = property
				continue
			}
			merged, err := mergeSchemaPair(
				existing,
				property,
				components,
				ptr+"/properties/"+EscapePointerToken(name),
				depth+1,
			)
			if err != nil {
				return err
			}
			dst.Properties[name] = merged
		}
	}

	if src.AdditionalProperties != nil {
		if dst.AdditionalProperties == nil {
			dst.AdditionalProperties = src.AdditionalProperties
		} else {
			merged, err := mergeAdditionalProperties(
				dst.AdditionalProperties,
				src.AdditionalProperties,
				components,
				ptr+"/additionalProperties",
				depth+1,
			)
			if err != nil {
				return err
			}
			dst.AdditionalProperties = merged
		}
	}

	if src.Items != nil {
		if dst.Items == nil {
			dst.Items = src.Items
		} else {
			merged, err := mergeSchemaPair(dst.Items, src.Items, components, ptr+"/items", depth+1)
			if err != nil {
				return err
			}
			dst.Items = merged
		}
	}

	if len(src.AnyOf) > 0 || len(src.OneOf) > 0 || src.Not != nil {
		return fmt.Errorf("clientgen: %s: anyOf, oneOf, and not inside allOf are not supported", ptr)
	}

	return nil
}

// mergeAdditionalProperties combines two additionalProperties schemas. Closed
// objects stay closed, and an unrestricted side is replaced by the other.
func mergeAdditionalProperties(
	first, second *openapi.Schema,
	components map[string]*openapi.Schema,
	ptr string,
	depth int,
) (*openapi.Schema, error) {
	switch {
	case first.IsFalse(), second.IsFalse():
		value := false
		return &openapi.Schema{Boolean: &value}, nil
	case first.IsTrue():
		return second, nil
	case second.IsTrue():
		return first, nil
	case first == nil:
		return second, nil
	case second == nil:
		return first, nil
	}
	return mergeSchemaPair(first, second, components, ptr, depth)
}

// mergeSchemaPair flattens and merges two schemas describing the same value.
func mergeSchemaPair(
	first, second *openapi.Schema,
	components map[string]*openapi.Schema,
	ptr string,
	depth int,
) (*openapi.Schema, error) {
	if first == nil {
		return second, nil
	}
	if second == nil {
		return first, nil
	}
	if reflect.DeepEqual(first, second) {
		return first, nil
	}
	firstParts, err := flattenSchema(first, components, ptr, depth, map[string]bool{})
	if err != nil {
		return nil, err
	}
	secondParts, err := flattenSchema(second, components, ptr, depth, map[string]bool{})
	if err != nil {
		return nil, err
	}
	merged := &openapi.Schema{}
	anyTrue := false
	for _, part := range append(firstParts, secondParts...) {
		if part.IsTrue() {
			anyTrue = true
		}
		if err := mergeSchemaInto(merged, part, components, ptr, depth+1); err != nil {
			return nil, err
		}
	}
	if anyTrue && IsEmptySchema(merged) {
		value := true
		merged.Boolean = &value
	}
	return merged, nil
}

func mergeConflict(ptr, field string) error {
	return fmt.Errorf("clientgen: %s: allOf branches disagree on %s", ptr, field)
}

func mergeNumber(field string, src *float64, dst **float64, ptr string) error {
	if src == nil {
		return nil
	}
	if *dst == nil {
		value := *src
		*dst = &value
		return nil
	}
	if **dst != *src {
		return mergeConflict(ptr, field)
	}
	return nil
}

// intersectTypes returns the types allowed by both branches. Integer is a
// subset of number, so their intersection is integer.
func intersectTypes(left, right openapi.Type) openapi.Type {
	result := make(openapi.Type, 0, len(left))
	for _, typ := range left {
		for _, other := range right {
			switch {
			case typ == other:
				result = append(result, typ)
			case typ == openapi.TypeInteger && other == openapi.TypeNumber:
				result = append(result, typ)
			case typ == openapi.TypeNumber && other == openapi.TypeInteger:
				result = append(result, openapi.TypeInteger)
			}
			if typ == other ||
				(typ == openapi.TypeInteger && other == openapi.TypeNumber) ||
				(typ == openapi.TypeNumber && other == openapi.TypeInteger) {
				break
			}
		}
	}
	return result
}

func mergeLowerNumber(field string, src *float64, dst **float64, ptr string) error {
	if src == nil {
		return nil
	}
	if *dst == nil || *src > **dst {
		value := *src
		*dst = &value
	}
	return nil
}

func mergeUpperNumber(field string, src *float64, dst **float64, ptr string) error {
	if src == nil {
		return nil
	}
	if *dst == nil || *src < **dst {
		value := *src
		*dst = &value
	}
	return nil
}

func mergeLowerInt(field string, src *int, dst **int, ptr string) error {
	if src == nil {
		return nil
	}
	if *dst == nil || *src > **dst {
		value := *src
		*dst = &value
	}
	return nil
}

func mergeUpperInt(field string, src *int, dst **int, ptr string) error {
	if src == nil {
		return nil
	}
	if *dst == nil || *src < **dst {
		value := *src
		*dst = &value
	}
	return nil
}

func mergeInt(field string, src *int, dst **int, ptr string) error {
	if src == nil {
		return nil
	}
	if *dst == nil {
		value := *src
		*dst = &value
		return nil
	}
	if **dst != *src {
		return mergeConflict(ptr, field)
	}
	return nil
}
