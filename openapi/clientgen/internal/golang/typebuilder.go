package golang

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

type typeKind int

const (
	typeStruct typeKind = iota
	typeDefined
	typeAlias
	typeUnion
	typeResult
	typeFailure
)

type unionIR struct {
	Interface        string
	Marker           string
	Discriminator    string
	DiscriminatorTag string
	Variants         []unionVariantIR
	Raw              bool
}

type unionVariantIR struct {
	Type  string
	Value string
}

type resultIR struct {
	Headers     []resultHeaderIR
	Statuses    []resultStatusIR
	Paginated   bool
	NotModified bool
	RateLimited bool
}

type resultHeaderIR struct {
	Name  string
	Field string
	Type  string
	Parse string
	Doc   string
}

type resultStatusIR struct {
	Code  string
	Field string
	Type  string
	Kind  engine.ResponseKind
	Doc   string
}

type typeIR struct {
	Name            string
	Doc             string
	Kind            typeKind
	Fields          []fieldIR
	Underlying      string
	Enum            []enumValue
	AdditionalField string
	AdditionalType  string
	Union           *unionIR
	Result          *resultIR
	Failure         *failureIR
}

type enumValue struct {
	Name    string
	Literal string
}

type fieldIR struct {
	Name     string
	Type     string
	Tag      string
	Doc      string
	JSONName string
	Optional bool
}

type goNameKey struct {
	component string
	direction engine.Direction
}

type typeBuilder struct {
	components map[string]*openapi.Schema
	allowAny   bool

	goNames  map[goNameKey]string
	names    map[string]string
	types    map[string]*typeIR
	filling  map[goNameKey]bool
	reserved map[goNameKey]string
	usage    map[string]engine.ComponentUsage
	variants map[string]bool
}

func newTypeBuilder(components map[string]*openapi.Schema, allowAny bool) *typeBuilder {
	b := &typeBuilder{
		components: components,
		allowAny:   allowAny,
		goNames:    make(map[goNameKey]string),
		names:      make(map[string]string),
		types:      make(map[string]*typeIR),
		filling:    make(map[goNameKey]bool),
		reserved:   make(map[goNameKey]string),
	}

	for _, name := range []string{"Client", "NewClient", "DefaultBaseURL"} {
		b.names[name] = "the generated client API"
	}

	return b
}

// configureDirections records component usage and reserves the Go names of
// directional variants before any type is built.
func (b *typeBuilder) configureDirections(usage map[string]engine.ComponentUsage, variants map[string]bool) error {
	b.usage = usage
	b.variants = variants

	names := make([]string, 0, len(b.components))
	for name := range b.components {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, component := range names {
		base := engine.GoExported(component)
		if variants[component] {
			if err := b.reserveTypeName(base+"Input", "component "+component+" input"); err != nil {
				return err
			}
			if err := b.reserveTypeName(base+"Output", "component "+component+" output"); err != nil {
				return err
			}
			b.reserved[goNameKey{component: component, direction: engine.DirInput}] = base + "Input"
			b.reserved[goNameKey{component: component, direction: engine.DirOutput}] = base + "Output"
			continue
		}
		if err := b.reserveTypeName(base, "component "+component); err != nil {
			return err
		}
		b.reserved[goNameKey{component: component, direction: engine.DirNone}] = base
	}
	return nil
}

func (b *typeBuilder) reserveTypeName(name, source string) error {
	if existing, exists := b.names[name]; exists {
		return fmt.Errorf(
			"clientgen: %s maps to Go type %q, which is already used by %s",
			source, name, existing,
		)
	}
	b.names[name] = source
	return nil
}

// buildDirection reports the field-filtering direction for a component that
// does not have Input and Output variants.
func (b *typeBuilder) buildDirection(component string) engine.Direction {
	if b.variants[component] {
		return engine.DirNone
	}
	usage := b.usage[component]
	switch {
	case usage.Input && !usage.Output:
		return engine.DirInput
	case usage.Output && !usage.Input:
		return engine.DirOutput
	default:
		return engine.DirNone
	}
}

func (b *typeBuilder) nameKey(component string, dir engine.Direction) (goNameKey, error) {
	if !b.variants[component] {
		return goNameKey{component: component, direction: engine.DirNone}, nil
	}
	if dir != engine.DirInput && dir != engine.DirOutput {
		return goNameKey{}, fmt.Errorf(
			"clientgen: component %q is used in both directions and requires an input or output context",
			component,
		)
	}
	return goNameKey{component: component, direction: dir}, nil
}

// reserveComponents claims every component's Go name before inline schemas are
// built. Without this, an inline type or enum constant could take a component's
// name first and make generation depend on traversal order.
func (b *typeBuilder) reserveComponents() error {
	names := make([]string, 0, len(b.components))
	for name := range b.components {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, component := range names {
		goName := engine.GoExported(component)
		if source, exists := b.names[goName]; exists {
			return fmt.Errorf(
				"clientgen: component %q maps to Go type %q, which is already used by %s",
				component, goName, source,
			)
		}
		b.names[goName] = "component " + component
	}
	return nil
}

// ensureNamed returns the Go type name for a component and generates the type
// definition. The component name is reserved before its fields are built, so
// recursive references resolve to the same type.
//
//nolint:unparam // ptr mirrors ensureNamedDir and varies in tests.
func (b *typeBuilder) ensureNamed(component, ptr string) (string, error) {
	return b.ensureNamedDir(component, ptr, engine.DirNone)
}

func (b *typeBuilder) ensureNamedDir(component, ptr string, dir engine.Direction) (string, error) {
	key, err := b.nameKey(component, dir)
	if err != nil {
		return "", err
	}
	if name, ok := b.goNames[key]; ok {
		return name, nil
	}

	schema, ok := b.components[component]
	if !ok || schema == nil {
		return "", fmt.Errorf("clientgen: %s: reference to missing component %q", ptr, component)
	}

	var goName string
	if reserved, ok := b.reserved[key]; ok {
		goName = reserved
	} else {
		goName = engine.GoExported(component)
		switch key.direction {
		case engine.DirInput:
			goName += "Input"
		case engine.DirOutput:
			goName += "Output"
		}
		if source, exists := b.names[goName]; exists {
			return "", fmt.Errorf(
				"clientgen: %s: component %q maps to Go type %q, which is already used by %s",
				ptr, component, goName, source,
			)
		}
		b.names[goName] = "component " + component
	}
	b.goNames[key] = goName

	def := &typeIR{Name: goName}
	b.types[goName] = def
	fillDir := key.direction
	if !b.variants[component] {
		fillDir = b.buildDirection(component)
	}
	b.filling[key] = true
	err = b.fillNamed(def, schema, ptr, fillDir)
	delete(b.filling, key)
	if err != nil {
		return "", err
	}
	return goName, nil
}

func (b *typeBuilder) fillNamed(def *typeIR, schema *openapi.Schema, ptr string, dir engine.Direction) error {
	if len(schema.AllOf) > 0 {
		merged, err := engine.MergeAllOf(schema, b.components, ptr)
		if err != nil {
			return err
		}
		schema = merged
	}
	def.Doc = schema.Description

	if schema.Ref != "" {
		if len(schema.Enum) > 0 {
			return fmt.Errorf("clientgen: %s: enums next to $ref are not supported", ptr)
		}
		targetComponent, err := engine.ComponentNameFromRef(schema.Ref)
		if err != nil {
			return err
		}
		targetKey, err := b.nameKey(targetComponent, dir)
		if err != nil {
			return err
		}
		if b.filling[targetKey] {
			return fmt.Errorf(
				"clientgen: %s: alias cycle through component %q is not supported",
				ptr, targetComponent,
			)
		}
		target, err := b.ensureRefDir(schema.Ref, ptr, dir)
		if err != nil {
			return err
		}
		def.Kind = typeAlias
		def.Underlying = target
		return nil
	}
	if len(schema.OneOf) > 0 {
		return b.buildUnion(def, schema, ptr, dir)
	}
	if schema.Boolean != nil {
		if !*schema.Boolean {
			return fmt.Errorf("clientgen: %s: false schemas are not supported", ptr)
		}
		def.Kind = typeAlias
		def.Underlying = "json.RawMessage"
		return nil
	}
	if len(schema.AnyOf) > 0 && !engine.NullableAnyOf(schema) {
		b.setRawUnion(def)
		return nil
	}

	base, nullable, err := b.unwrapNullable(schema, ptr)
	if err != nil {
		return err
	}
	if nullable {
		return fmt.Errorf("clientgen: %s: nullable component schemas are not supported", ptr)
	}
	schema = base

	types := b.effectiveTypes(schema)
	if len(types) == 0 {
		if len(schema.Enum) > 0 && !b.allowAny {
			return fmt.Errorf("clientgen: %s: enum schema has no type", ptr)
		}
		underlying, err := b.unconstrained(ptr)
		if err != nil {
			return err
		}
		def.Kind = typeAlias
		def.Underlying = underlying
		return nil
	}
	if len(types) > 1 {
		b.setRawUnion(def)
		return nil
	}
	if len(schema.Enum) > 0 && !enumKindSupported(types[0]) {
		return fmt.Errorf("clientgen: %s: enums on %q are not supported", ptr, types[0])
	}

	switch types[0] {
	case openapi.TypeObject:
		if len(schema.Properties) > 0 || schema.AdditionalProperties.IsFalse() {
			return b.buildStruct(def, schema, ptr, dir)
		}
		if schema.AdditionalProperties != nil {
			valueType, err := b.additionalValueType(
				schema.AdditionalProperties,
				def.Name+"Value",
				ptr+"/additionalProperties",
				dir,
			)
			if err != nil {
				return err
			}
			def.Kind = typeDefined
			def.Underlying = "map[string]" + valueType
			return nil
		}
		def.Kind = typeDefined
		def.Underlying = "map[string]any"
		return nil

	case openapi.TypeArray:
		itemType := "any"
		if schema.Items != nil {
			itemType, err = b.goTypeDir(schema.Items, def.Name+"Item", ptr+"/items", dir)
			if err != nil {
				return err
			}
		}
		def.Kind = typeDefined
		def.Underlying = "[]" + itemType
		return nil

	case openapi.TypeString, openapi.TypeInteger, openapi.TypeNumber, openapi.TypeBoolean:
		underlying, err := b.primitiveType(schema, ptr)
		if err != nil {
			return err
		}
		if len(schema.Enum) > 0 {
			// Enum values must be Go constants, so use the schema's JSON
			// primitive rather than a non-constant runtime type such as
			// time.Time.
			underlying, err = enumPrimitiveType(schema, ptr)
			if err != nil {
				return err
			}
			values, err := b.buildEnum(def.Name, underlying, schema.Enum, ptr)
			if err != nil {
				return err
			}
			def.Enum = values
		}
		def.Kind = typeDefined
		if len(schema.Enum) == 0 && underlying == "time.Time" {
			// A defined type does not inherit time.Time's JSON methods, so
			// use an alias to keep RFC 3339 encoding.
			def.Kind = typeAlias
		}
		def.Underlying = underlying
		return nil

	default:
		return fmt.Errorf("clientgen: %s: unsupported type %q", ptr, types[0])
	}
}

// goType returns the Go type for a schema. Inline objects are registered as
// package types and referenced by name.
func (b *typeBuilder) goType(schema *openapi.Schema, hint, ptr string) (string, error) {
	return b.goTypeDir(schema, hint, ptr, engine.DirNone)
}

func (b *typeBuilder) goTypeDir(
	schema *openapi.Schema,
	hint, ptr string,
	dir engine.Direction,
) (string, error) {
	t, nullable, err := b.goTypeDirNullable(schema, hint, ptr, dir)
	if err != nil {
		return "", err
	}
	if nullable {
		return applyNullable(t), nil
	}
	return t, nil
}

// goTypeDirNullable returns the base Go type and whether the schema accepts
// null. Callers that wrap the type in zhclient.Optional use the base type so
// the wrapper owns nullability, while pointers introduced to break recursive
// references remain intact.
func (b *typeBuilder) goTypeDirNullable(
	schema *openapi.Schema,
	hint, ptr string,
	dir engine.Direction,
) (string, bool, error) {
	if schema == nil {
		t, err := b.unconstrained(ptr)
		return t, false, err
	}
	if len(schema.AllOf) > 0 {
		merged, err := engine.MergeAllOf(schema, b.components, ptr)
		if err != nil {
			return "", false, err
		}
		schema = merged
	}
	if schema.Ref != "" {
		if len(schema.Enum) > 0 {
			return "", false, fmt.Errorf("clientgen: %s: enums next to $ref are not supported", ptr)
		}
		name, err := b.refTypeDir(schema.Ref, ptr, dir)
		return name, false, err
	}
	if len(schema.OneOf) > 0 {
		name, err := b.unionType(schema, hint, ptr, dir)
		return name, false, err
	}
	if len(schema.AnyOf) > 0 && !engine.NullableAnyOf(schema) {
		return b.rawUnionType(hint, ptr), false, nil
	}

	base, nullable, err := b.unwrapNullable(schema, ptr)
	if err != nil {
		return "", false, err
	}
	t, err := b.goTypeBaseDir(base, hint, ptr, dir)
	return t, nullable, err
}

func (b *typeBuilder) goTypeBase(schema *openapi.Schema, hint, ptr string) (string, error) {
	return b.goTypeBaseDir(schema, hint, ptr, engine.DirNone)
}

func (b *typeBuilder) goTypeBaseDir(
	schema *openapi.Schema,
	hint, ptr string,
	dir engine.Direction,
) (string, error) {
	if len(schema.AllOf) > 0 {
		merged, err := engine.MergeAllOf(schema, b.components, ptr)
		if err != nil {
			return "", err
		}
		schema = merged
	}
	if schema.Ref != "" {
		if len(schema.Enum) > 0 {
			return "", fmt.Errorf("clientgen: %s: enums next to $ref are not supported", ptr)
		}
		return b.refTypeDir(schema.Ref, ptr, dir)
	}
	if len(schema.OneOf) > 0 {
		return b.unionType(schema, hint, ptr, dir)
	}
	if len(schema.AnyOf) > 0 {
		if !engine.NullableAnyOf(schema) {
			return b.rawUnionType(hint, ptr), nil
		}
		base, _, err := b.unwrapNullable(schema, ptr)
		if err != nil {
			return "", err
		}
		return b.goTypeBaseDir(base, hint, ptr, dir)
	}
	if schema.Boolean != nil {
		if !*schema.Boolean {
			return "", fmt.Errorf("clientgen: %s: false schemas are not supported", ptr)
		}
		return "json.RawMessage", nil
	}

	types := b.effectiveTypes(schema)
	if len(types) == 0 {
		if len(schema.Enum) > 0 && !b.allowAny {
			return "", fmt.Errorf("clientgen: %s: enum schema has no type", ptr)
		}
		return b.unconstrained(ptr)
	}
	if len(types) > 1 {
		return b.rawUnionType(hint, ptr), nil
	}
	if len(schema.Enum) > 0 && !enumKindSupported(types[0]) {
		return "", fmt.Errorf("clientgen: %s: enums on %q are not supported", ptr, types[0])
	}

	switch types[0] {
	case openapi.TypeObject:
		if len(schema.Properties) > 0 || schema.AdditionalProperties.IsFalse() {
			return b.inlineStructType(schema, hint, ptr, dir)
		}
		if schema.AdditionalProperties != nil {
			valueType, err := b.additionalValueType(
				schema.AdditionalProperties,
				hint+"Value",
				ptr+"/additionalProperties",
				dir,
			)
			if err != nil {
				return "", err
			}
			return "map[string]" + valueType, nil
		}
		valueType, err := b.unconstrained(ptr)
		if err != nil {
			return "", err
		}
		return "map[string]" + valueType, nil

	case openapi.TypeArray:
		if schema.Items == nil {
			itemType, err := b.unconstrained(ptr + "/items")
			if err != nil {
				return "", err
			}
			return "[]" + itemType, nil
		}
		itemType, err := b.goTypeDir(schema.Items, hint+"Item", ptr+"/items", dir)
		if err != nil {
			return "", err
		}
		return "[]" + itemType, nil

	case openapi.TypeString, openapi.TypeInteger, openapi.TypeNumber, openapi.TypeBoolean:
		underlying, err := b.primitiveType(schema, ptr)
		if err != nil {
			return "", err
		}
		if len(schema.Enum) == 0 {
			return underlying, nil
		}
		underlying, err = enumPrimitiveType(schema, ptr)
		if err != nil {
			return "", err
		}
		name := b.uniqueInlineName(hint, ptr)
		values, err := b.buildEnum(name, underlying, schema.Enum, ptr)
		if err != nil {
			return "", err
		}
		b.types[name] = &typeIR{
			Name:       name,
			Doc:        schema.Description,
			Kind:       typeDefined,
			Underlying: underlying,
			Enum:       values,
		}
		return name, nil

	default:
		return "", fmt.Errorf("clientgen: %s: unsupported type %q", ptr, types[0])
	}
}

func (b *typeBuilder) inlineStructType(
	schema *openapi.Schema,
	hint, ptr string,
	dir engine.Direction,
) (string, error) {
	name := b.uniqueInlineName(hint, ptr)
	def := &typeIR{Name: name, Doc: schema.Description}
	b.types[name] = def

	if err := b.buildStruct(def, schema, ptr, dir); err != nil {
		return "", err
	}
	return name, nil
}

// buildStruct fills a named object type and adds the additional-properties
// catch-all when the schema declares one.
func (b *typeBuilder) buildStruct(
	def *typeIR,
	schema *openapi.Schema,
	ptr string,
	dir engine.Direction,
) error {
	fields, err := b.buildStructFieldsDir(schema, def.Name, ptr, dir)
	if err != nil {
		return err
	}
	def.Kind = typeStruct
	def.Fields = fields
	if schema.AdditionalProperties == nil || schema.AdditionalProperties.IsFalse() {
		return nil
	}

	valueType, err := b.additionalValueType(
		schema.AdditionalProperties,
		def.Name+"AdditionalProperty",
		ptr+"/additionalProperties",
		dir,
	)
	if err != nil {
		return err
	}
	fieldName := uniqueFieldName("AdditionalProperties", fields)
	def.AdditionalField = fieldName
	def.AdditionalType = valueType
	def.Fields = append(def.Fields, fieldIR{
		Name: fieldName,
		Type: "map[string]" + valueType,
		Tag:  "`json:\"-\"`",
		Doc:  "AdditionalProperties holds members that are not described by the schema.",
	})
	return nil
}

// additionalValueType returns the Go type for an additionalProperties value.
// An empty schema means the members are arbitrary JSON.
func (b *typeBuilder) additionalValueType(
	schema *openapi.Schema,
	hint, ptr string,
	dir engine.Direction,
) (string, error) {
	if schema != nil && schema.Boolean != nil {
		if !*schema.Boolean {
			return "", fmt.Errorf("clientgen: %s: false schemas are not supported", ptr)
		}
		return "json.RawMessage", nil
	}
	if engine.IsEmptySchema(schema) {
		return "json.RawMessage", nil
	}
	return b.goTypeDir(schema, hint, ptr, dir)
}

func uniqueFieldName(base string, fields []fieldIR) string {
	used := make(map[string]bool, len(fields))
	for _, field := range fields {
		used[field.Name] = true
	}
	name := base
	for i := 2; used[name]; i++ {
		name = base + strconv.Itoa(i)
	}
	return name
}

// sequenceSchema reports whether a schema is an array or map, including
// through references and allOf. Those types need presence-aware optional
// fields because omitempty would also omit an empty but present value.
func (b *typeBuilder) sequenceSchema(schema *openapi.Schema, ptr string, depth int) (bool, error) {
	if schema == nil || depth > engine.MaxSchemaDepth {
		return false, nil
	}
	if len(schema.AllOf) > 0 {
		merged, err := engine.MergeAllOf(schema, b.components, ptr)
		if err != nil {
			return false, err
		}
		schema = merged
	}
	if schema.Ref != "" {
		name, err := engine.ComponentNameFromRef(schema.Ref)
		if err != nil {
			return false, fmt.Errorf("clientgen: %s: %w", ptr, err)
		}
		target := b.components[name]
		if target == nil {
			return false, fmt.Errorf(
				"clientgen: %s: reference to missing component %q",
				ptr, name,
			)
		}
		return b.sequenceSchema(target, ptr, depth+1)
	}
	types := b.effectiveTypes(schema)
	if len(types) != 1 {
		return false, nil
	}
	switch types[0] {
	case openapi.TypeArray:
		return true, nil
	case openapi.TypeObject:
		return len(schema.Properties) == 0, nil
	default:
		return false, nil
	}
}

// directionalFlags resolves a property through references and allOf and
// reports whether the property itself is readOnly or writeOnly.
func (b *typeBuilder) directionalFlags(schema *openapi.Schema, ptr string, depth int) (bool, bool, error) {
	if schema == nil || depth > engine.MaxSchemaDepth {
		return false, false, nil
	}
	if len(schema.AllOf) > 0 {
		merged, err := engine.MergeAllOf(schema, b.components, ptr)
		if err != nil {
			return false, false, err
		}
		schema = merged
	}
	readOnly, writeOnly := schema.ReadOnly, schema.WriteOnly
	if schema.Ref != "" {
		name, err := engine.ComponentNameFromRef(schema.Ref)
		if err != nil {
			return false, false, fmt.Errorf("clientgen: %s: %w", ptr, err)
		}
		target := b.components[name]
		if target == nil {
			return false, false, fmt.Errorf(
				"clientgen: %s: reference to missing component %q",
				ptr, name,
			)
		}
		targetReadOnly, targetWriteOnly, err := b.directionalFlags(target, ptr, depth+1)
		return readOnly || targetReadOnly, writeOnly || targetWriteOnly, err
	}
	return readOnly, writeOnly, nil
}

// generatedModelMethods names methods emitted on generated model structs.
// Property names that map to one get a Field suffix so the struct compiles.
var generatedModelMethods = map[string]bool{
	"MarshalJSON":   true,
	"UnmarshalJSON": true,
}

func (b *typeBuilder) buildStructFields(schema *openapi.Schema, typeName, ptr string) ([]fieldIR, error) {
	return b.buildStructFieldsDir(schema, typeName, ptr, engine.DirNone)
}

func (b *typeBuilder) buildStructFieldsDir(
	schema *openapi.Schema,
	typeName, ptr string,
	dir engine.Direction,
) ([]fieldIR, error) {
	names := make([]string, 0, len(schema.Properties))
	for name := range schema.Properties {
		names = append(names, name)
	}
	sort.Strings(names)

	required := make(map[string]bool, len(schema.Required))
	for _, name := range schema.Required {
		required[name] = true
	}

	fields := make([]fieldIR, 0, len(names))
	used := make(map[string]string, len(names))
	for _, propName := range names {
		prop := schema.Properties[propName]
		propPtr := ptr + "/properties/" + engine.EscapePointerToken(propName)
		if propName == "" {
			return nil, fmt.Errorf("clientgen: %s: empty property names are not supported", ptr)
		}
		if prop == nil {
			return nil, fmt.Errorf("clientgen: %s: property has no schema", propPtr)
		}
		if dir == engine.DirInput && prop.ReadOnly {
			continue
		}
		if dir == engine.DirOutput && prop.WriteOnly {
			continue
		}

		fieldName := engine.GoExported(propName)
		if generatedModelMethods[fieldName] {
			// A field cannot share the name of a method emitted for the type.
			fieldName += "Field"
		}
		if previous, exists := used[fieldName]; exists {
			return nil, fmt.Errorf(
				"clientgen: %s: property names %q and %q both map to field %s",
				ptr, previous, propName, fieldName,
			)
		}
		used[fieldName] = propName

		readOnly, writeOnly, err := b.directionalFlags(prop, propPtr, 0)
		if err != nil {
			return nil, err
		}
		if (dir == engine.DirInput && readOnly) || (dir == engine.DirOutput && writeOnly) {
			continue
		}

		fieldType, err := b.goTypeDir(prop, typeName+fieldName, propPtr, dir)
		if err != nil {
			return nil, err
		}
		isRequired := required[propName]
		optional := false
		if !isRequired {
			nullable, err := b.isNullableSchema(prop, propPtr, 0)
			if err != nil {
				return nil, err
			}
			if nullable {
				// Absent, null, and value are three distinct states for an
				// optional nullable member. The Optional wrapper owns the null
				// state, but a pointer from a recursive reference stays so the
				// generated type remains valid.
				inner, _, err := b.goTypeDirNullable(prop, typeName+fieldName, propPtr, dir)
				if err != nil {
					return nil, err
				}
				fieldType = "zhclient.Optional[" + inner + "]"
				optional = true
			} else {
				sequence, err := b.sequenceSchema(prop, propPtr, 0)
				if err != nil {
					return nil, err
				}
				if sequence {
					// omitempty cannot distinguish an empty slice or map from
					// an absent one, so the Optional wrapper carries presence.
					fieldType = "zhclient.Optional[" + fieldType + "]"
					optional = true
				} else {
					// Optional properties must be distinguishable from zero
					// values so a request does not clear fields the caller left
					// unset.
					fieldType = optionalType(fieldType)
				}
			}
		}
		tag, err := jsonFieldTag(propName, !isRequired)
		if err != nil {
			return nil, fmt.Errorf("clientgen: %s: %w", propPtr, err)
		}

		fields = append(fields, fieldIR{
			Name:     fieldName,
			Type:     fieldType,
			Tag:      tag,
			Doc:      docWithExamples(prop.Description, prop.Examples...),
			JSONName: propName,
			Optional: optional,
		})
	}
	return fields, nil
}

func (b *typeBuilder) uniqueInlineName(hint, ptr string) string {
	base := engine.GoExported(hint)
	if base == "" {
		base = "Value"
	}
	name := base
	for i := 2; ; i++ {
		if _, exists := b.names[name]; !exists {
			break
		}
		name = fmt.Sprintf("%s%d", base, i)
	}
	b.names[name] = "inline schema at " + ptr
	return name
}

func (b *typeBuilder) ensureRef(ref, ptr string) (string, error) {
	return b.ensureRefDir(ref, ptr, engine.DirNone)
}

func (b *typeBuilder) ensureRefDir(ref, ptr string, dir engine.Direction) (string, error) {
	name, err := engine.ComponentNameFromRef(ref)
	if err != nil {
		return "", fmt.Errorf("clientgen: %s: %w", ptr, err)
	}
	return b.ensureNamedDir(name, ptr, dir)
}

// refType returns the Go type for a component reference. A reference to a
// component that is currently being built is a direct recursion, so it becomes
// a pointer to break the otherwise invalid recursive value type.
func (b *typeBuilder) refTypeDir(ref, ptr string, dir engine.Direction) (string, error) {
	component, err := engine.ComponentNameFromRef(ref)
	if err != nil {
		return "", fmt.Errorf("clientgen: %s: %w", ptr, err)
	}
	name, err := b.ensureNamedDir(component, ptr, dir)
	if err != nil {
		return "", err
	}
	key, err := b.nameKey(component, dir)
	if err != nil {
		return "", err
	}
	if b.filling[key] {
		return "*" + name, nil
	}

	return name, nil
}

func (b *typeBuilder) unwrapNullable(schema *openapi.Schema, ptr string) (*openapi.Schema, bool, error) {
	if len(schema.OneOf) > 0 || len(schema.AllOf) > 0 || schema.Not != nil {
		return nil, false, fmt.Errorf("clientgen: %s: oneOf, allOf, and not are not supported", ptr)
	}
	if len(schema.AnyOf) > 0 {
		if len(schema.AnyOf) == 2 {
			if engine.IsNullSchema(schema.AnyOf[0]) {
				base, err := carryEnum(schema, schema.AnyOf[1], ptr)
				return base, true, err
			}
			if engine.IsNullSchema(schema.AnyOf[1]) {
				base, err := carryEnum(schema, schema.AnyOf[0], ptr)
				return base, true, err
			}
		}
		return nil, false, fmt.Errorf("clientgen: %s: anyOf is only supported for nullable schemas", ptr)
	}

	if !engine.HasNullType(schema.Type) {
		return schema, false, nil
	}

	remaining := make(openapi.Type, 0, len(schema.Type))
	for _, t := range schema.Type {
		if t != openapi.TypeNull {
			remaining = append(remaining, t)
		}
	}
	if len(remaining) == 0 {
		return nil, false, fmt.Errorf("clientgen: %s: null-only schema is not supported", ptr)
	}

	clone := *schema
	clone.Type = remaining
	return &clone, true, nil
}

// carryEnum applies an enum declared beside a nullable anyOf to its non-null
// branch. The branch is cloned so the document is not mutated.
func carryEnum(wrapper, base *openapi.Schema, ptr string) (*openapi.Schema, error) {
	if len(wrapper.Enum) == 0 {
		return base, nil
	}
	if len(base.Enum) > 0 {
		return nil, fmt.Errorf(
			"clientgen: %s: enums on both a nullable wrapper and its branch are not supported",
			ptr,
		)
	}
	clone := *base
	clone.Enum = wrapper.Enum
	return &clone, nil
}

func (b *typeBuilder) effectiveTypes(schema *openapi.Schema) openapi.Type {
	if len(schema.Type) > 0 {
		return schema.Type
	}
	switch {
	case schema.Properties != nil || schema.AdditionalProperties != nil:
		return openapi.Type{openapi.TypeObject}
	case schema.Items != nil:
		return openapi.Type{openapi.TypeArray}
	default:
		return nil
	}
}

func (b *typeBuilder) primitiveType(schema *openapi.Schema, ptr string) (string, error) {
	switch schema.Type[0] {
	case openapi.TypeString:
		switch schema.Format {
		case "byte", "binary":
			return "[]byte", nil
		case "date-time":
			return "time.Time", nil
		default:
			return "string", nil
		}
	case openapi.TypeInteger:
		if schema.Format == "int32" {
			return "int32", nil
		}
		return "int64", nil
	case openapi.TypeNumber:
		if schema.Format == "float" {
			return "float32", nil
		}
		return "float64", nil
	case openapi.TypeBoolean:
		return "bool", nil
	default:
		return "", fmt.Errorf("clientgen: %s: unsupported primitive type %q", ptr, schema.Type[0])
	}
}

func (b *typeBuilder) unconstrained(ptr string) (string, error) {
	if !b.allowAny {
		return "", fmt.Errorf(
			"clientgen: %s: schema is unconstrained (set Options.AllowAny to emit json.RawMessage)",
			ptr,
		)
	}
	return "json.RawMessage", nil
}

func enumKindSupported(typ string) bool {
	switch typ {
	case openapi.TypeString, openapi.TypeInteger, openapi.TypeNumber, openapi.TypeBoolean:
		return true
	default:
		return false
	}
}

// enumPrimitiveType returns the Go type used for enum constants. String
// formats such as date-time and byte are represented as strings because Go
// constants cannot hold time.Time or []byte values.
func enumPrimitiveType(schema *openapi.Schema, ptr string) (string, error) {
	switch schema.Type[0] {
	case openapi.TypeString:
		return "string", nil
	case openapi.TypeInteger:
		if schema.Format == "int32" {
			return "int32", nil
		}
		return "int64", nil
	case openapi.TypeNumber:
		if schema.Format == "float" {
			return "float32", nil
		}
		return "float64", nil
	case openapi.TypeBoolean:
		return "bool", nil
	default:
		return "", fmt.Errorf("clientgen: %s: unsupported enum type %q", ptr, schema.Type[0])
	}
}

func (b *typeBuilder) buildEnum(typeName, underlying string, values []any, ptr string) ([]enumValue, error) {
	enum := make([]enumValue, 0, len(values))
	used := make(map[string]bool, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if value == nil {
			// nullability is carried by the pointer type, not by a constant.
			continue
		}
		suffix, literal, err := enumLiteral(underlying, value)
		if err != nil {
			return nil, fmt.Errorf("clientgen: %s: %w", ptr, err)
		}
		if seen[literal] {
			return nil, fmt.Errorf("clientgen: %s: duplicate enum value %s", ptr, literal)
		}
		seen[literal] = true
		enum = append(enum, enumValue{
			Name:    b.enumName(typeName, suffix, used),
			Literal: literal,
		})
	}
	return enum, nil
}

func enumLiteral(underlying string, value any) (string, string, error) {
	switch underlying {
	case "string":
		if _, ok := value.(json.Number); ok {
			return "", "", fmt.Errorf("string enum value %v has type %T", value, value)
		}
		rv := reflect.ValueOf(value)
		if rv.Kind() != reflect.String {
			return "", "", fmt.Errorf("string enum value %v has type %T", value, value)
		}
		s := rv.String()
		suffix := engine.GoExported(s)
		if s == "" {
			suffix = "Empty"
		}
		return suffix, strconv.Quote(s), nil
	case "int32", "int64":
		n, err := enumInt(value)
		if err != nil {
			return "", "", err
		}
		if underlying == "int32" && (n < math.MinInt32 || n > math.MaxInt32) {
			return "", "", fmt.Errorf("enum value %d does not fit in int32", n)
		}
		literal := strconv.FormatInt(n, 10)
		return "N" + strings.Replace(literal, "-", "Neg", 1), literal, nil
	case "float32", "float64":
		f, err := enumFloat(value)
		if err != nil {
			return "", "", err
		}
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return "", "", fmt.Errorf("enum value %v is not a finite number", f)
		}
		bits := 64
		if underlying == "float32" {
			if math.Abs(f) > math.MaxFloat32 {
				return "", "", fmt.Errorf("enum value %v does not fit in float32", f)
			}
			f = float64(float32(f))
			bits = 32
		}
		literal := strconv.FormatFloat(f, 'g', -1, bits)
		return "N" + floatEnumSuffix(literal), literal, nil
	case "bool":
		rv := reflect.ValueOf(value)
		if rv.Kind() != reflect.Bool {
			return "", "", fmt.Errorf("boolean enum value %v has type %T", value, value)
		}
		if rv.Bool() {
			return "True", "true", nil
		}
		return "False", "false", nil
	default:
		return "", "", fmt.Errorf("enums on %s are not supported", underlying)
	}
}

func enumInt(value any) (int64, error) {
	switch n := value.(type) {
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i, nil
		}
		f, err := n.Float64()
		if err != nil {
			return 0, fmt.Errorf("integer enum value %v has type %T", value, value)
		}
		return enumInt(f)
	case float32:
		return enumInt(float64(n))
	case float64:
		if math.Trunc(n) != n {
			return 0, fmt.Errorf("integer enum value %v is not an integer", n)
		}
		// float64(1 << 63) is the first value past the int64 range; int64(n)
		// would be implementation-defined there.
		const maxInt64Exclusive = float64(1 << 63)
		if n < -maxInt64Exclusive || n >= maxInt64Exclusive {
			return 0, fmt.Errorf("integer enum value %v is out of int64 range", n)
		}
		return int64(n), nil
	}

	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int(), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		n := rv.Uint()
		if n > math.MaxInt64 {
			return 0, fmt.Errorf("integer enum value %d overflows int64", n)
		}
		return int64(n), nil
	default:
		return 0, fmt.Errorf("integer enum value %v has type %T", value, value)
	}
}

func enumFloat(value any) (float64, error) {
	if n, ok := value.(json.Number); ok {
		f, err := n.Float64()
		if err != nil {
			return 0, fmt.Errorf("number enum value %v has type %T", value, value)
		}
		return f, nil
	}

	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Float32, reflect.Float64:
		return rv.Float(), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(rv.Int()), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return float64(rv.Uint()), nil
	default:
		return 0, fmt.Errorf("number enum value %v has type %T", value, value)
	}
}

func floatEnumSuffix(literal string) string {
	replacer := strings.NewReplacer("-", "Neg", "+", "", ".", "_")
	return replacer.Replace(literal)
}

func (b *typeBuilder) enumName(typeName, suffix string, used map[string]bool) string {
	base := typeName + suffix
	name := base
	for i := 2; used[name] || b.names[name] != ""; i++ {
		name = base + strconv.Itoa(i)
	}
	used[name] = true
	b.names[name] = "enum value for " + typeName
	return name
}

// schemaIsNullable reports whether a schema accepts JSON null, either through
// a type union or a nullable anyOf wrapper.
func schemaIsNullable(schema *openapi.Schema) bool {
	if schema == nil {
		return false
	}
	if engine.HasNullType(schema.Type) {
		return true
	}
	return len(schema.AnyOf) == 2 &&
		(engine.IsNullSchema(schema.AnyOf[0]) || engine.IsNullSchema(schema.AnyOf[1]))
}

// isNullableSchema reports whether a schema accepts JSON null through
// references or allOf as well as the direct type and anyOf forms.
func (b *typeBuilder) isNullableSchema(schema *openapi.Schema, ptr string, depth int) (bool, error) {
	if schema == nil || depth > engine.MaxSchemaDepth {
		return false, nil
	}
	if len(schema.AllOf) > 0 {
		merged, err := engine.MergeAllOf(schema, b.components, ptr)
		if err != nil {
			return false, err
		}
		schema = merged
	}
	if schema.Ref != "" {
		name, err := engine.ComponentNameFromRef(schema.Ref)
		if err != nil {
			return false, fmt.Errorf("clientgen: %s: %w", ptr, err)
		}
		target := b.components[name]
		if target == nil {
			return false, fmt.Errorf(
				"clientgen: %s: reference to missing component %q",
				ptr, name,
			)
		}
		return b.isNullableSchema(target, ptr, depth+1)
	}
	return schemaIsNullable(schema), nil
}

func applyNullable(goType string) string {
	if isNilable(goType) {
		return goType
	}
	return "*" + goType
}

func isNilable(goType string) bool {
	return strings.HasPrefix(goType, "*") ||
		strings.HasPrefix(goType, "[]") ||
		strings.HasPrefix(goType, "map[") ||
		goType == "any" ||
		goType == "json.RawMessage" ||
		goType == "interface{}"
}

func optionalType(goType string) string {
	return applyNullable(goType)
}

func structTag(key, value string) (string, error) {
	if strings.ContainsRune(value, '`') {
		return "", fmt.Errorf("value %q contains a backtick and cannot be used in a struct tag", value)
	}
	if strings.ContainsRune(value, ',') {
		return "", fmt.Errorf("value %q contains a comma and cannot be used in a struct tag", value)
	}
	if strings.ContainsFunc(value, unicode.IsControl) {
		return "", fmt.Errorf("value %q contains a control character and cannot be used in a struct tag", value)
	}
	if key == "json" && value == "-" {
		// encoding/json omits json:"-" and uses json:"-," for a literal name.
		return fmt.Sprintf("`%s:%s`", key, strconv.Quote("-,")), nil
	}
	return fmt.Sprintf("`%s:%s`", key, strconv.Quote(value)), nil
}

// jsonFieldTag returns the json struct tag for a model property. Optional
// properties carry omitempty so an unset value is not sent as a zero value.
func jsonFieldTag(name string, omitEmpty bool) (string, error) {
	if strings.ContainsRune(name, '`') {
		return "", fmt.Errorf("property %q contains a backtick and cannot be used in a struct tag", name)
	}
	if strings.ContainsRune(name, ',') {
		return "", fmt.Errorf("property %q contains a comma and cannot be used in a struct tag", name)
	}
	if strings.ContainsFunc(name, unicode.IsControl) {
		return "", fmt.Errorf("property %q contains a control character and cannot be used in a struct tag", name)
	}

	value := name
	if omitEmpty {
		value += ",omitempty"
	} else if name == "-" {
		// encoding/json omits json:"-" and uses json:"-," for a literal name.
		value = "-,"
	}
	return fmt.Sprintf("`json:%s`", strconv.Quote(value)), nil
}
