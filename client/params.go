package client

import (
	"fmt"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"time"
)

// ObjectField is one member of an object parameter.
type ObjectField struct {
	Name  string
	Value any
}

// ObjectFields returns the scalar members of a struct or map using form or
// json tags. Nil pointers and absent or null optionals are omitted. Nested
// arrays, maps, and objects are errors.
func ObjectFields(value any) ([]ObjectField, error) {
	rv := reflect.ValueOf(value)
	for rv.IsValid() && (rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface) {
		if rv.IsNil() {
			return nil, nil
		}
		rv = rv.Elem()
	}
	if !rv.IsValid() {
		return nil, nil
	}
	if rv.Kind() == reflect.Map {
		return objectMapFields(rv)
	}
	if rv.Kind() != reflect.Struct {
		return nil, fmt.Errorf("client: object parameter must be a struct or map, got %s", rv.Type())
	}

	var fields []ObjectField
	rt := rv.Type()
	for i := 0; i < rt.NumField(); i++ {
		fieldType := rt.Field(i)
		if fieldType.PkgPath != "" {
			continue
		}
		name, omitEmpty, skip := formFieldName(fieldType)
		if skip {
			continue
		}
		field := rv.Field(i)
		if omitEmpty && field.IsZero() {
			continue
		}
		additional, err := appendObjectValue(fields, name, field)
		if err != nil {
			return nil, err
		}
		fields = additional
	}
	return fields, nil
}

func objectMapFields(rv reflect.Value) ([]ObjectField, error) {
	if rv.Type().Key().Kind() != reflect.String {
		return nil, fmt.Errorf("client: object map keys must be strings, got %s", rv.Type().Key())
	}
	keys := rv.MapKeys()
	sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })

	var fields []ObjectField
	for _, key := range keys {
		additional, err := appendObjectValue(fields, key.String(), rv.MapIndex(key))
		if err != nil {
			return nil, err
		}
		fields = additional
	}
	return fields, nil
}

func appendObjectValue(fields []ObjectField, name string, value reflect.Value) ([]ObjectField, error) {
	if nilInterfaceOrPointer(value) {
		return fields, nil
	}
	if value.IsValid() && value.CanInterface() {
		if option, ok := reflect.TypeAssert[FormValue](value); ok {
			inner, present := option.FormValue()
			if !present {
				return fields, nil
			}
			return appendObjectValue(fields, name, reflect.ValueOf(inner))
		}
	}
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return fields, nil
		}
		value = value.Elem()
		if value.IsValid() && value.CanInterface() {
			if option, ok := reflect.TypeAssert[FormValue](value); ok {
				inner, present := option.FormValue()
				if !present {
					return fields, nil
				}
				return appendObjectValue(fields, name, reflect.ValueOf(inner))
			}
		}
	}
	if !value.IsValid() {
		return fields, nil
	}
	switch value.Kind() {
	case reflect.Slice, reflect.Array:
		if data, ok := byteSequence(value); ok {
			// OpenAPI format byte is a base64 scalar, not a slice of values.
			return append(fields, ObjectField{Name: name, Value: data}), nil
		}
		return nil, fmt.Errorf("client: object parameter member %q must be scalar", name)
	case reflect.Map:
		return nil, fmt.Errorf("client: object parameter member %q must be scalar", name)
	case reflect.Struct:
		if value.Type() != reflect.TypeFor[time.Time]() {
			return nil, fmt.Errorf("client: object parameter member %q must be scalar", name)
		}
	}
	return append(fields, ObjectField{Name: name, Value: value.Interface()}), nil
}

// ObjectValues returns object members as query values.
func ObjectValues(value any) (url.Values, error) {
	fields, err := ObjectFields(value)
	if err != nil {
		return nil, err
	}
	values := make(url.Values, len(fields))
	for _, field := range fields {
		values.Set(field.Name, Value(field.Value))
	}
	return values, nil
}

// JoinObject renders object members using the simple or form style. When
// explode is true each member is name=value; otherwise names and values
// alternate.
func JoinObject(value any, explode bool, separator string) (string, error) {
	fields, err := ObjectFields(value)
	if err != nil {
		return "", err
	}
	parts := make([]string, 0, len(fields)*2)
	for _, field := range fields {
		if explode {
			parts = append(parts, field.Name+"="+Value(field.Value))
			continue
		}
		parts = append(parts, field.Name, Value(field.Value))
	}
	return strings.Join(parts, separator), nil
}

// DeepObject renders object members using the deepObject query style.
func DeepObject(name string, value any) (url.Values, error) {
	fields, err := ObjectFields(value)
	if err != nil {
		return nil, err
	}
	values := make(url.Values, len(fields))
	for _, field := range fields {
		values.Set(name+"["+field.Name+"]", Value(field.Value))
	}
	return values, nil
}

// JoinValuesSep renders each value with [Value] and joins the results with
// separator.
func JoinValuesSep[S ~[]E, E any](values S, separator string) string {
	if len(values) == 0 {
		return ""
	}
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = Value(value)
	}
	return strings.Join(parts, separator)
}

// QueryValueReserved escapes a query value while leaving reserved characters
// that are safe in a query string unescaped. Ampersand and hash remain
// escaped so the value cannot change the query or fragment structure.
func QueryValueReserved(v any) string {
	escaped := url.QueryEscape(Value(v))
	replacer := strings.NewReplacer(
		"%3A", ":", "%2F", "/", "%3F", "?", "%5B", "[", "%5D", "]", "%40", "@",
		"%21", "!", "%24", "$", "%27", "'", "%28", "(", "%29", ")", "%2A", "*",
		"%2C", ",", "%3D", "=",
	)
	return replacer.Replace(escaped)
}
