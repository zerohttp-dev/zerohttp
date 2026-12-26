package client

import (
	"bytes"
	"encoding"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/textproto"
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

// FormEncoding overrides how a form member serializes an array or byte
// value. Separator is empty when values repeat, and otherwise joins values
// with the separator. Base64 writes byte values as text instead of a file
// part, matching OpenAPI format byte.
type FormEncoding struct {
	Name        string
	Separator   string
	ContentType string
	Base64      bool
}

// FormBody encodes value as application/x-www-form-urlencoded data. Struct
// fields use their form or json tag for the member name. Slices repeat the
// member, nested objects and arrays become JSON text values, and absent or
// null optional values are omitted.
func FormBody(value any, encodings ...FormEncoding) ([]byte, error) {
	fields, err := formFields(value, encodings...)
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
// as file parts; other values are written as form fields, with nested objects
// and arrays encoded as JSON text. It returns the encoded body and the
// Content-Type header value.
func MultipartBody(value any, encodings ...FormEncoding) ([]byte, string, error) {
	fields, err := formFields(value, encodings...)
	if err != nil {
		return nil, "", err
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, field := range fields {
		if field.file {
			var part io.Writer
			if field.contentType == "" {
				created, err := writer.CreateFormFile(field.name, field.name)
				if err != nil {
					return nil, "", fmt.Errorf("client: create multipart file %q: %w", field.name, err)
				}
				part = created
			} else {
				if _, _, err := mime.ParseMediaType(field.contentType); err != nil {
					return nil, "", fmt.Errorf(
						"client: multipart file %q content type: %w", field.name, err,
					)
				}
				header := make(textproto.MIMEHeader)
				header.Set("Content-Disposition", fmt.Sprintf(
					"form-data; name=%q; filename=%q", field.name, field.name,
				))
				header.Set("Content-Type", field.contentType)
				created, err := writer.CreatePart(header)
				if err != nil {
					return nil, "", fmt.Errorf("client: create multipart file %q: %w", field.name, err)
				}
				part = created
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
	name        string
	value       any
	file        bool
	contentType string
}

func formFields(value any, encodings ...FormEncoding) ([]formField, error) {
	byName := make(map[string]FormEncoding, len(encodings))
	for _, encoding := range encodings {
		byName[encoding.Name] = encoding
	}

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
		return mapFormFields(rv, byName)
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
		var err error
		fields, err = appendFormValue(fields, name, field, byName[name])
		if err != nil {
			return nil, err
		}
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

func mapFormFields(rv reflect.Value, encodings map[string]FormEncoding) ([]formField, error) {
	if rv.Type().Key().Kind() != reflect.String {
		return nil, fmt.Errorf("client: form map keys must be strings, got %s", rv.Type().Key())
	}
	keys := rv.MapKeys()
	sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })

	var fields []formField
	for _, key := range keys {
		name := key.String()
		var err error
		fields, err = appendFormValue(fields, name, rv.MapIndex(key), encodings[name])
		if err != nil {
			return nil, err
		}
	}
	return fields, nil
}

func appendFormValue(
	fields []formField,
	name string,
	value reflect.Value,
	encoding FormEncoding,
) ([]formField, error) {
	if nilInterfaceOrPointer(value) {
		return fields, nil
	}
	if value.IsValid() && value.CanInterface() {
		if option, ok := reflect.TypeAssert[FormValue](value); ok {
			inner, present := option.FormValue()
			if !present {
				return fields, nil
			}
			return appendFormValue(fields, name, reflect.ValueOf(inner), encoding)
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
				return appendFormValue(fields, name, reflect.ValueOf(inner), encoding)
			}
		}
	}
	if !value.IsValid() {
		return fields, nil
	}
	if (value.Kind() == reflect.Map || value.Kind() == reflect.Slice) && value.IsNil() {
		return fields, nil
	}
	if value.Type() == reflect.TypeFor[json.RawMessage]() {
		return append(fields, formField{name: name, value: string(value.Bytes())}), nil
	}
	if data, ok := byteSequence(value); ok {
		if encoding.Base64 {
			return append(fields, formField{
				name: name, value: base64.StdEncoding.EncodeToString(data),
			}), nil
		}
		return append(fields, formField{
			name: name, value: data, file: true, contentType: encoding.ContentType,
		}), nil
	}

	if value.Kind() == reflect.Slice || value.Kind() == reflect.Array {
		if elem := value.Type().Elem(); elem != reflect.TypeFor[json.RawMessage]() && isByteSequenceType(elem) {
			for i := 0; i < value.Len(); i++ {
				element := value.Index(i)
				if element.Kind() == reflect.Slice && element.IsNil() {
					continue
				}
				data, ok := byteSequence(element)
				if !ok {
					continue
				}
				if encoding.Base64 {
					fields = append(fields, formField{
						name: name, value: base64.StdEncoding.EncodeToString(data),
					})
					continue
				}
				fields = append(fields, formField{
					name: name, value: data, file: true, contentType: encoding.ContentType,
				})
			}
			return fields, nil
		}
		if encoding.Separator != "" {
			parts := make([]string, 0, value.Len())
			for i := 0; i < value.Len(); i++ {
				element, err := appendFormElement(nil, name, value.Index(i))
				if err != nil {
					return nil, err
				}
				for _, field := range element {
					parts = append(parts, Value(field.value))
				}
			}
			return append(fields, formField{name: name, value: strings.Join(parts, encoding.Separator)}), nil
		}
		for i := 0; i < value.Len(); i++ {
			var err error
			fields, err = appendFormElement(fields, name, value.Index(i))
			if err != nil {
				return nil, err
			}
		}
		return fields, nil
	}

	if value.Kind() == reflect.Struct && value.Type() == reflect.TypeFor[time.Time]() {
		return append(fields, formField{name: name, value: value.Interface()}), nil
	}
	if formTextValue(value) {
		return append(fields, formField{name: name, value: value.Interface()}), nil
	}
	if value.Kind() == reflect.Struct || value.Kind() == reflect.Map {
		encoded, err := json.Marshal(value.Interface())
		if err != nil {
			return nil, fmt.Errorf("client: encode form value %q: %w", name, err)
		}
		return append(fields, formField{name: name, value: string(encoded)}), nil
	}
	return append(fields, formField{name: name, value: value.Interface()}), nil
}

func appendFormElement(fields []formField, name string, value reflect.Value) ([]formField, error) {
	if nilInterfaceOrPointer(value) {
		return fields, nil
	}
	if value.IsValid() && value.CanInterface() {
		if option, ok := reflect.TypeAssert[FormValue](value); ok {
			inner, present := option.FormValue()
			if !present {
				return fields, nil
			}
			return appendFormElement(fields, name, reflect.ValueOf(inner))
		}
	}
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return fields, nil
		}
		value = value.Elem()
	}
	if !value.IsValid() {
		return fields, nil
	}
	if (value.Kind() == reflect.Map || value.Kind() == reflect.Slice) && value.IsNil() {
		return fields, nil
	}
	if value.Kind() == reflect.Struct && value.Type() == reflect.TypeFor[time.Time]() {
		return append(fields, formField{name: name, value: value.Interface()}), nil
	}
	if formTextValue(value) {
		return append(fields, formField{name: name, value: value.Interface()}), nil
	}
	if value.Type() == reflect.TypeFor[json.RawMessage]() {
		return append(fields, formField{name: name, value: string(value.Bytes())}), nil
	}
	if data, ok := byteSequence(value); ok {
		return append(fields, formField{name: name, value: data, file: true}), nil
	}
	if value.Kind() == reflect.Struct || value.Kind() == reflect.Map ||
		value.Kind() == reflect.Slice || value.Kind() == reflect.Array {
		encoded, err := json.Marshal(value.Interface())
		if err != nil {
			return nil, fmt.Errorf("client: encode form value %q: %w", name, err)
		}
		return append(fields, formField{name: name, value: string(encoded)}), nil
	}
	return append(fields, formField{name: name, value: value.Interface()}), nil
}

func byteSequence(value reflect.Value) ([]byte, bool) {
	if value.Kind() != reflect.Slice && value.Kind() != reflect.Array {
		return nil, false
	}
	if value.Type().Elem().Kind() != reflect.Uint8 {
		return nil, false
	}
	if value.Kind() == reflect.Array {
		data := make([]byte, value.Len())
		for i := 0; i < value.Len(); i++ {
			// reflect.Copy requires identical element types, so a named byte
			// type such as [4]Octet must be converted element by element.
			data[i] = byte(value.Index(i).Uint()) //nolint:gosec // the element kind is uint8, so the value fits
		}
		return data, true
	}
	return value.Bytes(), true
}

func isByteSequenceType(t reflect.Type) bool {
	return (t.Kind() == reflect.Slice || t.Kind() == reflect.Array) && t.Elem().Kind() == reflect.Uint8
}

func formTextValue(value reflect.Value) bool {
	if value.Type().ConvertibleTo(reflect.TypeFor[time.Time]()) {
		return true
	}
	if !value.CanInterface() {
		return false
	}
	_, ok := value.Interface().(encoding.TextMarshaler)
	return ok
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
