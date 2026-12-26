package typescript

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

// tsDecl is one named TypeScript declaration.
type tsDecl struct {
	Name      string
	Doc       string
	Alias     string
	Fields    []tsField
	IndexType string
}

type tsField struct {
	Name     string
	Type     string
	Optional bool
	Doc      string
}

// tsNameKey identifies one declaration for a component, direction, and
// multipart binary context.
type tsNameKey struct {
	component string
	dir       engine.Direction
	multipart bool
}

// tsBuilder builds TypeScript declarations from the OpenAPI type graph.
type tsBuilder struct {
	components map[string]*openapi.Schema
	usage      map[string]engine.ComponentUsage
	variants   map[string]bool
	byKey      map[tsNameKey]string
	reserved   map[tsNameKey]string
	usedNames  map[string]bool
	order      []string
	decls      map[string]*tsDecl
	// qualifier prefixes named declarations built for a client or params
	// file ("Models.") and is empty while declarations themselves are built.
	qualifier string
	// dir is the field-filtering direction of the expression being built.
	dir engine.Direction
	// binaryForm types top-level format binary strings as Uint8Array or Blob
	// while building a multipart request body. Nested objects use base64
	// strings so their JSON text matches the Go client.
	binaryForm  bool
	binaryDepth int
}

func newTSBuilder(components map[string]*openapi.Schema) *tsBuilder {
	b := &tsBuilder{
		components: components,
		usage:      make(map[string]engine.ComponentUsage),
		variants:   make(map[string]bool),
		byKey:      make(map[tsNameKey]string),
		reserved:   make(map[tsNameKey]string),
		usedNames:  make(map[string]bool),
		decls:      make(map[string]*tsDecl),
	}
	// Reserve the names client.gen.ts exports so model declarations cannot
	// collide with them when index.gen.ts re-exports every module.
	b.usedNames["Client"] = true
	b.usedNames["ClientOptions"] = true
	// Reserve the globals model declarations use unqualified inside the
	// Models namespace. A component with one of these names would shadow the
	// global for every declaration in the namespace.
	b.usedNames["Array"] = true
	b.usedNames["Blob"] = true
	b.usedNames["Record"] = true
	b.usedNames["Uint8Array"] = true
	return b
}

// configureDirections claims every component declaration name before inline
// types are built. Components used in both directions with readOnly or
// writeOnly fields get Input and Output variants.
func (b *tsBuilder) configureDirections(
	usage map[string]engine.ComponentUsage,
	variants map[string]bool,
) {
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
			input := b.uniqueTypeName(base + "Input")
			output := b.uniqueTypeName(base + "Output")
			b.reserved[tsNameKey{component: component, dir: engine.DirInput}] = input
			b.reserved[tsNameKey{component: component, dir: engine.DirOutput}] = output
			continue
		}
		b.reserved[tsNameKey{component: component}] = b.uniqueTypeName(base)
	}
}

func (b *tsBuilder) uniqueTypeName(hint string) string {
	base := engine.GoExported(hint)
	if base == "" {
		base = "Type"
	}
	name := base
	for i := 2; b.usedNames[name]; i++ {
		name = base + strconv.Itoa(i)
	}
	b.usedNames[name] = true
	return name
}

// ensureNamedDir returns the TypeScript name for a component schema in one
// direction, building its declaration on first use.
func (b *tsBuilder) ensureNamedDir(component, ptr string, dir engine.Direction) (string, error) {
	key, err := b.nameKey(component, dir)
	if err != nil {
		return "", err
	}
	if name, ok := b.byKey[key]; ok {
		return name, nil
	}
	schema := b.components[component]
	if schema == nil {
		return "", fmt.Errorf("clientgen: %s: reference to missing component %q", ptr, component)
	}
	name := b.reserved[key]
	if name == "" {
		hint := engine.GoExported(component)
		if key.multipart {
			hint += "Form"
		}
		name = b.uniqueTypeName(hint)
	}
	b.byKey[key] = name
	decl := &tsDecl{Name: name, Doc: schema.Description}
	b.decls[name] = decl
	b.order = append(b.order, name)
	fillDir := key.dir
	if !b.variants[component] {
		fillDir = b.buildDirection(component)
	}
	if err := b.fillDecl(decl, schema, ptr, fillDir); err != nil {
		return "", err
	}
	return name, nil
}

func (b *tsBuilder) nameKey(component string, dir engine.Direction) (tsNameKey, error) {
	multipart, err := b.multipartKey(component)
	if err != nil {
		return tsNameKey{}, err
	}
	key := tsNameKey{component: component, multipart: multipart}
	if !b.variants[component] {
		return key, nil
	}
	if dir != engine.DirInput && dir != engine.DirOutput {
		return tsNameKey{}, fmt.Errorf(
			"clientgen: component %q is used in both directions and requires an input or output context",
			component,
		)
	}
	key.dir = dir
	return key, nil
}

// multipartKey reports whether a component reference needs a multipart form
// declaration. The root of a multipart body always gets one. A direct binary
// member at depth one also gets one; deeper binary values are JSON text inside
// a nested form object.
func (b *tsBuilder) multipartKey(component string) (bool, error) {
	if !b.binaryForm {
		return false, nil
	}
	switch {
	case b.binaryDepth == 0:
		return true, nil
	case b.binaryDepth > 1:
		return false, nil
	}
	schema := b.components[component]
	if schema == nil {
		return false, nil
	}
	file, err := b.binaryFormMember(schema)
	if err != nil {
		return false, err
	}
	return file, nil
}

func (b *tsBuilder) buildDirection(component string) engine.Direction {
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

func (b *tsBuilder) fillDecl(
	decl *tsDecl,
	schema *openapi.Schema,
	ptr string,
	fillDir engine.Direction,
) error {
	savedDir := b.dir
	savedQualifier := b.qualifier
	b.dir = fillDir
	b.qualifier = ""
	err := b.fillDeclBare(decl, schema, ptr)
	b.dir = savedDir
	b.qualifier = savedQualifier
	return err
}

func (b *tsBuilder) fillDeclBare(decl *tsDecl, schema *openapi.Schema, ptr string) error {
	if len(schema.AllOf) > 0 {
		merged, err := engine.MergeAllOf(schema, b.components, ptr)
		if err != nil {
			return err
		}
		schema = merged
	}
	if schema.Ref != "" {
		target, err := b.ensureNamedRef(schema.Ref, ptr)
		if err != nil {
			return err
		}
		decl.Alias = target
		return nil
	}
	if schema.IsBoolean() {
		if schema.IsFalse() {
			return fmt.Errorf("clientgen: %s: false schemas are not supported", ptr)
		}
		decl.Alias = "unknown"
		return nil
	}
	if len(schema.OneOf) > 0 {
		expr, err := b.oneOfExpr(schema, ptr, decl.Name+"Variant")
		if err != nil {
			return err
		}
		decl.Alias = expr
		return nil
	}
	if len(schema.AnyOf) > 0 {
		if !engine.NullableAnyOf(schema) {
			expr, err := b.unionExpr(schema.AnyOf, ptr+"/anyOf", decl.Name+"Variant")
			if err != nil {
				return err
			}
			decl.Alias = expr
			return nil
		}
		base, _, err := tsUnwrapNullable(schema, ptr)
		if err != nil {
			return err
		}
		if len(schema.Enum) > 0 && base.Ref != "" {
			expr, ok, err := b.enumForRefNullable(base, schema.Enum, ptr)
			if err != nil {
				return err
			}
			if ok {
				decl.Alias = tsWithNull(expr)
				return nil
			}
		}
		expr, err := b.typeExpr(base, decl.Name, ptr)
		if err != nil {
			return err
		}
		decl.Alias = tsWithNull(expr)
		return nil
	}

	base, nullable, err := b.unwrap(schema, ptr)
	if err != nil {
		return err
	}
	return b.fillDeclType(decl, base, nullable, ptr)
}

func (b *tsBuilder) fillDeclType(
	decl *tsDecl,
	schema *openapi.Schema,
	nullable bool,
	ptr string,
) error {
	if values, ok, err := b.enumLiterals(schema, ptr); err != nil {
		return err
	} else if ok {
		decl.Alias = tsLiteralUnion(values, nullable)
		return nil
	}

	types := effectiveTypes(schema)
	if len(types) == 0 {
		decl.Alias = "unknown"
		return nil
	}
	if len(types) > 1 {
		expr, err := b.multiTypeExpr(schema, types, ptr)
		if err != nil {
			return err
		}
		decl.Alias = tsNullable(expr, nullable)
		return nil
	}

	switch types[0] {
	case openapi.TypeObject:
		return b.fillObjectDecl(decl, schema, nullable, ptr)
	case openapi.TypeArray:
		expr, err := b.arrayExpr(schema, ptr)
		if err != nil {
			return err
		}
		decl.Alias = tsNullable(expr, nullable)
		return nil
	case openapi.TypeString:
		decl.Alias = b.stringExpr(schema, nullable)
		return nil
	case openapi.TypeInteger, openapi.TypeNumber:
		decl.Alias = tsNullable("number", nullable)
		return nil
	case openapi.TypeBoolean:
		decl.Alias = tsNullable("boolean", nullable)
		return nil
	case openapi.TypeNull:
		decl.Alias = "null"
		return nil
	default:
		return fmt.Errorf("clientgen: %s: unsupported type %q", ptr, types[0])
	}
}

func (b *tsBuilder) fillObjectDecl(
	decl *tsDecl,
	schema *openapi.Schema,
	nullable bool,
	ptr string,
) error {
	if nullable {
		expr, err := b.objectLiteral(schema, decl.Name, ptr)
		if err != nil {
			return err
		}
		decl.Alias = tsWithNull(expr)
		return nil
	}
	if len(schema.Properties) == 0 {
		expr, err := b.objectExpr(schema, decl.Name, ptr)
		if err != nil {
			return err
		}
		decl.Alias = expr
		return nil
	}

	fields, err := b.objectFields(schema, decl.Name, ptr)
	if err != nil {
		return err
	}
	if len(fields) == 0 &&
		(schema.AdditionalProperties == nil || schema.AdditionalProperties.IsFalse()) {
		// Every property was removed by direction filtering. An empty
		// interface would accept any non-nullish value, so use a strict
		// object type instead.
		decl.Alias = filteredObjectExpr(schema)
		return nil
	}
	decl.Fields = fields
	if schema.AdditionalProperties != nil && !schema.AdditionalProperties.IsFalse() {
		decl.IndexType = "unknown"
	}
	return nil
}

func (b *tsBuilder) objectFields(
	schema *openapi.Schema,
	hint, ptr string,
) ([]tsField, error) {
	required := make(map[string]bool, len(schema.Required))
	for _, name := range schema.Required {
		required[name] = true
	}
	names := make([]string, 0, len(schema.Properties))
	for name := range schema.Properties {
		names = append(names, name)
	}
	sort.Strings(names)

	fields := make([]tsField, 0, len(names))
	for _, name := range names {
		property := schema.Properties[name]
		if property == nil {
			continue
		}
		if b.dir == engine.DirInput && property.ReadOnly {
			continue
		}
		if b.dir == engine.DirOutput && property.WriteOnly {
			continue
		}
		propPtr := ptr + "/properties/" + engine.EscapePointerToken(name)
		b.binaryDepth++
		typ, err := b.typeExpr(property, hint+engine.GoExported(name), propPtr)
		b.binaryDepth--
		if err != nil {
			return nil, err
		}
		doc := ""
		var examples []any
		if property != nil {
			doc = property.Description
			examples = property.Examples
		}
		fields = append(fields, tsField{
			Name:     name,
			Type:     typ,
			Optional: !required[name],
			Doc:      tsDocWithExamples(doc, examples...),
		})
	}
	return fields, nil
}

// typeExpr returns a TypeScript expression for a schema. Inline object shapes
// become named declarations so nested and recursive types stay readable.
func (b *tsBuilder) typeExpr(schema *openapi.Schema, hint, ptr string) (string, error) {
	if schema == nil {
		return "unknown", nil
	}
	if len(schema.AllOf) > 0 {
		merged, err := engine.MergeAllOf(schema, b.components, ptr)
		if err != nil {
			return "", err
		}
		schema = merged
	}
	if schema.Ref != "" {
		return b.ensureNamedRef(schema.Ref, ptr)
	}
	if schema.IsBoolean() {
		if schema.IsFalse() {
			return "", fmt.Errorf("clientgen: %s: false schemas are not supported", ptr)
		}
		return "unknown", nil
	}
	if len(schema.OneOf) > 0 {
		return b.oneOfExpr(schema, ptr, hint+"Variant")
	}
	if len(schema.AnyOf) > 0 {
		if !engine.NullableAnyOf(schema) {
			return b.unionExpr(schema.AnyOf, ptr+"/anyOf", hint+"Variant")
		}
		base, _, err := tsUnwrapNullable(schema, ptr)
		if err != nil {
			return "", err
		}
		if len(schema.Enum) > 0 && base.Ref != "" {
			expr, ok, err := b.enumForRefNullable(base, schema.Enum, ptr)
			if err != nil {
				return "", err
			}
			if ok {
				return tsWithNull(expr), nil
			}
		}
		expr, err := b.typeExpr(base, hint, ptr)
		if err != nil {
			return "", err
		}
		return tsWithNull(expr), nil
	}
	base, nullable, err := b.unwrap(schema, ptr)
	if err != nil {
		return "", err
	}
	expr, err := b.baseExpr(base, hint, ptr)
	if err != nil {
		return "", err
	}
	return tsNullable(expr, nullable), nil
}

// baseExpr returns a TypeScript expression for an unwrapped schema, applying
// an enum only when it matches the schema's effective type.
func (b *tsBuilder) baseExpr(schema *openapi.Schema, hint, ptr string) (string, error) {
	if values, ok, err := b.enumLiterals(schema, ptr); err != nil {
		return "", err
	} else if ok {
		return tsLiteralUnion(values, false), nil
	}
	return b.typeBaseExpr(schema, hint, ptr)
}

func (b *tsBuilder) typeBaseExpr(schema *openapi.Schema, hint, ptr string) (string, error) {
	types := effectiveTypes(schema)
	if len(types) == 0 {
		return "unknown", nil
	}
	if len(types) > 1 {
		return b.multiTypeExpr(schema, types, ptr)
	}
	switch types[0] {
	case openapi.TypeObject:
		return b.objectExpr(schema, hint, ptr)
	case openapi.TypeArray:
		return b.arrayExpr(schema, ptr)
	case openapi.TypeString:
		return b.stringExpr(schema, false), nil
	case openapi.TypeInteger, openapi.TypeNumber:
		return "number", nil
	case openapi.TypeBoolean:
		return "boolean", nil
	case openapi.TypeNull:
		return "null", nil
	default:
		return "", fmt.Errorf("clientgen: %s: unsupported type %q", ptr, types[0])
	}
}

// filteredObjectExpr is the type of an object whose declared properties were
// all removed by direction filtering. Unlike an empty interface or literal,
// it rejects primitive values.
func filteredObjectExpr(schema *openapi.Schema) string {
	if schema.AdditionalProperties.IsFalse() {
		return "Record<string, never>"
	}
	return "Record<string, unknown>"
}

func (b *tsBuilder) objectExpr(schema *openapi.Schema, hint, ptr string) (string, error) {
	if len(schema.Properties) == 0 {
		// Maps and empty objects stay inline, so model references in their
		// values keep the caller's namespace qualifier.
		return b.objectExprBare(schema, hint, ptr)
	}
	saved := b.qualifier
	b.qualifier = ""
	expr, err := b.objectExprBare(schema, hint, ptr)
	b.qualifier = saved
	if err != nil {
		return "", err
	}
	return b.qualifier + expr, nil
}

func (b *tsBuilder) objectExprBare(schema *openapi.Schema, hint, ptr string) (string, error) {
	if len(schema.Properties) == 0 {
		switch {
		case schema.AdditionalProperties.IsFalse():
			return "Record<string, never>", nil
		case schema.AdditionalProperties != nil:
			value, err := b.typeExpr(schema.AdditionalProperties, hint+"Value", ptr+"/additionalProperties")
			if err != nil {
				return "", err
			}
			return "Record<string, " + value + ">", nil
		default:
			return "Record<string, unknown>", nil
		}
	}
	name := b.uniqueTypeName(hint)
	decl := &tsDecl{Name: name, Doc: schema.Description}
	b.decls[name] = decl
	b.order = append(b.order, name)
	if err := b.fillObjectDecl(decl, schema, false, ptr); err != nil {
		return "", err
	}
	return name, nil
}

func (b *tsBuilder) arrayExpr(schema *openapi.Schema, ptr string) (string, error) {
	if schema.Items == nil {
		return "unknown[]", nil
	}
	item, err := b.typeExpr(schema.Items, "Item", ptr+"/items")
	if err != nil {
		return "", err
	}
	return "Array<" + item + ">", nil
}

// objectLiteral renders an inline object type. It is used for nullable
// component objects, where an interface cannot carry the null branch.
func (b *tsBuilder) objectLiteral(schema *openapi.Schema, hint, ptr string) (string, error) {
	if len(schema.Properties) == 0 {
		return b.objectExprBare(schema, hint, ptr)
	}
	fields, err := b.objectFields(schema, hint, ptr)
	if err != nil {
		return "", err
	}
	if len(fields) == 0 &&
		(schema.AdditionalProperties == nil || schema.AdditionalProperties.IsFalse()) {
		// Every property was removed by direction filtering. An empty
		// literal would accept any non-nullish value, so use a strict
		// object type instead.
		return filteredObjectExpr(schema), nil
	}
	var out strings.Builder
	out.WriteString("{\n")
	for _, field := range fields {
		writeTSDoc(&out, field.Doc, "  ")
		optional := ""
		if field.Optional {
			optional = "?"
		}
		fmt.Fprintf(&out, "  %s%s: %s\n", tsPropertyName(field.Name), optional, field.Type)
	}
	if schema.AdditionalProperties != nil && !schema.AdditionalProperties.IsFalse() {
		out.WriteString("  [key: string]: unknown\n")
	}
	out.WriteString("}")
	return out.String(), nil
}

func (b *tsBuilder) multiTypeExpr(
	schema *openapi.Schema,
	types openapi.Type,
	ptr string,
) (string, error) {
	parts := make([]string, 0, len(types))
	for _, typ := range types {
		clone := *schema
		clone.Type = openapi.Type{typ}
		var expr string
		var err error
		if typ == openapi.TypeNull {
			expr = "null"
		} else {
			expr, err = b.typeBaseExpr(&clone, "Value", ptr)
			if err != nil {
				return "", err
			}
		}
		parts = append(parts, expr)
	}
	sort.Strings(parts)
	return tsUnionParts(parts), nil
}

// oneOfExpr renders a oneOf union. A discriminator narrows every variant with
// its literal tag so checks such as pet.kind === "cat" discriminate the union.
func (b *tsBuilder) oneOfExpr(
	schema *openapi.Schema,
	ptr, hint string,
) (string, error) {
	disc := schema.Discriminator
	if disc == nil || strings.TrimSpace(disc.PropertyName) == "" {
		return b.unionExpr(schema.OneOf, ptr+"/oneOf", hint)
	}
	parts := make([]string, 0, len(schema.OneOf))
	for i, branch := range schema.OneOf {
		variantPtr := ptr + "/oneOf/" + strconv.Itoa(i)
		expr, err := b.typeExpr(branch, hint+strconv.Itoa(i+1), variantPtr)
		if err != nil {
			return "", err
		}
		ref, component, variant, err := b.unionVariantInfo(branch, variantPtr)
		if err != nil {
			return "", err
		}
		value, err := engine.DiscriminatorValue(
			variant, ref, component, disc, b.components, variantPtr,
		)
		if err != nil {
			return "", err
		}
		// Parenthesize the variant so a union expression intersects as a whole
		// and cannot absorb the discriminator through precedence.
		parts = append(parts, "(("+expr+") & { "+
			tsPropertyName(disc.PropertyName)+": "+tsQuote(value)+" })")
	}
	return tsUnionParts(parts), nil
}

// unionVariantInfo returns the reference, component name, and resolved schema
// of a oneOf branch when it names a component. Inline branches return an empty
// reference and component.
func (b *tsBuilder) unionVariantInfo(
	schema *openapi.Schema,
	ptr string,
) (ref, component string, variant *openapi.Schema, err error) {
	if schema == nil {
		return "", "", nil, fmt.Errorf("clientgen: %s: oneOf variant is null", ptr)
	}
	variant = schema
	ref, component = schema.Ref, ""
	if ref == "" && len(schema.AllOf) == 1 &&
		schema.AllOf[0] != nil && schema.AllOf[0].Ref != "" {
		ref = schema.AllOf[0].Ref
	}
	if ref != "" {
		component, err = engine.ComponentNameFromRef(ref)
		if err != nil {
			return "", "", nil, fmt.Errorf("clientgen: %s: %w", ptr, err)
		}
		if b.components[component] != nil {
			variant = b.components[component]
		}
	}
	if len(schema.AllOf) > 0 {
		variant, err = engine.MergeAllOf(schema, b.components, ptr)
		if err != nil {
			return "", "", nil, err
		}
	}
	return ref, component, variant, nil
}

func (b *tsBuilder) unionExpr(
	branches []*openapi.Schema,
	ptr, hint string,
) (string, error) {
	parts := make([]string, 0, len(branches))
	for i, branch := range branches {
		expr, err := b.typeExpr(
			branch,
			hint+strconv.Itoa(i+1),
			ptr+"/"+strconv.Itoa(i),
		)
		if err != nil {
			return "", err
		}
		parts = append(parts, expr)
	}
	return tsUnionParts(parts), nil
}

func (b *tsBuilder) ensureNamedRef(ref, ptr string) (string, error) {
	name, err := engine.ComponentNameFromRef(ref)
	if err != nil {
		return "", fmt.Errorf("clientgen: %s: %w", ptr, err)
	}
	built, err := b.ensureNamedDir(name, ptr, b.dir)
	if err != nil {
		return "", err
	}
	return b.qualifier + built, nil
}

func (b *tsBuilder) unwrap(schema *openapi.Schema, ptr string) (*openapi.Schema, bool, error) {
	return tsUnwrapNullable(schema, ptr)
}

// methodTypeExpr builds a type for a generated method signature, parameter
// interface, or result declaration. Named model declarations are qualified
// with the Models namespace, and input or output direction filters readOnly
// and writeOnly fields.
func (b *tsBuilder) methodTypeExpr(
	schema *openapi.Schema,
	hint, ptr string,
	dir engine.Direction,
) (string, error) {
	savedQualifier := b.qualifier
	savedDir := b.dir
	b.qualifier = "Models."
	b.dir = dir
	expr, err := b.typeExpr(schema, hint, ptr)
	b.qualifier = savedQualifier
	b.dir = savedDir
	return expr, err
}

// tsUnwrapNullable splits a nullable schema into its base schema and a flag.
// Unlike the Go builder, a null-only schema is valid TypeScript and becomes
// type null.
func tsUnwrapNullable(schema *openapi.Schema, ptr string) (*openapi.Schema, bool, error) {
	if len(schema.AnyOf) > 0 {
		if !engine.NullableAnyOf(schema) {
			return nil, false, fmt.Errorf(
				"clientgen: %s: anyOf is only supported for nullable schemas here",
				ptr,
			)
		}
		var branch *openapi.Schema
		switch {
		case engine.IsNullSchema(schema.AnyOf[0]):
			branch = schema.AnyOf[1]
		case engine.IsNullSchema(schema.AnyOf[1]):
			branch = schema.AnyOf[0]
		default:
			return nil, false, fmt.Errorf("clientgen: %s: nullable anyOf has no null branch", ptr)
		}
		if len(schema.Enum) > 0 && branch != nil {
			if len(branch.Enum) > 0 {
				return nil, false, fmt.Errorf(
					"clientgen: %s: enums on both a nullable wrapper and its branch are not supported",
					ptr,
				)
			}
			clone := *branch
			clone.Enum = schema.Enum
			branch = &clone
		}
		return branch, true, nil
	}
	if !engine.HasNullType(schema.Type) {
		return schema, false, nil
	}

	remaining := make(openapi.Type, 0, len(schema.Type))
	for _, typ := range schema.Type {
		if typ != openapi.TypeNull {
			remaining = append(remaining, typ)
		}
	}
	clone := *schema
	if len(remaining) == 0 {
		clone.Type = openapi.Type{openapi.TypeNull}
		return &clone, false, nil
	}
	clone.Type = remaining
	return &clone, true, nil
}

func effectiveTypes(schema *openapi.Schema) openapi.Type {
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

func (b *tsBuilder) enumForRefNullable(base *openapi.Schema, values []any, ptr string) (string, bool, error) {
	resolved, err := b.resolveSchemaType(base, ptr, 0)
	if err != nil {
		return "", false, err
	}
	if resolved == nil {
		return "", false, nil
	}
	enumSchema := *resolved
	enumSchema.Enum = values
	literals, ok, err := b.enumLiterals(&enumSchema, ptr)
	if err != nil || !ok {
		return "", false, err
	}
	return tsLiteralUnion(literals, false), true, nil
}

func (b *tsBuilder) resolveSchemaType(schema *openapi.Schema, ptr string, depth int) (*openapi.Schema, error) {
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
		return b.resolveSchemaType(target, ptr, depth+1)
	}
	return schema, nil
}

// enumLiterals applies an enum only when it matches the schema's effective
// primitive type. It reports false when the enum must be ignored, matching the
// Go renderer for schemas with multiple non-null types.
func (b *tsBuilder) enumLiterals(schema *openapi.Schema, ptr string) ([]string, bool, error) {
	if len(schema.Enum) == 0 {
		return nil, false, nil
	}
	types := effectiveTypes(schema)
	if len(types) > 1 {
		return nil, false, nil
	}
	if len(types) == 1 {
		switch types[0] {
		case openapi.TypeString, openapi.TypeInteger, openapi.TypeNumber, openapi.TypeBoolean:
		default:
			return nil, true, fmt.Errorf("clientgen: %s: enums on %q are not supported", ptr, types[0])
		}
		if err := validateEnumValues(schema.Enum, types[0], ptr); err != nil {
			return nil, true, err
		}
	}
	values, err := tsEnumValues(schema, ptr)
	if err != nil {
		return nil, true, err
	}
	return values, true, nil
}

func validateEnumValues(values []any, typ string, ptr string) error {
	for _, value := range values {
		if value == nil {
			continue
		}
		switch typ {
		case openapi.TypeString:
			if _, ok := value.(json.Number); ok {
				return fmt.Errorf("clientgen: %s: string enum value %v has type %T", ptr, value, value)
			}
			if reflect.ValueOf(value).Kind() != reflect.String {
				return fmt.Errorf("clientgen: %s: string enum value %v has type %T", ptr, value, value)
			}
		case openapi.TypeInteger:
			if !isIntegerEnumValue(value) {
				return fmt.Errorf("clientgen: %s: integer enum value %v has type %T", ptr, value, value)
			}
		case openapi.TypeNumber:
			if !isNumberEnumValue(value) {
				return fmt.Errorf("clientgen: %s: number enum value %v has type %T", ptr, value, value)
			}
		case openapi.TypeBoolean:
			if reflect.ValueOf(value).Kind() != reflect.Bool {
				return fmt.Errorf("clientgen: %s: boolean enum value %v has type %T", ptr, value, value)
			}
		}
	}
	return nil
}

func isIntegerEnumValue(value any) bool {
	switch n := value.(type) {
	case json.Number:
		if _, err := n.Int64(); err == nil {
			return true
		}
		f, err := n.Float64()
		return err == nil && math.Trunc(f) == f
	case float32:
		return math.Trunc(float64(n)) == float64(n)
	case float64:
		return math.Trunc(n) == n
	}
	switch reflect.ValueOf(value).Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return true
	default:
		return false
	}
}

func isNumberEnumValue(value any) bool {
	switch n := value.(type) {
	case json.Number:
		_, err := n.Float64()
		return err == nil
	case float32:
		return !math.IsNaN(float64(n)) && !math.IsInf(float64(n), 0)
	case float64:
		return !math.IsNaN(n) && !math.IsInf(n, 0)
	}
	switch reflect.ValueOf(value).Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return true
	default:
		return false
	}
}

func tsEnumValues(schema *openapi.Schema, ptr string) ([]string, error) {
	values := make([]string, 0, len(schema.Enum))
	for _, value := range schema.Enum {
		switch value.(type) {
		case string, bool, json.Number, int, int8, int16, int32, int64,
			uint, uint8, uint16, uint32, uint64, uintptr, float32, float64:
			data, err := json.Marshal(value)
			if err != nil {
				return nil, fmt.Errorf("clientgen: %s: encode enum value: %w", ptr, err)
			}
			values = append(values, string(data))
		case nil:
			values = append(values, "null")
		default:
			return nil, fmt.Errorf("clientgen: %s: object and array enums are not supported", ptr)
		}
	}
	if len(values) == 0 {
		return nil, fmt.Errorf("clientgen: %s: enum has no values", ptr)
	}
	return values, nil
}

// stringExpr returns the TypeScript type for a string schema. Multipart
// binary members are raw byte payloads; byte strings are base64 text.
func (b *tsBuilder) stringExpr(schema *openapi.Schema, nullable bool) string {
	if b.binaryForm && b.binaryDepth <= 1 && schema.Format == "binary" {
		return tsNullable("Uint8Array | Blob", nullable)
	}
	return tsNullable("string", nullable)
}

// tsNullable appends null to a type expression.
func tsNullable(expr string, nullable bool) string {
	if !nullable {
		return expr
	}
	return tsWithNull(expr)
}

func tsWithNull(expr string) string {
	if strings.TrimSpace(expr) == "null" {
		return "null"
	}
	return expr + " | null"
}

// tsLiteralUnion joins literal values, adding null when the schema is
// nullable. Values may contain union syntax, so values are never split.
func tsLiteralUnion(values []string, nullable bool) string {
	parts := append([]string(nil), values...)
	if nullable {
		parts = append(parts, "null")
	}
	return tsUnionParts(parts)
}

// tsUnionParts joins type expressions, removing duplicate members while
// preserving order. Each part is kept whole, even when it is itself a union.
func tsUnionParts(parts []string) string {
	seen := make(map[string]bool, len(parts))
	out := parts[:0]
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || seen[part] {
			continue
		}
		seen[part] = true
		out = append(out, part)
	}
	return strings.Join(out, " | ")
}
