package openapi

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

// exampleValue parses tag for t, preferring a schema registered for t or
// returned by its SchemaProvider. The registered schema decides the wire type;
// otherwise the Go type is used.
func (s *SchemaSet) exampleValue(t reflect.Type, tag string) (any, error) {
	base := t
	for base.Kind() == reflect.Pointer {
		base = base.Elem()
	}
	if schema, ok := s.registered[base]; ok {
		return exampleValueForSchema(s.resolveSchema(schema), tag)
	}
	return exampleValue(t, tag)
}

// exampleValueForSchema parses tag according to a schema's wire type.
func exampleValueForSchema(schema *Schema, tag string) (any, error) {
	if schema == nil {
		return jsonOrString(tag), nil
	}

	switch {
	case slices.Contains(schema.Type, TypeString):
		return tag, nil
	case slices.Contains(schema.Type, TypeInteger):
		value, err := strconv.ParseInt(tag, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid integer %q", tag)
		}
		return value, nil
	case slices.Contains(schema.Type, TypeNumber):
		value, err := strconv.ParseFloat(tag, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid number %q", tag)
		}
		return value, nil
	case slices.Contains(schema.Type, TypeBoolean):
		value, err := strconv.ParseBool(tag)
		if err != nil {
			return nil, fmt.Errorf("invalid bool %q", tag)
		}
		return value, nil
	case slices.Contains(schema.Type, TypeArray), slices.Contains(schema.Type, TypeObject):
		return decodeExampleJSON(tag)
	default:
		return jsonOrString(tag), nil
	}
}

// resolveSchema follows local component references so an example can be parsed
// from the referenced wire type. Remote references are returned unchanged.
func (s *SchemaSet) resolveSchema(schema *Schema) *Schema {
	const prefix = "#/components/schemas/"

	for range 16 {
		if schema == nil || !strings.HasPrefix(schema.Ref, prefix) {
			return schema
		}
		next, ok := s.schemas[strings.TrimPrefix(schema.Ref, prefix)]
		if !ok {
			return schema
		}
		schema = next
	}
	return schema
}

// exampleValue parses an example struct tag for t. String-like types use the
// tag as their value. Numbers, booleans, and durations are parsed. Structured
// types must contain valid JSON.
func exampleValue(t reflect.Type, tag string) (any, error) {
	if t == nil {
		return nil, fmt.Errorf("nil type")
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	switch t {
	case timeType:
		return tag, nil
	case durationType:
		if d, err := time.ParseDuration(tag); err == nil {
			return int64(d), nil
		}
		n, err := strconv.ParseInt(tag, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid duration %q", tag)
		}
		return n, nil
	case rawMessageType:
		return jsonOrString(tag), nil
	case ipType, urlType:
		return tag, nil
	}

	if t.Implements(jsonMarshalerType) || reflect.PointerTo(t).Implements(jsonMarshalerType) {
		return jsonOrString(tag), nil
	}
	if t.Implements(textMarshalerType) || reflect.PointerTo(t).Implements(textMarshalerType) {
		return tag, nil
	}

	switch t.Kind() {
	case reflect.String:
		return tag, nil
	case reflect.Bool:
		value, err := strconv.ParseBool(tag)
		if err != nil {
			return nil, fmt.Errorf("invalid bool %q", tag)
		}
		return value, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		value, err := strconv.ParseInt(tag, 10, t.Bits())
		if err != nil {
			return nil, fmt.Errorf("invalid integer %q", tag)
		}
		return value, nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		value, err := strconv.ParseUint(tag, 10, t.Bits())
		if err != nil {
			return nil, fmt.Errorf("invalid unsigned integer %q", tag)
		}
		return value, nil
	case reflect.Float32, reflect.Float64:
		value, err := strconv.ParseFloat(tag, t.Bits())
		if err != nil {
			return nil, fmt.Errorf("invalid number %q", tag)
		}
		return value, nil
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			// []byte is a base64 string in JSON.
			return tag, nil
		}
		return decodeExampleJSON(tag)
	case reflect.Array, reflect.Map, reflect.Struct:
		return decodeExampleJSON(tag)
	case reflect.Interface:
		return jsonOrString(tag), nil
	default:
		return nil, fmt.Errorf("unsupported type %s", t)
	}
}

// jsonOrString returns the decoded JSON value, falling back to the raw tag
// when the tag is not valid JSON. This suits unconstrained schemas, which
// accept either form.
func jsonOrString(tag string) any {
	var value any
	if err := json.Unmarshal([]byte(tag), &value); err == nil {
		return value
	}
	return tag
}

// decodeExampleJSON decodes a tag that must contain JSON.
func decodeExampleJSON(tag string) (any, error) {
	var value any
	if err := json.Unmarshal([]byte(tag), &value); err != nil {
		return nil, fmt.Errorf("invalid JSON %q: %w", tag, err)
	}
	return value, nil
}
