package typescript

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

// resolvedSchemaTypes returns the non-null JSON types of schema after
// resolving references, allOf merges, and nullable anyOf wrappers.
func (b *tsBuilder) resolvedSchemaTypes(
	schema *openapi.Schema,
	ptr string,
	depth int,
) (openapi.Type, error) {
	if schema == nil || depth > engine.MaxSchemaDepth {
		return nil, nil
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
		return b.resolvedSchemaTypes(target, ptr, depth+1)
	}
	if len(schema.AnyOf) == 2 {
		switch {
		case engine.IsNullSchema(schema.AnyOf[0]):
			return b.resolvedSchemaTypes(schema.AnyOf[1], ptr, depth+1)
		case engine.IsNullSchema(schema.AnyOf[1]):
			return b.resolvedSchemaTypes(schema.AnyOf[0], ptr, depth+1)
		}
	}

	types := effectiveTypes(schema)
	result := make(openapi.Type, 0, len(types))
	for _, typ := range types {
		if typ != openapi.TypeNull {
			result = append(result, typ)
		}
	}
	return result, nil
}

func (b *tsBuilder) isArraySchema(schema *openapi.Schema, ptr string) (bool, error) {
	types, err := b.resolvedSchemaTypes(schema, ptr, 0)
	if err != nil || len(types) != 1 {
		return false, err
	}
	return types[0] == openapi.TypeArray, nil
}

func (b *tsBuilder) isIntegerSchema(schema *openapi.Schema, ptr string) (bool, error) {
	types, err := b.resolvedSchemaTypes(schema, ptr, 0)
	if err != nil || len(types) != 1 {
		return false, err
	}
	return types[0] == openapi.TypeInteger, nil
}

// headerType maps a response header schema to a TypeScript primitive and the
// parser used when a header is present.
func (b *tsBuilder) headerType(schema *openapi.Schema, ptr string) (string, string, error) {
	return b.headerTypeDepth(schema, ptr, 0)
}

func (b *tsBuilder) headerTypeDepth(
	schema *openapi.Schema,
	ptr string,
	depth int,
) (string, string, error) {
	if schema == nil {
		return "string", "string", nil
	}
	if depth > engine.MaxSchemaDepth {
		return "", "", fmt.Errorf("clientgen: %s: response header schema is too deep", ptr)
	}
	if len(schema.AllOf) > 0 {
		merged, err := engine.MergeAllOf(schema, b.components, ptr)
		if err != nil {
			return "", "", err
		}
		schema = merged
	}
	if schema.Ref != "" {
		name, err := engine.ComponentNameFromRef(schema.Ref)
		if err != nil {
			return "", "", fmt.Errorf("clientgen: %s: %w", ptr, err)
		}
		target := b.components[name]
		if target == nil {
			return "", "", fmt.Errorf(
				"clientgen: %s: reference to missing component %q",
				ptr, name,
			)
		}
		return b.headerTypeDepth(target, ptr, depth+1)
	}
	if len(schema.AnyOf) == 2 {
		switch {
		case engine.IsNullSchema(schema.AnyOf[0]):
			return b.headerTypeDepth(schema.AnyOf[1], ptr, depth+1)
		case engine.IsNullSchema(schema.AnyOf[1]):
			return b.headerTypeDepth(schema.AnyOf[0], ptr, depth+1)
		}
	}
	if len(schema.AnyOf) > 0 || len(schema.OneOf) > 0 {
		return "", "", fmt.Errorf("clientgen: %s: union schemas are not supported in response headers", ptr)
	}
	if schema.IsFalse() {
		return "", "", fmt.Errorf("clientgen: %s: false schemas are not supported", ptr)
	}

	types := effectiveTypes(schema)
	nonNull := 0
	for _, typ := range types {
		if typ != openapi.TypeNull {
			nonNull++
		}
	}
	if nonNull > 1 {
		return "", "", fmt.Errorf("clientgen: %s: union schemas are not supported in response headers", ptr)
	}
	for _, typ := range types {
		if typ == openapi.TypeNull {
			continue
		}
		switch typ {
		case openapi.TypeString:
			if schema.Format == "date-time" {
				return "Date", "date", nil
			}
			return "string", "string", nil
		case openapi.TypeInteger, openapi.TypeNumber:
			return "number", "number", nil
		case openapi.TypeBoolean:
			return "boolean", "boolean", nil
		}
	}
	return "string", "string", nil
}

// multipartFiles returns the wire names of multipart body members that hold
// byte data and must be written as file parts. Base64 is true for members
// declared with format byte.
func (b *tsBuilder) multipartFiles(schema *openapi.Schema, ptr string) ([]tsMultipartFile, error) {
	resolved, err := b.resolveFormRoot(schema, ptr, 0)
	if err != nil {
		return nil, err
	}
	if resolved == nil || len(resolved.Properties) == 0 {
		return nil, nil
	}
	names := make([]string, 0, len(resolved.Properties))
	for name := range resolved.Properties {
		names = append(names, name)
	}
	sort.Strings(names)

	var files []tsMultipartFile
	for _, name := range names {
		member, err := b.resolveFormRoot(
			resolved.Properties[name],
			ptr+"/properties/"+engine.EscapePointerToken(name),
			0,
		)
		if err != nil {
			return nil, err
		}
		file, base64, err := b.binaryFormMember(member)
		if err != nil {
			return nil, err
		}
		if file {
			files = append(files, tsMultipartFile{Name: name, Base64: base64})
		}
	}
	return files, nil
}

// binaryFormMember reports whether schema is a file member and, when it is,
// whether string values use base64 byte encoding.
func (b *tsBuilder) binaryFormMember(schema *openapi.Schema) (bool, bool, error) {
	if schema == nil {
		return false, false, nil
	}
	types := effectiveTypes(schema)
	var only string
	for _, typ := range types {
		if typ == openapi.TypeNull {
			continue
		}
		if only != "" {
			return false, false, nil
		}
		only = typ
	}
	switch only {
	case openapi.TypeString:
		switch schema.Format {
		case "byte":
			return true, true, nil
		case "binary":
			return true, false, nil
		default:
			return false, false, nil
		}
	case openapi.TypeArray:
		if schema.Items == nil {
			return false, false, nil
		}
		items, err := b.resolveFormRoot(schema.Items, "multipart items", 0)
		if err != nil {
			return false, false, err
		}
		return b.binaryFormMember(items)
	default:
		return false, false, nil
	}
}

func (b *tsBuilder) resolveFormRoot(
	schema *openapi.Schema,
	ptr string,
	depth int,
) (*openapi.Schema, error) {
	if schema == nil || depth > engine.MaxSchemaDepth {
		return nil, fmt.Errorf("clientgen: %s: schema is too deep or cyclic", ptr)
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
		return b.resolveFormRoot(target, ptr, depth+1)
	}
	if engine.NullableAnyOf(schema) {
		if engine.IsNullSchema(schema.AnyOf[0]) {
			return b.resolveFormRoot(schema.AnyOf[1], ptr, depth+1)
		}
		return b.resolveFormRoot(schema.AnyOf[0], ptr, depth+1)
	}
	return schema, nil
}

// tsSecurityConstants builds named scheme and scope constants, renaming on
// collision with any other generated declaration.
func tsSecurityConstants(api *engine.API, used map[string]bool) []engine.SecurityConstant {
	schemes := make(map[string]bool)
	scopes := make(map[string]map[string]bool)
	addScope := func(scheme, scope string) {
		if scope == "" {
			return
		}
		if scopes[scheme] == nil {
			scopes[scheme] = make(map[string]bool)
		}
		scopes[scheme][scope] = true
	}

	for name, scheme := range api.SecuritySchemes {
		schemes[name] = true
		if scheme == nil || scheme.Flows == nil {
			continue
		}
		for _, flow := range []*openapi.OAuthFlow{
			scheme.Flows.Implicit,
			scheme.Flows.Password,
			scheme.Flows.ClientCredentials,
			scheme.Flows.AuthorizationCode,
		} {
			if flow == nil {
				continue
			}
			for scope := range flow.Scopes {
				addScope(name, scope)
			}
		}
	}
	for _, operation := range api.Operations {
		for _, requirement := range operation.Security {
			for name, required := range requirement {
				schemes[name] = true
				for _, scope := range required {
					addScope(name, scope)
				}
			}
		}
	}

	schemeNames := make([]string, 0, len(schemes))
	for name := range schemes {
		schemeNames = append(schemeNames, name)
	}
	sort.Strings(schemeNames)

	constants := make([]engine.SecurityConstant, 0, len(schemes))
	for _, name := range schemeNames {
		constName := uniqueTSName("Security"+engine.ExportedOr(name, "Scheme"), used)
		constants = append(constants, engine.SecurityConstant{
			Name:  constName,
			Value: name,
			Doc:   fmt.Sprintf("%s is the %q security scheme.", constName, name),
		})
	}

	scopeSchemes := make([]string, 0, len(scopes))
	for name := range scopes {
		scopeSchemes = append(scopeSchemes, name)
	}
	sort.Strings(scopeSchemes)
	for _, scheme := range scopeSchemes {
		scopeNames := make([]string, 0, len(scopes[scheme]))
		for scope := range scopes[scheme] {
			scopeNames = append(scopeNames, scope)
		}
		sort.Strings(scopeNames)
		for _, scope := range scopeNames {
			constName := uniqueTSName(
				"Scope"+engine.ExportedOr(scheme, "Scheme")+engine.ExportedOr(scope, "Scope"),
				used,
			)
			constants = append(constants, engine.SecurityConstant{
				Name:  constName,
				Value: scope,
				Doc: fmt.Sprintf(
					"%s is the %q scope for the %q security scheme.",
					constName, scope, scheme,
				),
			})
		}
	}
	return constants
}

func uniqueTSName(base string, used map[string]bool) string {
	name := base
	for i := 2; used[name]; i++ {
		name = base + strconv.Itoa(i)
	}
	used[name] = true
	return name
}

// tsResponseAccept returns the Accept header for a set of responses. It is
// empty when the only representation is application/json.
func tsResponseAccept(responses []*engine.Response) string {
	seen := make(map[string]bool)
	var mediaTypes []string
	for _, response := range responses {
		if !response.HasContent || response.MediaType == "" || seen[response.MediaType] {
			continue
		}
		seen[response.MediaType] = true
		mediaTypes = append(mediaTypes, response.MediaType)
	}
	if len(mediaTypes) == 0 {
		return ""
	}
	if len(mediaTypes) == 1 && mediaTypes[0] == "application/json" {
		return ""
	}
	return strings.Join(mediaTypes, ", ")
}

// tsNonNullType removes a top-level null union for values proven non-null.
func tsNonNullType(typ string) string {
	parts := strings.Split(typ, " | ")
	out := parts[:0]
	for _, part := range parts {
		if part != "null" {
			out = append(out, part)
		}
	}
	if len(out) == 0 {
		return typ
	}
	return strings.Join(out, " | ")
}
