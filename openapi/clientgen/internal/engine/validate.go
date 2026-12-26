package engine

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

// validateDocumentSchemas rejects schema constructs the generator cannot
// represent. Validation walks every schema position, including content types
// that generation would not select, so unsupported constructs fail instead of
// being dropped.
func validateDocumentSchemas(doc *openapi.Document) error {
	if doc == nil {
		return nil
	}
	if len(doc.Components.Callbacks) > 0 {
		return fmt.Errorf("clientgen: #/components/callbacks: callbacks are not supported")
	}
	if len(doc.Components.Links) > 0 {
		return fmt.Errorf("clientgen: #/components/links: links are not supported")
	}
	if len(doc.Components.PathItems) > 0 {
		return fmt.Errorf("clientgen: #/components/pathItems: path item components are not supported")
	}
	if len(doc.Webhooks) > 0 {
		return fmt.Errorf("clientgen: #/webhooks: webhooks are not supported")
	}

	names := make([]string, 0, len(doc.Components.Schemas))
	for name := range doc.Components.Schemas {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := validateSchemaAt(
			doc.Components.Schemas[name],
			JSONPointer("components", "schemas", name),
			0,
		); err != nil {
			return err
		}
	}

	responseNames := make([]string, 0, len(doc.Components.Responses))
	for name := range doc.Components.Responses {
		responseNames = append(responseNames, name)
	}
	sort.Strings(responseNames)
	for _, name := range responseNames {
		if err := validateResponseSchemas(
			doc.Components.Responses[name],
			JSONPointer("components", "responses", name),
		); err != nil {
			return err
		}
	}

	parameterNames := make([]string, 0, len(doc.Components.Parameters))
	for name := range doc.Components.Parameters {
		parameterNames = append(parameterNames, name)
	}
	sort.Strings(parameterNames)
	for _, name := range parameterNames {
		if err := validateParameterSchemas(
			doc.Components.Parameters[name],
			JSONPointer("components", "parameters", name),
		); err != nil {
			return err
		}
	}

	bodyNames := make([]string, 0, len(doc.Components.RequestBodies))
	for name := range doc.Components.RequestBodies {
		bodyNames = append(bodyNames, name)
	}
	sort.Strings(bodyNames)
	for _, name := range bodyNames {
		if err := validateRequestBodySchemas(
			doc.Components.RequestBodies[name],
			JSONPointer("components", "requestBodies", name),
			doc.Components.Schemas,
		); err != nil {
			return err
		}
	}

	headerNames := make([]string, 0, len(doc.Components.Headers))
	for name := range doc.Components.Headers {
		headerNames = append(headerNames, name)
	}
	sort.Strings(headerNames)
	for _, name := range headerNames {
		if err := validateHeaderSchema(
			doc.Components.Headers[name],
			JSONPointer("components", "headers", name),
		); err != nil {
			return err
		}
	}

	paths := make([]string, 0, len(doc.Paths))
	for path := range doc.Paths {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		if err := validatePathSchemas(doc.Paths[path], path, doc.Components.Schemas); err != nil {
			return err
		}
	}
	return nil
}

func validatePathSchemas(item *openapi.PathItem, path string, components map[string]*openapi.Schema) error {
	if item == nil {
		return nil
	}
	for i, parameter := range item.Parameters {
		if err := validateParameterSchemas(
			parameter,
			JSONPointer("paths", path, "parameters", fmt.Sprint(i)),
		); err != nil {
			return err
		}
	}
	for _, method := range operationMethods {
		op := method.get(item)
		if op == nil {
			continue
		}
		ptr := JSONPointer("paths", path, strings.ToLower(method.name))
		if len(op.Callbacks) > 0 {
			return fmt.Errorf("clientgen: %s/callbacks: callbacks are not supported", ptr)
		}
		for i, parameter := range op.Parameters {
			if err := validateParameterSchemas(parameter, ptr+"/parameters/"+fmt.Sprint(i)); err != nil {
				return err
			}
		}
		if err := validateRequestBodySchemas(op.RequestBody, ptr+"/requestBody", components); err != nil {
			return err
		}
		statuses := make([]string, 0, len(op.Responses))
		for status := range op.Responses {
			statuses = append(statuses, status)
		}
		sort.Strings(statuses)
		for _, status := range statuses {
			if err := validateResponseSchemas(op.Responses[status], ptr+"/responses/"+EscapePointerToken(status)); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateParameterSchemas(parameter *openapi.Parameter, ptr string) error {
	if parameter == nil || parameter.Ref != "" {
		// Reference Object siblings are ignored.
		return nil
	}
	if len(parameter.Content) > 0 {
		return fmt.Errorf("clientgen: %s/content: parameter content is not supported", ptr)
	}
	if err := validateSchemaAt(parameter.Schema, ptr+"/schema", 0); err != nil {
		return err
	}
	return nil
}

func validateRequestBodySchemas(
	body *openapi.RequestBody,
	ptr string,
	components map[string]*openapi.Schema,
) error {
	if body == nil || body.Ref != "" {
		// Reference Object siblings are ignored.
		return nil
	}
	if err := validateContentSchemas(body.Content, ptr+"/content"); err != nil {
		return err
	}
	names := make([]string, 0, len(body.Content))
	for name := range body.Content {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		mediaType := body.Content[name]
		if mediaType == nil {
			continue
		}
		_, kind := bodyMediaRank(MediaBase(name))
		if kind == BodyText {
			if err := validateTextBodySchema(
				mediaType.Schema,
				components,
				"clientgen: "+ptr+"/content/"+EscapePointerToken(name)+": ",
			); err != nil {
				return err
			}
		}
		if kind != BodyForm && kind != BodyMultipart {
			if len(mediaType.Encoding) > 0 {
				return fmt.Errorf(
					"clientgen: %s/content/%s: encoding is only supported for form bodies",
					ptr, EscapePointerToken(name),
				)
			}
			continue
		}
		if _, err := buildFormEncodings(
			mediaType.Schema,
			kind,
			mediaType.Encoding,
			components,
			"clientgen: "+ptr+"/content/"+EscapePointerToken(name)+": ",
		); err != nil {
			return err
		}
	}
	return nil
}

func validateResponseSchemas(response *openapi.Response, ptr string) error {
	if response == nil || response.Ref != "" {
		// Reference Object siblings are ignored.
		return nil
	}
	if len(response.Links) > 0 {
		return fmt.Errorf("clientgen: %s/links: links are not supported", ptr)
	}
	contentTypes := make([]string, 0, len(response.Content))
	for name := range response.Content {
		contentTypes = append(contentTypes, name)
	}
	sort.Strings(contentTypes)
	for _, name := range contentTypes {
		mediaType := response.Content[name]
		if mediaType == nil {
			continue
		}
		for _, encoding := range mediaType.Encoding {
			if encoding != nil {
				return fmt.Errorf(
					"clientgen: %s/content/%s/encoding: encoding is not supported for responses",
					ptr, EscapePointerToken(name),
				)
			}
		}
	}
	if err := validateContentSchemas(response.Content, ptr+"/content"); err != nil {
		return err
	}
	names := make([]string, 0, len(response.Headers))
	for name := range response.Headers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := validateHeaderSchema(
			response.Headers[name],
			ptr+"/headers/"+EscapePointerToken(name),
		); err != nil {
			return err
		}
	}
	return nil
}

func validateHeaderSchema(header *openapi.Header, ptr string) error {
	if header == nil || header.Ref != "" {
		// Reference Object siblings are ignored.
		return nil
	}
	if len(header.Content) > 0 {
		return fmt.Errorf("clientgen: %s/content: header content is not supported", ptr)
	}
	return validateSchemaAt(header.Schema, ptr+"/schema", 0)
}

func validateContentSchemas(content map[string]*openapi.MediaType, ptr string) error {
	names := make([]string, 0, len(content))
	for name := range content {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		mediaType := content[name]
		if mediaType == nil {
			continue
		}
		if err := validateSchemaAt(
			mediaType.Schema,
			ptr+"/"+EscapePointerToken(name)+"/schema",
			0,
		); err != nil {
			return err
		}
		encodingNames := make([]string, 0, len(mediaType.Encoding))
		for encodingName := range mediaType.Encoding {
			encodingNames = append(encodingNames, encodingName)
		}
		sort.Strings(encodingNames)
		for _, encodingName := range encodingNames {
			encoding := mediaType.Encoding[encodingName]
			if encoding == nil {
				continue
			}
			headerNames := make([]string, 0, len(encoding.Headers))
			for headerName := range encoding.Headers {
				headerNames = append(headerNames, headerName)
			}
			sort.Strings(headerNames)
			for _, headerName := range headerNames {
				if err := validateHeaderSchema(
					encoding.Headers[headerName],
					ptr+"/"+EscapePointerToken(name)+"/encoding/"+EscapePointerToken(encodingName)+"/headers/"+EscapePointerToken(headerName),
				); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func validateSchemaAt(schema *openapi.Schema, ptr string, depth int) error {
	if schema == nil {
		return nil
	}
	if schema.IsBoolean() {
		return nil
	}
	if depth > MaxSchemaDepth {
		return fmt.Errorf("clientgen: %s: schema is too deep or cyclic", ptr)
	}
	if keywords := schema.UnrecognizedKeywords(); len(keywords) > 0 {
		return fmt.Errorf(
			"clientgen: %s: unsupported schema keywords: %s",
			ptr, strings.Join(keywords, ", "),
		)
	}
	if schema.Not != nil {
		return fmt.Errorf("clientgen: %s: not is not supported", ptr)
	}
	seenTypes := make(map[string]bool, len(schema.Type))
	for _, typ := range schema.Type {
		switch typ {
		case openapi.TypeArray, openapi.TypeBoolean, openapi.TypeInteger,
			openapi.TypeNull, openapi.TypeNumber, openapi.TypeObject, openapi.TypeString:
		default:
			return fmt.Errorf("clientgen: %s: unsupported type %q", ptr, typ)
		}
		if seenTypes[typ] {
			return fmt.Errorf("clientgen: %s: duplicate type %q", ptr, typ)
		}
		seenTypes[typ] = true
	}
	if schema.Ref != "" {
		if err := validateRefSiblings(schema, ptr); err != nil {
			return err
		}
	}
	if schema.Discriminator != nil && len(schema.AllOf) > 0 {
		return fmt.Errorf(
			"clientgen: %s: discriminator on allOf is not supported; move it to a oneOf schema",
			ptr,
		)
	}
	if len(schema.OneOf) > 0 && len(schema.AnyOf) > 0 {
		return fmt.Errorf("clientgen: %s: oneOf and anyOf cannot be combined", ptr)
	}
	if (len(schema.OneOf) > 0 || len(schema.AnyOf) > 0) &&
		slices.Contains(schema.Type, openapi.TypeNull) {
		return fmt.Errorf(
			"clientgen: %s: nullable oneOf or anyOf is not supported; add a null variant",
			ptr,
		)
	}

	names := make([]string, 0, len(schema.Properties))
	for name := range schema.Properties {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := validateSchemaAt(
			schema.Properties[name],
			ptr+"/properties/"+EscapePointerToken(name),
			depth+1,
		); err != nil {
			return err
		}
	}
	if err := validateSchemaAt(schema.Items, ptr+"/items", depth+1); err != nil {
		return err
	}
	if err := validateSchemaAt(schema.AdditionalProperties, ptr+"/additionalProperties", depth+1); err != nil {
		return err
	}
	for i, branch := range schema.AllOf {
		if err := validateSchemaAt(branch, ptr+"/allOf/"+fmt.Sprint(i), depth+1); err != nil {
			return err
		}
	}
	for i, branch := range schema.AnyOf {
		if err := validateSchemaAt(branch, ptr+"/anyOf/"+fmt.Sprint(i), depth+1); err != nil {
			return err
		}
	}
	for i, branch := range schema.OneOf {
		if err := validateSchemaAt(branch, ptr+"/oneOf/"+fmt.Sprint(i), depth+1); err != nil {
			return err
		}
	}
	return nil
}

func NullableAnyOf(schema *openapi.Schema) bool {
	if len(schema.AnyOf) != 2 {
		return false
	}
	return IsNullSchema(schema.AnyOf[0]) || IsNullSchema(schema.AnyOf[1])
}

func validateRefSiblings(schema *openapi.Schema, ptr string) error {
	var unsupported []string
	if len(schema.Type) > 0 {
		unsupported = append(unsupported, "type")
	}
	if schema.Format != "" {
		unsupported = append(unsupported, "format")
	}
	if schema.Items != nil {
		unsupported = append(unsupported, "items")
	}
	if schema.Properties != nil {
		unsupported = append(unsupported, "properties")
	}
	if schema.AdditionalProperties != nil {
		unsupported = append(unsupported, "additionalProperties")
	}
	if len(schema.Required) > 0 {
		unsupported = append(unsupported, "required")
	}
	if len(schema.Enum) > 0 {
		unsupported = append(unsupported, "enum")
	}
	if len(schema.AnyOf) > 0 {
		unsupported = append(unsupported, "anyOf")
	}
	if len(schema.OneOf) > 0 {
		unsupported = append(unsupported, "oneOf")
	}
	if schema.Discriminator != nil {
		unsupported = append(unsupported, "discriminator")
	}
	if schema.MinLength != nil {
		unsupported = append(unsupported, "minLength")
	}
	if schema.MaxLength != nil {
		unsupported = append(unsupported, "maxLength")
	}
	if schema.Pattern != "" {
		unsupported = append(unsupported, "pattern")
	}
	if schema.Minimum != nil {
		unsupported = append(unsupported, "minimum")
	}
	if schema.Maximum != nil {
		unsupported = append(unsupported, "maximum")
	}
	if schema.ExclusiveMinimum != nil {
		unsupported = append(unsupported, "exclusiveMinimum")
	}
	if schema.ExclusiveMaximum != nil {
		unsupported = append(unsupported, "exclusiveMaximum")
	}
	if schema.MultipleOf != nil {
		unsupported = append(unsupported, "multipleOf")
	}
	if schema.MinItems != nil {
		unsupported = append(unsupported, "minItems")
	}
	if schema.MaxItems != nil {
		unsupported = append(unsupported, "maxItems")
	}
	if schema.UniqueItems {
		unsupported = append(unsupported, "uniqueItems")
	}
	if schema.MinProperties != nil {
		unsupported = append(unsupported, "minProperties")
	}
	if schema.MaxProperties != nil {
		unsupported = append(unsupported, "maxProperties")
	}
	if schema.Const != nil {
		unsupported = append(unsupported, "const")
	}
	if schema.Default != nil {
		unsupported = append(unsupported, "default")
	}
	if len(schema.Examples) > 0 {
		unsupported = append(unsupported, "examples")
	}
	if schema.ContentEncoding != "" {
		unsupported = append(unsupported, "contentEncoding")
	}
	if schema.ContentMediaType != "" {
		unsupported = append(unsupported, "contentMediaType")
	}
	if len(unsupported) > 0 {
		return fmt.Errorf(
			"clientgen: %s: $ref has unsupported sibling keywords: %s",
			ptr, strings.Join(unsupported, ", "),
		)
	}
	return nil
}
