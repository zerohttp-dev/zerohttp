package openapi

import (
	"bytes"
	"crypto/sha256"
	"encoding"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Type is a JSON Schema type. It encodes as a string when it holds one type
// and as an array when it holds several, which is how JSON Schema 2020-12
// expresses nullable types.
type Type []string

// JSON Schema type names.
const (
	TypeArray   = "array"
	TypeBoolean = "boolean"
	TypeInteger = "integer"
	TypeNull    = "null"
	TypeNumber  = "number"
	TypeObject  = "object"
	TypeString  = "string"
)

// MarshalJSON encodes a single type as a string and multiple types as an
// array. It uses a value receiver so non-addressable Type values still encode
// correctly; UnmarshalJSON must use a pointer receiver because it mutates.
func (t Type) MarshalJSON() ([]byte, error) {
	if len(t) == 1 {
		return json.Marshal(t[0])
	}
	return json.Marshal([]string(t))
}

// UnmarshalJSON accepts both the string and array forms. A null value decodes
// to a nil Type.
func (t *Type) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*t = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*t = Type{s}
		return nil
	}
	var a []string
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*t = Type(a)
	return nil
}

// Schema is a JSON Schema 2020-12 schema, the dialect used by OpenAPI 3.1.
type Schema struct {
	Ref string `json:"$ref,omitempty"`

	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Type        Type   `json:"type,omitempty"`
	Format      string `json:"format,omitempty"`
	Enum        []any  `json:"enum,omitempty"`
	Const       any    `json:"const,omitempty"`
	Default     any    `json:"default,omitempty"`
	Examples    []any  `json:"examples,omitempty"`
	Deprecated  bool   `json:"deprecated,omitempty"`
	ReadOnly    bool   `json:"readOnly,omitempty"`
	WriteOnly   bool   `json:"writeOnly,omitempty"`

	Minimum          *float64 `json:"minimum,omitempty"`
	Maximum          *float64 `json:"maximum,omitempty"`
	ExclusiveMinimum *float64 `json:"exclusiveMinimum,omitempty"`
	ExclusiveMaximum *float64 `json:"exclusiveMaximum,omitempty"`
	MultipleOf       *float64 `json:"multipleOf,omitempty"`

	MinLength *int   `json:"minLength,omitempty"`
	MaxLength *int   `json:"maxLength,omitempty"`
	Pattern   string `json:"pattern,omitempty"`

	ContentEncoding  string `json:"contentEncoding,omitempty"`
	ContentMediaType string `json:"contentMediaType,omitempty"`

	Items       *Schema `json:"items,omitempty"`
	MinItems    *int    `json:"minItems,omitempty"`
	MaxItems    *int    `json:"maxItems,omitempty"`
	UniqueItems bool    `json:"uniqueItems,omitempty"`

	Properties           map[string]*Schema `json:"properties,omitempty"`
	Required             []string           `json:"required,omitempty"`
	AdditionalProperties *Schema            `json:"additionalProperties,omitempty"`
	MinProperties        *int               `json:"minProperties,omitempty"`
	MaxProperties        *int               `json:"maxProperties,omitempty"`

	AllOf []*Schema `json:"allOf,omitempty"`
	AnyOf []*Schema `json:"anyOf,omitempty"`
	OneOf []*Schema `json:"oneOf,omitempty"`
	Not   *Schema   `json:"not,omitempty"`

	Discriminator *Discriminator `json:"discriminator,omitempty"`

	// Boolean holds a JSON Schema boolean schema. True allows any value and
	// false allows no value. It is nil for object schemas.
	Boolean *bool `json:"-"`

	// unrecognized holds JSON member names that Schema does not model. They are
	// recorded during decoding so client generation can reject unsupported
	// schema keywords instead of silently dropping them.
	unrecognized []string
}

// IsBoolean reports whether the schema is a JSON Schema boolean schema.
func (s *Schema) IsBoolean() bool {
	return s != nil && s.Boolean != nil
}

// IsTrue reports whether the schema is the boolean schema true.
func (s *Schema) IsTrue() bool {
	return s != nil && s.Boolean != nil && *s.Boolean
}

// IsFalse reports whether the schema is the boolean schema false.
func (s *Schema) IsFalse() bool {
	return s != nil && s.Boolean != nil && !*s.Boolean
}

// MarshalJSON encodes a boolean schema as a JSON boolean and every other
// schema as a JSON object.
func (s Schema) MarshalJSON() ([]byte, error) {
	if s.Boolean != nil {
		return json.Marshal(*s.Boolean)
	}
	type schemaAlias Schema
	return json.Marshal(schemaAlias(s))
}

// Discriminator selects a oneOf variant by the value of a property. Mapping
// maps discriminator values to schema references; when it is empty, the
// component name is used as the value.
type Discriminator struct {
	PropertyName string            `json:"propertyName"`
	Mapping      map[string]string `json:"mapping,omitempty"`
}

// UnmarshalJSON decodes a schema and keeps numbers exact. Using json.Number for
// untyped fields such as Enum preserves integers that do not fit in a float64,
// so generated constants do not silently change value.
func (s *Schema) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && (trimmed[0] == 't' || trimmed[0] == 'f') {
		var value bool
		if err := json.Unmarshal(trimmed, &value); err != nil {
			return err
		}
		*s = Schema{Boolean: &value}
		return nil
	}

	type schemaAlias Schema
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var decoded schemaAlias
	if err := dec.Decode(&decoded); err != nil {
		return err
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(data, &members); err != nil {
		return err
	}
	for name := range members {
		if schemaJSONFields[name] || ignoredSchemaKeyword(name) {
			continue
		}
		decoded.unrecognized = append(decoded.unrecognized, name)
	}
	sort.Strings(decoded.unrecognized)
	*s = Schema(decoded)
	return nil
}

var schemaJSONFields = func() map[string]bool {
	fields := make(map[string]bool)
	typ := reflect.TypeFor[Schema]()
	for field := range typ.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name != "" && name != "-" {
			fields[name] = true
		}
	}
	return fields
}()

func ignoredSchemaKeyword(name string) bool {
	switch name {
	case "$schema", "$comment", "xml", "externalDocs", "example":
		return true
	}
	return len(name) >= 2 && (name[0] == 'x' || name[0] == 'X') && name[1] == '-'
}

// UnrecognizedKeywords returns JSON member names that this Schema does not
// model. Extension members (x-*) and unmodeled annotations such as $comment,
// $schema, xml, externalDocs, and example are not reported.
func (s *Schema) UnrecognizedKeywords() []string {
	if s == nil || len(s.unrecognized) == 0 {
		return nil
	}
	return slices.Clone(s.unrecognized)
}

var (
	timeType           = reflect.TypeFor[time.Time]()
	durationType       = reflect.TypeFor[time.Duration]()
	rawMessageType     = reflect.TypeFor[json.RawMessage]()
	ipType             = reflect.TypeFor[net.IP]()
	urlType            = reflect.TypeFor[url.URL]()
	textMarshalerType  = reflect.TypeFor[encoding.TextMarshaler]()
	jsonMarshalerType  = reflect.TypeFor[json.Marshaler]()
	schemaProviderType = reflect.TypeFor[SchemaProvider]()
	stringType         = reflect.TypeFor[string]()
)

// SchemaSet builds JSON Schemas and collects named component schemas.
// It is not safe for concurrent use.
type SchemaSet struct {
	byType  map[reflect.Type]string
	byName  map[string]reflect.Type
	schemas map[string]*Schema

	// refs tracks every generated $ref schema by component name so that the
	// references can be rewritten if a component is renamed after a name
	// collision. contested records names that a collision has claimed
	// permanently; those names are never assigned again.
	refs      map[string][]*Schema
	contested map[string]bool

	// registered holds schemas supplied with [SchemaSet.Register] and schemas
	// returned by [SchemaProvider] implementations. They are checked before
	// reflection-based generation so custom wire types can describe their JSON
	// shape.
	registered map[reflect.Type]*Schema
}

// NewSchemaSet returns an empty SchemaSet.
func NewSchemaSet() *SchemaSet {
	return &SchemaSet{
		byType:     make(map[reflect.Type]string),
		byName:     make(map[string]reflect.Type),
		schemas:    make(map[string]*Schema),
		refs:       make(map[string][]*Schema),
		contested:  make(map[string]bool),
		registered: make(map[reflect.Type]*Schema),
	}
}

// SchemaProvider is implemented by types that control their JSON encoding and
// can describe that encoding as a JSON Schema. SchemaSet checks for this
// interface before its reflection-based rules, so it takes precedence over the
// unconstrained schema normally used for json.Marshaler types.
//
// OpenAPISchema must be safe to call on a zero value of the type, must not
// return nil, and must not depend on the SchemaSet. Use [SchemaSet.Register]
// for schemas that need references to other components.
type SchemaProvider interface {
	OpenAPISchema() *Schema
}

// Register associates schema with the Go type t. It takes precedence over
// [SchemaProvider] and over reflection-based generation.
//
// A pointer type is registered through its element type, so pointer fields
// still gain nullability from the normal pointer rules. Registering the same
// type again replaces the earlier schema and updates its component.
//
// For named types the schema becomes a component and references are returned
// as $ref. Anonymous types use the schema inline. The schema is stored as
// given; callers must not mutate it after registration. References inside a
// registered schema are emitted as written and are not rewritten if a
// component is later renamed by collision handling. Register panics when t or
// schema is nil.
func (s *SchemaSet) Register(t reflect.Type, schema *Schema) {
	if t == nil {
		panic("openapi: Register called with a nil type")
	}
	if schema == nil {
		panic("openapi: Register called with a nil schema")
	}
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if s.registered == nil {
		s.registered = make(map[reflect.Type]*Schema)
	}
	s.registered[t] = schema
	if name, ok := s.byType[t]; ok {
		s.schemas[name] = schema
	}
}

// Schemas returns the component schemas collected so far, keyed by name.
func (s *SchemaSet) Schemas() map[string]*Schema {
	return s.schemas
}

// AddComponent registers a named component schema and returns a reference to
// it. It is intended for shared schemas that are not derived from Go types.
// Registering the same name again replaces the schema.
func (s *SchemaSet) AddComponent(name string, schema *Schema) *Schema {
	s.byName[name] = nil
	s.schemas[name] = schema
	return &Schema{Ref: Ref(name)}
}

// Schema returns the JSON Schema for t. Named struct types are registered as
// components and returned as a $ref; anonymous structs are inlined.
func (s *SchemaSet) Schema(t reflect.Type) (*Schema, error) {
	if t == nil {
		return nil, fmt.Errorf("openapi: nil type")
	}
	return s.schema(t)
}

// SchemaOf is a convenience wrapper around [SchemaSet.Schema] that accepts a
// value instead of a reflect.Type.
func (s *SchemaSet) SchemaOf(v any) (*Schema, error) {
	if v == nil {
		return nil, fmt.Errorf("openapi: nil value")
	}
	return s.schema(reflect.TypeOf(v))
}

func (s *SchemaSet) schema(t reflect.Type) (*Schema, error) {
	// Pointers are handled before the registration checks so that pointers to
	// registered or special types gain nullability. The element schema decides
	// how a non-nil value encodes.
	if t.Kind() == reflect.Pointer {
		return s.pointerSchema(t)
	}

	if schema, ok := s.registered[t]; ok {
		return s.registeredSchema(t, schema)
	}
	if provider, ok := schemaProviderFor(t); ok {
		schema := provider.OpenAPISchema()
		if schema == nil {
			return nil, fmt.Errorf("openapi: %s OpenAPISchema returned nil", t)
		}
		if s.registered == nil {
			s.registered = make(map[reflect.Type]*Schema)
		}
		s.registered[t] = schema
		return s.registeredSchema(t, schema)
	}

	switch t {
	case timeType:
		return &Schema{Type: Type{TypeString}, Format: "date-time"}, nil
	case durationType:
		return &Schema{Type: Type{TypeInteger}, Format: "int64"}, nil
	case rawMessageType:
		return &Schema{}, nil
	case ipType:
		return &Schema{Type: Type{TypeString}, Format: "ip"}, nil
	case urlType:
		return &Schema{Type: Type{TypeString}, Format: "uri"}, nil
	}

	// Types that control their own JSON encoding can produce any JSON value,
	// so their schema is unconstrained. This check must come before the
	// TextMarshaler check because encoding/json prefers MarshalJSON.
	if t.Implements(jsonMarshalerType) || reflect.PointerTo(t).Implements(jsonMarshalerType) {
		return &Schema{}, nil
	}

	// Named non-struct types that implement encoding.TextMarshaler are
	// encoded as strings (for example, a UUID type backed by [16]byte).
	if t.Kind() != reflect.Struct &&
		(t.Implements(textMarshalerType) || reflect.PointerTo(t).Implements(textMarshalerType)) {
		return &Schema{Type: Type{TypeString}}, nil
	}

	switch t.Kind() {
	case reflect.Bool:
		return &Schema{Type: Type{TypeBoolean}}, nil
	case reflect.String:
		return &Schema{Type: Type{TypeString}}, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return integerSchema(t, false), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return integerSchema(t, true), nil
	case reflect.Float32:
		return &Schema{Type: Type{TypeNumber}, Format: "float"}, nil
	case reflect.Float64:
		return &Schema{Type: Type{TypeNumber}, Format: "double"}, nil
	case reflect.Slice:
		return s.sliceSchema(t)
	case reflect.Array:
		return s.arraySchema(t)
	case reflect.Map:
		return s.mapSchema(t)
	case reflect.Interface:
		return &Schema{}, nil
	case reflect.Struct:
		if t.Implements(textMarshalerType) || reflect.PointerTo(t).Implements(textMarshalerType) {
			return &Schema{Type: Type{TypeString}}, nil
		}
		if t.Name() != "" {
			return s.ref(t)
		}
		return s.structSchema(t)
	default:
		return nil, fmt.Errorf("openapi: unsupported type %s", t)
	}
}

// registeredSchema returns the schema for an explicitly registered type.
// Named types become components and are referenced; anonymous types use the
// schema inline.
func (s *SchemaSet) registeredSchema(t reflect.Type, schema *Schema) (*Schema, error) {
	if t.Name() == "" {
		return schema, nil
	}
	if name, ok := s.byType[t]; ok {
		s.schemas[name] = schema
		return s.componentRef(name), nil
	}

	name, err := s.componentName(t)
	if err != nil {
		return nil, err
	}
	s.byType[t] = name
	s.schemas[name] = schema
	return s.componentRef(name), nil
}

// schemaProviderFor returns the schema provider implemented by t, if any. A
// pointer receiver is usable through a newly allocated zero value. Interface
// types are skipped because their zero value is nil and calling a method on it
// would panic.
func schemaProviderFor(t reflect.Type) (SchemaProvider, bool) {
	if t.Kind() == reflect.Interface {
		return nil, false
	}
	if t.Implements(schemaProviderType) {
		return reflect.TypeAssert[SchemaProvider](reflect.Zero(t))
	}
	if reflect.PointerTo(t).Implements(schemaProviderType) {
		return reflect.TypeAssert[SchemaProvider](reflect.New(t))
	}
	return nil, false
}

func integerSchema(t reflect.Type, unsigned bool) *Schema {
	schema := &Schema{Type: Type{TypeInteger}}
	switch t.Kind() {
	case reflect.Int8, reflect.Int16, reflect.Int32, reflect.Uint8, reflect.Uint16:
		schema.Format = "int32"
	default:
		schema.Format = "int64"
	}
	if unsigned {
		zero := 0.0
		schema.Minimum = &zero
	}
	return schema
}

func (s *SchemaSet) pointerSchema(t reflect.Type) (*Schema, error) {
	elem, err := s.schema(t.Elem())
	if err != nil {
		return nil, err
	}
	if elem.Ref != "" {
		return &Schema{AnyOf: []*Schema{elem, {Type: Type{TypeNull}}}}, nil
	}
	out := *elem
	if len(out.Type) == 0 {
		// An untyped schema already permits null.
		return &out, nil
	}
	if slices.Contains(out.Type, TypeNull) {
		return &out, nil
	}
	out.Type = append(append(Type{}, out.Type...), TypeNull)
	return &out, nil
}

func (s *SchemaSet) sliceSchema(t reflect.Type) (*Schema, error) {
	// A nil slice encodes as JSON null.
	if t.Elem().Kind() == reflect.Uint8 {
		return &Schema{Type: Type{TypeString, TypeNull}, Format: "byte"}, nil
	}
	items, err := s.schema(t.Elem())
	if err != nil {
		return nil, err
	}
	return &Schema{Type: Type{TypeArray, TypeNull}, Items: items}, nil
}

func (s *SchemaSet) arraySchema(t reflect.Type) (*Schema, error) {
	items, err := s.schema(t.Elem())
	if err != nil {
		return nil, err
	}
	if t.Elem().Kind() == reflect.Uint8 {
		// [N]byte is encoded as an array of numbers, not as a base64 string.
		zero, m := 0.0, 255.0
		items.Minimum = &zero
		items.Maximum = &m
	}
	n := t.Len()
	minItems, maxItems := n, n
	return &Schema{
		Type:     Type{TypeArray},
		Items:    items,
		MinItems: &minItems,
		MaxItems: &maxItems,
	}, nil
}

func (s *SchemaSet) mapSchema(t reflect.Type) (*Schema, error) {
	if !isJSONKeyType(t.Key()) {
		return nil, fmt.Errorf("openapi: unsupported map key type %s", t.Key())
	}
	value, err := s.schema(t.Elem())
	if err != nil {
		return nil, err
	}
	// A nil map encodes as JSON null.
	return &Schema{Type: Type{TypeObject, TypeNull}, AdditionalProperties: value}, nil
}

// isJSONKeyType reports whether encoding/json can use t as a map key.
func isJSONKeyType(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.String,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return true
	default:
		return t.Implements(textMarshalerType) || reflect.PointerTo(t).Implements(textMarshalerType)
	}
}

func (s *SchemaSet) ref(t reflect.Type) (*Schema, error) {
	if name, ok := s.byType[t]; ok {
		return s.componentRef(name), nil
	}

	name, err := s.componentName(t)
	if err != nil {
		return nil, err
	}
	s.byType[t] = name
	// Register a placeholder before building the schema so recursive fields
	// resolve to this component instead of recursing forever.
	s.schemas[name] = &Schema{}

	schema, err := s.structSchema(t)
	if err != nil {
		delete(s.byType, t)
		delete(s.byName, name)
		delete(s.schemas, name)
		return nil, err
	}

	s.schemas[name] = schema
	return s.componentRef(name), nil
}

// componentRef returns a tracked $ref to name. Tracking lets [SchemaSet]
// rewrite references if a later registration renames the component.
func (s *SchemaSet) componentRef(name string) *Schema {
	ref := &Schema{Ref: Ref(name)}
	s.refs[name] = append(s.refs[name], ref)
	return ref
}

// componentName returns the component name for t. Types without a collision
// use their bare type name; instantiated generic types use their origin type
// name and shortened type arguments. A collision on that name renames both
// participants (using package-qualified names when they differ, hash-derived
// names when they do not), so names depend only on the registered types,
// never on the order they were registered.
func (s *SchemaSet) componentName(t reflect.Type) (string, error) {
	base := componentBaseName(t)
	if base == "" {
		base = "Schema"
	}

	if !s.contested[base] {
		existing, taken := s.byName[base]
		switch {
		case !taken || existing == t:
			s.byName[base] = t
			return base, nil
		case existing == nil:
			// A manually added component owns the name; leave it in place and
			// fall back to other names for generated types.
			s.contested[base] = true
		default:
			return s.contestBase(existing, t, base)
		}
	}

	qualified := qualifiedComponentName(t, base)
	if qualified != base && !s.contested[qualified] {
		existing, taken := s.byName[qualified]
		switch {
		case !taken || existing == t:
			s.byName[qualified] = t
			return qualified, nil
		case existing == nil:
			s.contested[qualified] = true
		default:
			return s.contestName(existing, t, qualified, base)
		}
	}

	return s.hashedComponentName(t, base)
}

// contestBase resolves a collision on the bare type name. Both types move to
// package-qualified names when those are distinct and available. Otherwise
// both get hash-derived names.
func (s *SchemaSet) contestBase(existing, t reflect.Type, base string) (string, error) {
	s.contested[base] = true

	existingName := qualifiedComponentName(existing, base)
	newName := qualifiedComponentName(t, base)
	if existingName == newName && existingName != base {
		// Both types share a package name, so the qualified name is a
		// contested identity in its own right. Never assign it later.
		s.contested[existingName] = true
	}
	if existingName != newName &&
		!s.contested[existingName] && !s.contested[newName] &&
		s.available(existingName, existing) && s.available(newName, t) {
		s.rename(existing, base, existingName)
		s.byName[newName] = t
		return newName, nil
	}

	return s.contestName(existing, t, base, base)
}

// contestName gives both the current owner of name and t hash-derived names.
// The contested name is never assigned again.
func (s *SchemaSet) contestName(existing, t reflect.Type, name, base string) (string, error) {
	s.contested[name] = true

	existingName, err := s.hashedComponentName(existing, base)
	if err != nil {
		return "", err
	}
	s.rename(existing, name, existingName)
	return s.hashedComponentName(t, base)
}

// available reports whether name can be assigned to t.
func (s *SchemaSet) available(name string, t reflect.Type) bool {
	existing, taken := s.byName[name]
	return !taken || existing == t
}

// qualifiedComponentName returns the package-qualified component name for t.
func qualifiedComponentName(t reflect.Type, base string) string {
	pkg := sanitizeComponentName(packageName(t.PkgPath()))
	if pkg == "" {
		return base
	}
	return pkg + "." + base
}

// hashedComponentName returns a name derived from the full type identity and
// reserves it. The hash makes the name independent of registration order and
// of other packages that share a package name.
func (s *SchemaSet) hashedComponentName(t reflect.Type, base string) (string, error) {
	// Type.String uses the package name, which is not unique across packages,
	// so include the full import path in the hash input.
	sum := sha256.Sum256([]byte(t.PkgPath() + "|" + t.String()))
	name := fmt.Sprintf("%s_%x", qualifiedComponentName(t, base), sum[:8])
	if existing, taken := s.byName[name]; (taken && existing != t) || s.contested[name] {
		return "", fmt.Errorf("openapi: component name %q collides for %s", name, t)
	}
	s.byName[name] = t
	return name, nil
}

// rename moves the component registered under oldName to newName and updates
// every generated reference to it.
func (s *SchemaSet) rename(t reflect.Type, oldName, newName string) {
	delete(s.byName, oldName)
	s.byName[newName] = t
	s.byType[t] = newName

	if schema, ok := s.schemas[oldName]; ok {
		delete(s.schemas, oldName)
		s.schemas[newName] = schema
	}
	if refs, ok := s.refs[oldName]; ok {
		for _, ref := range refs {
			ref.Ref = Ref(newName)
		}
		delete(s.refs, oldName)
		s.refs[newName] = append(s.refs[newName], refs...)
	}
}

func (s *SchemaSet) structSchema(t reflect.Type) (*Schema, error) {
	schema := &Schema{
		Type:       Type{TypeObject},
		Properties: make(map[string]*Schema),
	}

	required, err := s.addFields(schema, t, map[reflect.Type]bool{t: true})
	if err != nil {
		return nil, err
	}
	if len(required) > 0 {
		schema.Required = required
	}
	if len(schema.Properties) == 0 {
		schema.Properties = nil
	}
	return schema, nil
}

// addFields adds the JSON fields of t to schema, flattening embedded structs
// the same way encoding/json does. visited guards against pointer-embedding
// cycles.
func (s *SchemaSet) addFields(schema *Schema, t reflect.Type, visited map[reflect.Type]bool) ([]string, error) {
	var required []string

	for field := range t.Fields() {
		name, opts := parseJSONTag(field.Tag.Get("json"))
		if name == "-" {
			continue
		}

		ft := field.Type
		if ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		isEmbeddedStruct := field.Anonymous && ft.Kind() == reflect.Struct

		// encoding/json promotes embedded structs even when the embedded type
		// itself is unexported, whether or not the field has a JSON name.
		if field.PkgPath != "" && !isEmbeddedStruct {
			continue
		}

		if isEmbeddedStruct && name == "" {
			if visited[ft] {
				continue
			}
			visited[ft] = true
			embedded, err := s.addFields(schema, ft, visited)
			if err != nil {
				return nil, err
			}
			required = append(required, embedded...)
			continue
		}

		if name == "" {
			name = field.Name
		}

		fieldSchema, err := s.schema(field.Type)
		if err != nil {
			return nil, fmt.Errorf("field %s: %w", field.Name, err)
		}

		validateTag := field.Tag.Get("validate")
		if opts["string"] {
			// The field is encoded as a JSON string regardless of its Go type.
			fieldSchema = &Schema{Type: Type{TypeString}}
			applyValidation(fieldSchema, stringType, validateTag)
		} else {
			applyValidation(fieldSchema, field.Type, validateTag)
		}

		if doc := field.Tag.Get("doc"); doc != "" {
			fieldSchema.Description = doc
		}
		if exampleTag, ok := field.Tag.Lookup("example"); ok {
			exampleType := field.Type
			if opts["string"] {
				exampleType = stringType
			}
			example, err := s.exampleValue(exampleType, exampleTag)
			if err != nil {
				// Examples are documentation only. Tags written for another
				// tool must not prevent document generation.
				example = exampleTag
			}
			fieldSchema.Examples = []any{example}
		}

		schema.Properties[name] = fieldSchema
		if validationHas(validateTag, "required") {
			required = append(required, name)
		}
	}

	return required, nil
}

// parseJSONTag splits a json struct tag into its name and options.
func parseJSONTag(tag string) (string, map[string]bool) {
	if tag == "" {
		return "", nil
	}
	parts := strings.Split(tag, ",")
	opts := make(map[string]bool, len(parts)-1)
	for _, opt := range parts[1:] {
		opts[opt] = true
	}
	return parts[0], opts
}

// componentBaseName returns the base component name for t. Instantiated
// generic types are named after their origin type and shortened type
// arguments, so DataResponse[go.example.com/api.Widget] becomes
// DataResponse_Widget instead of embedding an import path in the component
// name. Distinct instantiations that reduce to the same base are separated by
// the usual collision handling.
func componentBaseName(t reflect.Type) string {
	name := t.Name()
	if !strings.ContainsRune(name, '[') {
		return sanitizeComponentName(name)
	}
	return sanitizeInstantiationName(shortenTypeQualifiers(name))
}

// shortenTypeQualifiers removes package qualifiers from a type name, leaving
// only the bare type name. reflect renders the type arguments of an
// instantiated generic type with their full import paths, so
// "DataResponse[go.example.com/api.Widget]" becomes
// "DataResponse[Widget]".
func shortenTypeQualifiers(name string) string {
	out := make([]byte, 0, len(name))
	for i := 0; i < len(name); i++ {
		if name[i] != '.' {
			out = append(out, name[i])
			continue
		}
		// A dot separates a package qualifier from the type name. Import paths
		// contain dots of their own, so remove every qualifier byte back to the
		// nearest type delimiter.
		j := len(out)
		for j > 0 && isQualifierByte(out[j-1]) {
			j--
		}
		out = out[:j]
	}
	return string(out)
}

// isQualifierByte reports whether c can appear in a package path or package
// name that qualifies a type name. Bytes at or above 0x80 are accepted so
// identifiers containing non-ASCII letters keep their full qualifier.
func isQualifierByte(c byte) bool {
	switch {
	case c >= 0x80, c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	case c == '_', c == '.', c == '-', c == '/', c == '~':
		return true
	default:
		return false
	}
}

// sanitizeInstantiationName converts a shortened generic type name into a
// component name. Type punctuation becomes a single underscore separator, so
// "testBox[map[string]Widget]" becomes "testBox_map_string_Widget".
func sanitizeInstantiationName(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	separator := false
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '-' {
			if separator && b.Len() > 0 {
				b.WriteByte('_')
			}
			separator = false
			b.WriteRune(r)
			continue
		}
		separator = true
	}
	return b.String()
}

func sanitizeComponentName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

func packageName(path string) string {
	if i := strings.LastIndex(path, "/"); i >= 0 {
		return path[i+1:]
	}
	return path
}
