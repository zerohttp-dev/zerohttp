package client

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"time"
)

// FormValue exposes an optional value to the form encoders. It reports
// whether the value should be included.
type FormValue interface {
	FormValue() (any, bool)
}

// FormBody encodes value as application/x-www-form-urlencoded data. Struct
// fields use their form or json tag for the member name. Slices repeat the
// member, and absent or null optional values are omitted.
func FormBody(value any) ([]byte, error) {
	fields, err := formFields(value)
	if err != nil {
		return nil, err
	}
	values := make(url.Values)
	for _, field := range fields {
		values.Add(field.name, Value(field.value))
	}
	return []byte(values.Encode()), nil
}

// MultipartBody encodes value as multipart/form-data. Byte slices are written
// as file parts; other values are written as form fields. It returns the
// encoded body and the Content-Type header value.
func MultipartBody(value any) ([]byte, string, error) {
	fields, err := formFields(value)
	if err != nil {
		return nil, "", err
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, field := range fields {
		if field.file {
			part, err := writer.CreateFormFile(field.name, field.name)
			if err != nil {
				return nil, "", fmt.Errorf("client: create multipart file %q: %w", field.name, err)
			}
			if _, err := part.Write(field.value.([]byte)); err != nil {
				return nil, "", fmt.Errorf("client: write multipart file %q: %w", field.name, err)
			}
			continue
		}
		if err := writer.WriteField(field.name, Value(field.value)); err != nil {
			return nil, "", fmt.Errorf("client: write multipart field %q: %w", field.name, err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", fmt.Errorf("client: finish multipart body: %w", err)
	}
	return body.Bytes(), writer.FormDataContentType(), nil
}

type formField struct {
	name  string
	value any
	file  bool
}

func formFields(value any) ([]formField, error) {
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
		return mapFormFields(rv)
	}
	if rv.Kind() != reflect.Struct {
		return nil, fmt.Errorf("client: form body must be a struct or map, got %s", rv.Type())
	}

	var fields []formField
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
		additional, err := appendFormValue(fields, name, field)
		if err != nil {
			return nil, err
		}
		fields = additional
	}
	return fields, nil
}

func nilInterfaceOrPointer(value reflect.Value) bool {
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return true
		}
		value = value.Elem()
	}
	return false
}

func mapFormFields(rv reflect.Value) ([]formField, error) {
	if rv.Type().Key().Kind() != reflect.String {
		return nil, fmt.Errorf("client: form map keys must be strings, got %s", rv.Type().Key())
	}
	keys := rv.MapKeys()
	sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })

	var fields []formField
	for _, key := range keys {
		additional, err := appendFormValue(fields, key.String(), rv.MapIndex(key))
		if err != nil {
			return nil, err
		}
		fields = additional
	}
	return fields, nil
}

func appendFormValue(fields []formField, name string, value reflect.Value) ([]formField, error) {
	if nilInterfaceOrPointer(value) {
		return fields, nil
	}
	if value.IsValid() && value.CanInterface() {
		if option, ok := reflect.TypeAssert[FormValue](value); ok {
			inner, present := option.FormValue()
			if !present {
				return fields, nil
			}
			return appendFormValue(fields, name, reflect.ValueOf(inner))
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
				return appendFormValue(fields, name, reflect.ValueOf(inner))
			}
		}
	}
	if !value.IsValid() {
		return fields, nil
	}

	if value.Kind() == reflect.Slice || value.Kind() == reflect.Array {
		if value.Kind() == reflect.Slice && value.Type().Elem().Kind() == reflect.Uint8 {
			return append(fields, formField{name: name, value: value.Bytes(), file: true}), nil
		}
		for i := 0; i < value.Len(); i++ {
			var err error
			fields, err = appendFormValue(fields, name, value.Index(i))
			if err != nil {
				return nil, err
			}
		}
		return fields, nil
	}

	if value.Kind() == reflect.Struct {
		if value.Type() == reflect.TypeFor[time.Time]() {
			return append(fields, formField{name: name, value: value.Interface()}), nil
		}
		return nil, fmt.Errorf("client: nested form object %q is not supported", name)
	}
	if value.Kind() == reflect.Map {
		return nil, fmt.Errorf("client: nested form map %q is not supported", name)
	}
	return append(fields, formField{name: name, value: value.Interface()}), nil
}

func formFieldName(field reflect.StructField) (name string, omitEmpty, skip bool) {
	tag, ok := field.Tag.Lookup("form")
	if !ok {
		tag, ok = field.Tag.Lookup("json")
	}
	if !ok {
		return field.Name, false, false
	}
	if tag == "-," {
		return "-", false, false
	}
	parts := strings.Split(tag, ",")
	if parts[0] == "-" {
		return "", false, true
	}
	name = parts[0]
	if name == "" {
		name = field.Name
	}
	for _, option := range parts[1:] {
		if option == "omitempty" {
			omitEmpty = true
		}
	}
	return name, omitEmpty, false
}
