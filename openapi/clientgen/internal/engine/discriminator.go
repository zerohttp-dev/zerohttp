package engine

import (
	"fmt"
	"sort"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

// DiscriminatorValue resolves the value that selects a union variant. An
// explicit mapping wins, then a single-value enum or const on the
// discriminator property, then the component name.
func DiscriminatorValue(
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
			merged, err := MergeAllOf(schema, components, ptr)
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
	if name, err := ComponentNameFromRef(value); err == nil {
		return name == component
	}
	return false
}
