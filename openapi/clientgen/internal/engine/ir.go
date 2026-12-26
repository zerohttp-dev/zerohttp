package engine

import (
	"errors"
	"fmt"
	"mime"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

type API struct {
	Info            openapi.Info
	Servers         []openapi.Server
	Components      map[string]*openapi.Schema
	SecuritySchemes map[string]*openapi.SecurityScheme
	Operations      []*Operation
}

type Operation struct {
	ID                string
	Method            string
	Path              string
	Summary           string
	Description       string
	Deprecated        bool
	Tags              []string
	Parameters        []*Parameter
	PathParameters    []*Parameter
	NonPathParameters []*Parameter
	RequestBody       *RequestBody
	Success           *Response
	Successes         []*Response
	Failures          []*Response
	NeedsResult       bool
	Security          []openapi.SecurityRequirement
	Servers           []openapi.Server
	ServerOverride    []openapi.Server
}

type Parameter struct {
	Name          string
	In            string
	Required      bool
	Description   string
	Example       any
	Schema        *openapi.Schema
	Kind          ParameterKind
	Style         string
	Explode       bool
	AllowReserved bool
}

type ParameterKind int

const (
	ParameterScalar ParameterKind = iota
	ParameterArray
	ParameterObject
)

type RequestBody struct {
	Required      bool
	MediaType     string
	Schema        *openapi.Schema
	Kind          BodyKind
	FormEncodings []FormEncoding
}

// FormEncoding overrides how a form body member serializes an array.
// Separator is empty when the member repeats, and otherwise joins elements.
type FormEncoding struct {
	Name        string
	Separator   string
	ContentType string
	Base64      bool
}

type BodyKind int

const (
	BodyJSON BodyKind = iota
	BodyForm
	BodyMultipart
	BodyText
	BodyBinary
	BodyStream
)

type Response struct {
	Status      string
	Description string
	MediaType   string
	Schema      *openapi.Schema
	Headers     map[string]*openapi.Header
	HasContent  bool
	Kind        ResponseKind
}

type ResponseKind int

const (
	ResponseJSON ResponseKind = iota
	ResponseNone
	ResponseText
	ResponseStream
)

var operationMethods = []struct {
	name string
	get  func(*openapi.PathItem) *openapi.Operation
}{
	{http.MethodGet, func(item *openapi.PathItem) *openapi.Operation { return item.Get }},
	{http.MethodPut, func(item *openapi.PathItem) *openapi.Operation { return item.Put }},
	{http.MethodPost, func(item *openapi.PathItem) *openapi.Operation { return item.Post }},
	{http.MethodDelete, func(item *openapi.PathItem) *openapi.Operation { return item.Delete }},
	{http.MethodOptions, func(item *openapi.PathItem) *openapi.Operation { return item.Options }},
	{http.MethodHead, func(item *openapi.PathItem) *openapi.Operation { return item.Head }},
	{http.MethodPatch, func(item *openapi.PathItem) *openapi.Operation { return item.Patch }},
	{http.MethodTrace, func(item *openapi.PathItem) *openapi.Operation { return item.Trace }},
}

// BuildOptions configures IR construction.
type BuildOptions struct {
	// AllowAny permits unconstrained schemas instead of failing generation.
	AllowAny bool
	// RequestMediaType prefers this request body media type when an operation
	// declares it. Empty uses the default JSON-first ranking.
	RequestMediaType string
}

func BuildIR(doc *openapi.Document, opts BuildOptions) (*API, error) {
	if doc == nil {
		return nil, fmt.Errorf("clientgen: nil document")
	}
	if strings.ContainsFunc(doc.OpenAPI, func(r rune) bool {
		return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
	}) {
		return nil, fmt.Errorf("clientgen: OpenAPI version %q contains control or line separator characters", doc.OpenAPI)
	}
	if !supportedOpenAPIVersion(doc.OpenAPI) {
		return nil, fmt.Errorf("clientgen: unsupported OpenAPI version %q", doc.OpenAPI)
	}
	if err := validateDocumentSchemas(doc); err != nil {
		return nil, err
	}

	api := &API{
		Info:            doc.Info,
		Servers:         doc.Servers,
		Components:      doc.Components.Schemas,
		SecuritySchemes: doc.Components.SecuritySchemes,
	}
	if api.Components == nil {
		api.Components = map[string]*openapi.Schema{}
	}

	paths := make([]string, 0, len(doc.Paths))
	for path := range doc.Paths {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	operationIDs := make(map[string]string)
	for _, path := range paths {
		item := doc.Paths[path]
		if item == nil {
			continue
		}
		if item.Ref != "" {
			return nil, fmt.Errorf("clientgen: path %s: $ref path items are not supported", path)
		}
		for _, method := range operationMethods {
			op := method.get(item)
			if op == nil {
				continue
			}

			built, err := buildOperation(doc, item, op, method.name, path, opts)
			if err != nil {
				return nil, err
			}

			route := method.name + " " + path
			if previous, exists := operationIDs[built.ID]; exists {
				return nil, fmt.Errorf(
					"clientgen: duplicate operationId %q for %s and %s",
					built.ID, previous, route,
				)
			}
			operationIDs[built.ID] = route

			api.Operations = append(api.Operations, built)
		}
	}

	return api, nil
}

func buildOperation(
	doc *openapi.Document,
	item *openapi.PathItem,
	op *openapi.Operation,
	method, path string,
	opts BuildOptions,
) (*Operation, error) {
	if strings.TrimSpace(op.OperationID) == "" {
		return nil, fmt.Errorf("clientgen: %s %s: operationId is required", method, path)
	}

	baseParameters, err := resolveParameterList(doc.Components.Parameters, item.Parameters)
	if err != nil {
		return nil, fmt.Errorf("clientgen: %s %s: %w", method, path, err)
	}
	opParameters, err := resolveParameterList(doc.Components.Parameters, op.Parameters)
	if err != nil {
		return nil, fmt.Errorf("clientgen: %s %s: %w", method, path, err)
	}
	merged := mergeParameters(baseParameters, opParameters)
	parameters := make([]*Parameter, 0, len(merged))
	for _, param := range merged {
		if param == nil {
			continue
		}
		built, err := buildParameter(param, doc.Components.Schemas)
		if err != nil {
			return nil, fmt.Errorf("clientgen: %s %s: %w", method, path, err)
		}
		parameters = append(parameters, built)
	}

	pathNames := pathParameterNames(path)
	byPath := make(map[string]*Parameter, len(parameters))
	pathSet := make(map[string]bool, len(pathNames))
	for _, name := range pathNames {
		pathSet[name] = true
	}
	for _, param := range parameters {
		if param.In == "path" {
			byPath[param.Name] = param
		}
	}
	for name := range byPath {
		if !pathSet[name] {
			return nil, fmt.Errorf(
				"clientgen: %s %s: path parameter %q does not appear in the path template",
				method, path, name,
			)
		}
	}

	pathParameters := make([]*Parameter, 0, len(pathNames))
	for _, name := range pathNames {
		param := byPath[name]
		if param == nil {
			return nil, fmt.Errorf(
				"clientgen: %s %s: path parameter %q is not documented",
				method, path, name,
			)
		}
		param.Required = true
		pathParameters = append(pathParameters, param)
	}

	nonPath := make([]*Parameter, 0, len(parameters))
	for _, param := range parameters {
		if param.In == "path" {
			continue
		}
		if param.In == "header" && ignoredHeaderParameter(param.Name) {
			// OpenAPI 3.1 requires Accept, Content-Type, and Authorization
			// header parameters to be ignored.
			continue
		}
		nonPath = append(nonPath, param)
	}

	requestBody, err := resolveRequestBody(doc.Components.RequestBodies, op.RequestBody)
	if err != nil {
		return nil, fmt.Errorf("clientgen: %s %s: %w", method, path, err)
	}
	body, err := buildRequestBody(method, path, requestBody, doc.Components.Schemas, opts)
	if err != nil {
		return nil, err
	}

	responses, err := resolveResponses(doc.Components.Responses, doc.Components.Headers, op.Responses)
	if err != nil {
		return nil, fmt.Errorf("clientgen: %s %s: %w", method, path, err)
	}
	successes, err := buildResponses(method, path, responses, opts.AllowAny)
	if err != nil {
		return nil, err
	}
	failures, err := buildFailures(method, path, responses, opts.AllowAny)
	if err != nil {
		return nil, err
	}
	if method == http.MethodHead {
		// HTTP HEAD responses never carry a body, even when the operation
		// documents the representation a GET would return.
		for _, response := range slices.Concat(successes, failures) {
			response.HasContent = false
			response.MediaType = ""
			response.Schema = nil
			response.Kind = ResponseNone
		}
	}
	success := successes[0]
	needResult := len(successes) > 1
	for _, candidate := range successes {
		if len(candidate.Headers) > 0 {
			needResult = true
		}
	}
	if needResult {
		for _, candidate := range successes {
			if candidate.Kind == ResponseStream {
				return nil, fmt.Errorf(
					"clientgen: %s %s: streaming responses cannot be combined with multiple success statuses or response headers",
					method, path,
				)
			}
		}
	}

	security := op.Security
	if security == nil {
		security = doc.Security
	}

	serverOverride := append([]openapi.Server(nil), op.Servers...)
	if len(serverOverride) == 0 && len(item.Servers) > 0 {
		// Path-level servers only apply when they resolve. A relative
		// override without an absolute document server would make both
		// renderers fail a document that previously generated.
		if _, err := ResolveServerURL(item.Servers[0], defaultServerURL(doc.Servers)); err == nil {
			serverOverride = append([]openapi.Server(nil), item.Servers...)
		}
	}
	servers := serverOverride
	if len(servers) == 0 {
		servers = doc.Servers
	}

	return &Operation{
		ID:                op.OperationID,
		Method:            method,
		Path:              path,
		Summary:           op.Summary,
		Description:       op.Description,
		Deprecated:        op.Deprecated,
		Tags:              append([]string(nil), op.Tags...),
		Parameters:        parameters,
		PathParameters:    pathParameters,
		NonPathParameters: nonPath,
		RequestBody:       body,
		Success:           success,
		Successes:         successes,
		Failures:          failures,
		NeedsResult:       needResult,
		Security:          cloneSecurity(security),
		Servers:           append([]openapi.Server(nil), servers...),
		ServerOverride:    serverOverride,
	}, nil
}

func buildParameter(param *openapi.Parameter, components map[string]*openapi.Schema) (*Parameter, error) {
	if strings.TrimSpace(param.Name) == "" {
		return nil, fmt.Errorf("parameter name must not be empty")
	}
	switch param.In {
	case "path", "query", "header", "cookie":
	default:
		return nil, fmt.Errorf("parameter %q has unsupported location %q", param.Name, param.In)
	}
	if param.Schema == nil {
		if len(param.Content) > 0 {
			return nil, fmt.Errorf("parameter %q uses content instead of schema", param.Name)
		}
		return nil, fmt.Errorf("parameter %q has no schema", param.Name)
	}

	kind, err := parameterSchemaKind(param.Schema, components, 0)
	if err != nil {
		return nil, fmt.Errorf("parameter %q: %w", param.Name, err)
	}
	style, explode, err := parameterSerialization(param, kind)
	if err != nil {
		return nil, fmt.Errorf("parameter %q: %w", param.Name, err)
	}
	if param.In == "path" && kind != ParameterScalar {
		return nil, fmt.Errorf("parameter %q: %s path parameters are not supported", param.Name, parameterKindName(kind))
	}
	if param.In == "header" && !validHTTPToken(param.Name) {
		return nil, fmt.Errorf("parameter %q: not a valid HTTP header name", param.Name)
	}

	required := param.Required
	if param.In == "path" {
		required = true
	}
	return &Parameter{
		Name:          param.Name,
		In:            param.In,
		Required:      required,
		Description:   param.Description,
		Example:       param.Example,
		Schema:        param.Schema,
		Kind:          kind,
		Style:         style,
		Explode:       explode,
		AllowReserved: param.AllowReserved,
	}, nil
}

func parameterSerialization(param *openapi.Parameter, kind ParameterKind) (string, bool, error) {
	defaults := map[string]struct {
		style   string
		explode bool
	}{
		"path":   {style: "simple", explode: false},
		"query":  {style: "form", explode: true},
		"header": {style: "simple", explode: false},
		"cookie": {style: "form", explode: true},
	}
	want := defaults[param.In]
	style := param.Style
	if style == "" {
		style = want.style
	}
	explode := want.explode
	if style == "spaceDelimited" || style == "pipeDelimited" {
		explode = false
	}
	if param.Explode != nil {
		explode = *param.Explode
	}

	switch param.In {
	case "path":
		if style != "simple" {
			return "", false, fmt.Errorf("style %q is not supported for path parameters", style)
		}
	case "query":
		switch style {
		case "form":
		case "spaceDelimited", "pipeDelimited":
			if kind != ParameterArray {
				return "", false, fmt.Errorf("style %q requires an array parameter", style)
			}
			if explode {
				return "", false, fmt.Errorf("style %q requires explode=false", style)
			}
		case "deepObject":
			if kind != ParameterObject {
				return "", false, errors.New("style deepObject requires an object parameter")
			}
			if !explode {
				return "", false, errors.New("style deepObject requires explode=true")
			}
		default:
			return "", false, fmt.Errorf("style %q is not supported for query parameters", style)
		}
	case "header":
		if style != "simple" {
			return "", false, fmt.Errorf("style %q is not supported for header parameters", style)
		}
	case "cookie":
		if style != "form" {
			return "", false, fmt.Errorf("style %q is not supported for cookie parameters", style)
		}
		if kind == ParameterObject {
			return "", false, errors.New("object cookie parameters are not supported")
		}
	}

	if param.AllowReserved {
		if param.In != "query" {
			return "", false, errors.New("allowReserved is only supported for query parameters")
		}
		if kind != ParameterScalar {
			return "", false, errors.New("allowReserved is only supported for scalar query parameters")
		}
	}
	return style, explode, nil
}

func parameterKindName(kind ParameterKind) string {
	switch kind {
	case ParameterArray:
		return "array"
	case ParameterObject:
		return "object"
	default:
		return "scalar"
	}
}

// parameterSchemaKind classifies a parameter schema as a scalar, array, or
// object and rejects shapes this generator cannot serialize.
func parameterSchemaKind(schema *openapi.Schema, components map[string]*openapi.Schema, depth int) (ParameterKind, error) {
	if schema == nil {
		return ParameterScalar, errors.New("schema is missing")
	}
	if schema.IsBoolean() {
		return ParameterScalar, errors.New("boolean schemas are not supported in parameters")
	}
	if depth > MaxSchemaDepth {
		return ParameterScalar, errors.New("schema reference is too deep or cyclic")
	}
	if len(schema.AllOf) > 0 {
		merged, err := MergeAllOf(schema, components, "parameter schema")
		if err != nil {
			return ParameterScalar, err
		}
		schema = merged
	}
	if schema.Ref != "" {
		name, err := ComponentNameFromRef(schema.Ref)
		if err != nil {
			return ParameterScalar, err
		}
		target, ok := components[name]
		if !ok || target == nil {
			return ParameterScalar, fmt.Errorf("reference to missing component %q", name)
		}
		return parameterSchemaKind(target, components, depth+1)
	}
	if len(schema.OneOf) > 0 || schema.Not != nil {
		return ParameterScalar, errors.New("oneOf and not are not supported in parameters")
	}
	if len(schema.AnyOf) > 0 {
		if len(schema.AnyOf) != 2 {
			return ParameterScalar, errors.New("anyOf is only supported for nullable schemas")
		}
		switch {
		case IsNullSchema(schema.AnyOf[0]):
			return parameterSchemaKind(schema.AnyOf[1], components, depth+1)
		case IsNullSchema(schema.AnyOf[1]):
			return parameterSchemaKind(schema.AnyOf[0], components, depth+1)
		default:
			return ParameterScalar, errors.New("anyOf is only supported for nullable schemas")
		}
	}

	types := schema.Type
	if len(types) == 0 {
		switch {
		case schema.Items != nil:
			types = openapi.Type{openapi.TypeArray}
		case schema.Properties != nil || schema.AdditionalProperties != nil:
			types = openapi.Type{openapi.TypeObject}
		default:
			return ParameterScalar, errors.New("schema is unconstrained")
		}
	}

	remaining := make(openapi.Type, 0, len(types))
	for _, t := range types {
		if t != openapi.TypeNull {
			remaining = append(remaining, t)
		}
	}
	if len(remaining) == 0 {
		return ParameterScalar, errors.New("null-only schemas are not supported")
	}
	if len(remaining) != 1 {
		return ParameterScalar, fmt.Errorf("union type %v is not supported", []string(remaining))
	}

	switch remaining[0] {
	case openapi.TypeArray:
		if schema.Items == nil {
			return ParameterScalar, errors.New("array schema has no items")
		}
		itemKind, err := parameterSchemaKind(schema.Items, components, depth+1)
		if err != nil {
			return ParameterScalar, fmt.Errorf("array items: %w", err)
		}
		switch itemKind {
		case ParameterArray:
			return ParameterScalar, errors.New("nested array parameters are not supported")
		case ParameterObject:
			return ParameterScalar, errors.New("array items must be scalar parameters")
		}
		return ParameterArray, nil
	case openapi.TypeObject:
		if schema.AdditionalProperties != nil && !schema.AdditionalProperties.IsFalse() {
			return ParameterScalar, errors.New("object parameters with additionalProperties are not supported")
		}
		if len(schema.Properties) == 0 {
			return ParameterScalar, errors.New("object parameters require properties")
		}
		names := make([]string, 0, len(schema.Properties))
		for name := range schema.Properties {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			property := schema.Properties[name]
			if property == nil {
				return ParameterScalar, fmt.Errorf("object parameter property %q has no schema", name)
			}
			propertyKind, err := parameterSchemaKind(property, components, depth+1)
			if err != nil {
				return ParameterScalar, fmt.Errorf("object parameter property %q: %w", name, err)
			}
			if propertyKind != ParameterScalar {
				return ParameterScalar, fmt.Errorf("object parameter property %q must be scalar", name)
			}
		}
		return ParameterObject, nil
	case openapi.TypeString, openapi.TypeInteger, openapi.TypeNumber, openapi.TypeBoolean:
		return ParameterScalar, nil
	default:
		return ParameterScalar, fmt.Errorf("unsupported parameter type %q", remaining[0])
	}
}

func buildRequestBody(
	method, path string,
	body *openapi.RequestBody,
	components map[string]*openapi.Schema,
	opts BuildOptions,
) (*RequestBody, error) {
	if body == nil {
		return nil, nil
	}

	mediaType, content, kind, ok := pickRequestBodyContent(body.Content, opts.RequestMediaType)
	if !ok {
		return nil, fmt.Errorf("clientgen: %s %s: request body has no supported content", method, path)
	}
	schema := content.Schema
	var (
		encodings []FormEncoding
		err       error
	)
	switch kind {
	case BodyJSON:
		if schema == nil {
			if !opts.AllowAny {
				return nil, fmt.Errorf(
					"clientgen: %s %s: request body %s has no schema (set Options.AllowAny to emit json.RawMessage)",
					method, path, mediaType,
				)
			}
			schema = &openapi.Schema{}
		}
	case BodyText:
		if err := validateTextBodySchema(
			schema,
			components,
			fmt.Sprintf("clientgen: %s %s: request body %s: ", method, path, mediaType),
		); err != nil {
			return nil, err
		}
	case BodyForm, BodyMultipart:
		if schema == nil {
			return nil, fmt.Errorf(
				"clientgen: %s %s: request body %s has no schema",
				method, path, mediaType,
			)
		}
		if len(schema.Type) > 0 && !slices.Contains(schema.Type, openapi.TypeObject) {
			return nil, fmt.Errorf(
				"clientgen: %s %s: request body %s must be an object",
				method, path, mediaType,
			)
		}
		if err := validateFormBody(schema, components, method, path, mediaType); err != nil {
			return nil, err
		}
		encodings, err = buildFormEncodings(
			schema,
			kind,
			content.Encoding,
			components,
			fmt.Sprintf("clientgen: %s %s: request body %s: ", method, path, mediaType),
		)
		if err != nil {
			return nil, err
		}
	}

	return &RequestBody{
		Required:      body.Required,
		MediaType:     mediaType,
		Schema:        schema,
		Kind:          kind,
		FormEncodings: encodings,
	}, nil
}

const responseRefPrefix = "#/components/responses/"

// resolveResponses replaces response and response header references with the
// components they name. Referenced response objects are cloned before their
// headers are replaced so the document is not mutated.
func resolveResponses(
	components map[string]*openapi.Response,
	headers map[string]*openapi.Header,
	responses openapi.Responses,
) (openapi.Responses, error) {
	resolved := make(openapi.Responses, len(responses))
	for status, response := range responses {
		target, err := resolveResponse(components, response)
		if err != nil {
			return nil, fmt.Errorf("response %s: %w", status, err)
		}
		if target != nil && len(target.Headers) > 0 {
			resolvedHeaders, headerErr := resolveHeaderMap(headers, target.Headers)
			if headerErr != nil {
				return nil, fmt.Errorf("response %s: %w", status, headerErr)
			}
			clone := *target
			clone.Headers = resolvedHeaders
			target = &clone
		}
		resolved[status] = target
	}
	return resolved, nil
}

func resolveResponse(components map[string]*openapi.Response, response *openapi.Response) (*openapi.Response, error) {
	seen := make(map[string]bool)
	for response != nil && response.Ref != "" {
		if seen[response.Ref] {
			return nil, fmt.Errorf("cyclic response reference %q", response.Ref)
		}
		seen[response.Ref] = true

		name, ok := strings.CutPrefix(response.Ref, responseRefPrefix)
		if !ok || name == "" {
			return nil, fmt.Errorf("unsupported response reference %q", response.Ref)
		}
		next := components[name]
		if next == nil {
			return nil, fmt.Errorf("response component %q is missing", name)
		}
		response = next
	}
	return response, nil
}

func buildSuccess(method, path string, responses openapi.Responses, allowAny bool) (*Response, error) {
	successes, err := buildResponses(method, path, responses, allowAny)
	if err != nil {
		return nil, err
	}
	return successes[0], nil
}

// buildResponses returns every documented 2xx response and 304 Not Modified,
// with a wildcard 2XX last. Statuses may carry different bodies and headers.
func buildResponses(method, path string, responses openapi.Responses, allowAny bool) ([]*Response, error) {
	type entry struct {
		status string
		resp   *openapi.Response
		code   int
	}

	var entries []entry
	for status, resp := range responses {
		if resp == nil || isExtensionKey(status) {
			continue
		}
		if !validResponseStatus(status) {
			return nil, responseStatusError(method, path, status)
		}
		if status == "default" {
			continue
		}
		if status == "2XX" {
			entries = append(entries, entry{status: status, resp: resp, code: 300})
			continue
		}
		if status == "304" {
			entries = append(entries, entry{status: status, resp: resp, code: 304})
			continue
		}
		code, err := strconv.Atoi(status)
		if err != nil || code < 200 || code > 299 {
			continue
		}
		entries = append(entries, entry{status: status, resp: resp, code: code})
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("clientgen: %s %s: no 2xx response is documented", method, path)
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].code < entries[j].code
	})

	successes := make([]*Response, 0, len(entries))
	for _, e := range entries {
		response, err := buildResponse(method, path, e.status, e.resp, allowAny)
		if err != nil {
			return nil, err
		}
		successes = append(successes, response)
	}
	return successes, nil
}

// buildFailures returns every documented non-2xx response except 304 Not
// Modified, which is a successful result. Exact codes come first, then status
// ranges, then default. A failure response that is not decodable as JSON or
// text contributes only its status, headers, and raw body.
func buildFailures(method, path string, responses openapi.Responses, allowAny bool) ([]*Response, error) {
	type entry struct {
		status string
		resp   *openapi.Response
		rank   int
		code   int
	}

	entries := make([]entry, 0, len(responses))
	for status, resp := range responses {
		if resp == nil || isExtensionKey(status) {
			continue
		}
		if !validResponseStatus(status) {
			return nil, responseStatusError(method, path, status)
		}
		switch {
		case status == "default":
			entries = append(entries, entry{status: status, resp: resp, rank: 2})
		case status == "304":
			// 304 Not Modified is a successful result, not a failure.
			continue
		case isStatusRange(status, '1'), isStatusRange(status, '3'),
			isStatusRange(status, '4'), isStatusRange(status, '5'):
			entries = append(entries, entry{status: status, resp: resp, rank: 1, code: int(status[0] - '0')})
		default:
			code, err := strconv.Atoi(status)
			if err != nil || code < 100 || code > 599 || (code >= 200 && code <= 299) {
				continue
			}
			entries = append(entries, entry{status: status, resp: resp, code: code})
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].rank != entries[j].rank {
			return entries[i].rank < entries[j].rank
		}
		if entries[i].code != entries[j].code {
			return entries[i].code < entries[j].code
		}
		return entries[i].status < entries[j].status
	})

	failures := make([]*Response, 0, len(entries))
	for _, e := range entries {
		response, err := buildResponse(method, path, e.status, e.resp, allowAny)
		if err != nil {
			return nil, err
		}
		failures = append(failures, response)
	}
	return failures, nil
}

func isStatusRange(status string, first byte) bool {
	return len(status) == 3 && status[0] == first && status[1] == 'X' && status[2] == 'X'
}

func buildResponse(method, path, status string, resp *openapi.Response, allowAny bool) (*Response, error) {
	if err := validateResponseHeaderNames(method, path, status, resp.Headers); err != nil {
		return nil, err
	}
	response := &Response{
		Status:      status,
		Description: resp.Description,
		Headers:     resp.Headers,
	}
	if status == "304" || status == "204" || status == "205" ||
		method == "HEAD" || len(resp.Content) == 0 {
		// 304, 204, and 205 responses never carry a body. HEAD responses
		// discard any documented body. The schema is not validated.
		response.Kind = ResponseNone
		return response, nil
	}

	mediaType, content, kind, ok := pickResponseContent(resp.Content)
	if !ok {
		return nil, fmt.Errorf(
			"clientgen: %s %s: response %s has no supported content",
			method, path, status,
		)
	}
	schema := content.Schema
	if kind == ResponseJSON && schema == nil {
		if !allowAny {
			return nil, fmt.Errorf(
				"clientgen: %s %s: response %s %s has no schema (set Options.AllowAny to emit json.RawMessage)",
				method, path, status, mediaType,
			)
		}
		schema = &openapi.Schema{}
	}
	response.MediaType = mediaType
	response.Schema = schema
	response.HasContent = true
	response.Kind = kind
	return response, nil
}

// validateFormBody rejects schemas that FormBody and MultipartBody cannot
// encode at runtime: a root other than an object, nested arrays, and mixed
// fixed and additional properties.
func validateFormBody(
	schema *openapi.Schema,
	components map[string]*openapi.Schema,
	method, path, mediaType string,
) error {
	prefix := fmt.Sprintf("clientgen: %s %s: request body %s: ", method, path, mediaType)
	resolved, err := resolveFormSchema(schema, components, prefix, 0, map[string]bool{})
	if err != nil {
		return err
	}
	if !formObjectSchema(resolved) {
		return errors.New(prefix + "schema must be an object")
	}
	if len(resolved.Properties) > 0 &&
		resolved.AdditionalProperties != nil &&
		!resolved.AdditionalProperties.IsFalse() {
		return errors.New(prefix + "nested additionalProperties are not supported")
	}
	names := make([]string, 0, len(resolved.Properties))
	for name := range resolved.Properties {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		member, err := resolveFormSchema(
			resolved.Properties[name],
			components,
			prefix+"property "+strconv.Quote(name)+": ",
			0,
			map[string]bool{},
		)
		if err != nil {
			return err
		}
		if err := validateFormMember(member, components, prefix+"property "+strconv.Quote(name)); err != nil {
			return err
		}
	}
	if resolved.AdditionalProperties != nil && !resolved.AdditionalProperties.IsFalse() {
		member, err := resolveFormSchema(
			resolved.AdditionalProperties,
			components,
			prefix+"additionalProperties: ",
			0,
			map[string]bool{},
		)
		if err != nil {
			return err
		}
		if err := validateFormMember(member, components, prefix+"additionalProperties"); err != nil {
			return err
		}
	}
	return nil
}

func validateTextBodySchema(
	schema *openapi.Schema,
	components map[string]*openapi.Schema,
	prefix string,
) error {
	if schema == nil {
		return nil
	}
	resolved, err := resolveFormSchema(schema, components, prefix, 0, map[string]bool{})
	if err != nil {
		return err
	}
	types := formTypes(resolved)
	if len(types) != 1 {
		return errors.New(prefix + "text request body must have a scalar schema")
	}
	switch types[0] {
	case openapi.TypeString, openapi.TypeInteger, openapi.TypeNumber, openapi.TypeBoolean:
		return nil
	default:
		return errors.New(prefix + "text request body must have a scalar schema")
	}
}

// buildFormEncodings validates OpenAPI encoding metadata and returns the
// non-default encodings used by the form runtimes. Byte-format members are
// always listed so the Go runtime writes base64 text instead of a file part.
func buildFormEncodings(
	schema *openapi.Schema,
	kind BodyKind,
	encoding map[string]*openapi.Encoding,
	components map[string]*openapi.Schema,
	prefix string,
) ([]FormEncoding, error) {
	if schema == nil {
		return nil, nil
	}
	resolved, err := resolveFormSchema(schema, components, prefix, 0, map[string]bool{})
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(encoding)+len(resolved.Properties))
	for name := range encoding {
		names = append(names, name)
	}
	for name := range resolved.Properties {
		if _, ok := encoding[name]; !ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	var encodings []FormEncoding
	for _, name := range names {
		item := encoding[name]
		property := resolved.Properties[name]
		if item == nil {
			// No explicit encoding: only byte members need a runtime hint.
			member, err := resolveFormSchema(
				property,
				components,
				prefix+"property "+strconv.Quote(name)+": ",
				0,
				map[string]bool{},
			)
			if err != nil {
				return nil, err
			}
			base64Member, err := formBase64Member(member, components, prefix)
			if err != nil {
				return nil, err
			}
			if base64Member {
				encodings = append(encodings, FormEncoding{Name: name, Base64: true})
			}
			continue
		}
		if property == nil {
			return nil, fmt.Errorf("%sencoding for unknown property %q", prefix, name)
		}
		if len(item.Headers) > 0 {
			return nil, fmt.Errorf(
				"%sencoding for property %q: headers are not supported",
				prefix, name,
			)
		}
		if item.AllowReserved {
			return nil, fmt.Errorf(
				"%sencoding for property %q: allowReserved is not supported",
				prefix, name,
			)
		}

		member, err := resolveFormSchema(
			property,
			components,
			prefix+"property "+strconv.Quote(name)+": ",
			0,
			map[string]bool{},
		)
		if err != nil {
			return nil, err
		}
		types := formTypes(member)
		isArray := len(types) == 1 && types[0] == openapi.TypeArray
		if len(types) == 0 && member.Items != nil {
			isArray = true
		}
		fileMember, err := formFileMember(member, components, prefix)
		if err != nil {
			return nil, err
		}
		base64Member, err := formBase64Member(member, components, prefix)
		if err != nil {
			return nil, err
		}
		switch item.Style {
		case "", "form":
		case "spaceDelimited", "pipeDelimited":
			if !isArray {
				return nil, fmt.Errorf(
					"%sencoding for property %q: style %q applies only to arrays",
					prefix, name, item.Style,
				)
			}
		default:
			return nil, fmt.Errorf(
				"%sencoding for property %q: style %q is not supported",
				prefix, name, item.Style,
			)
		}

		explode := true
		if item.Explode != nil {
			explode = *item.Explode
		}
		if !isArray && !explode {
			return nil, fmt.Errorf(
				"%sencoding for property %q: explode false applies only to arrays",
				prefix, name,
			)
		}

		separator := ""
		if isArray {
			switch {
			case item.Style == "spaceDelimited":
				separator = " "
			case item.Style == "pipeDelimited":
				separator = "|"
			case !explode:
				separator = ","
			}
		}
		if fileMember && separator != "" {
			return nil, fmt.Errorf(
				"%sencoding for property %q: file arrays repeat and cannot be joined",
				prefix, name,
			)
		}
		contentType := item.ContentType
		if contentType != "" && kind != BodyMultipart {
			return nil, fmt.Errorf(
				"%sencoding for property %q: contentType applies only to multipart bodies",
				prefix, name,
			)
		}
		if contentType != "" {
			base := MediaBase(contentType)
			if !fileMember && base != "application/json" && !strings.HasSuffix(base, "+json") {
				return nil, fmt.Errorf(
					"%sencoding for property %q: contentType must be JSON for non-file members",
					prefix, name,
				)
			}
			if _, _, err := mime.ParseMediaType(contentType); err != nil {
				return nil, fmt.Errorf(
					"%sencoding for property %q: invalid contentType: %w",
					prefix, name, err,
				)
			}
			if !fileMember {
				contentType = ""
			}
			if base64Member {
				// Byte members are base64 text parts; content type applies to
				// file parts only.
				contentType = ""
			}
		}
		if separator != "" || (fileMember && contentType != "") || base64Member {
			encodings = append(encodings, FormEncoding{
				Name:        name,
				Separator:   separator,
				ContentType: contentType,
				Base64:      base64Member,
			})
		}
	}
	return encodings, nil
}

// formBase64Member reports whether schema is a byte-format string, or an
// array of them, written as base64 text rather than a file part.
func formBase64Member(
	schema *openapi.Schema,
	components map[string]*openapi.Schema,
	prefix string,
) (bool, error) {
	types := formTypes(schema)
	if len(types) == 0 && schema.Items != nil {
		types = openapi.Type{openapi.TypeArray}
	}
	if len(types) == 1 && types[0] == openapi.TypeArray && schema.Items != nil {
		items, err := resolveFormSchema(schema.Items, components, prefix, 0, map[string]bool{})
		if err != nil {
			return false, err
		}
		schema = items
		types = formTypes(schema)
	}
	return len(types) == 1 && types[0] == openapi.TypeString &&
		len(schema.Enum) == 0 && schema.Format == "byte", nil
}

func formFileMember(
	schema *openapi.Schema,
	components map[string]*openapi.Schema,
	prefix string,
) (bool, error) {
	types := formTypes(schema)
	if len(types) == 0 && schema.Items != nil {
		types = openapi.Type{openapi.TypeArray}
	}
	if len(types) == 1 && types[0] == openapi.TypeArray && schema.Items != nil {
		items, err := resolveFormSchema(schema.Items, components, prefix, 0, map[string]bool{})
		if err != nil {
			return false, err
		}
		schema = items
		types = formTypes(schema)
	}
	return len(types) == 1 && types[0] == openapi.TypeString &&
		len(schema.Enum) == 0 &&
		(schema.Format == "binary" || schema.Format == "byte"), nil
}

func validateFormMember(
	schema *openapi.Schema,
	components map[string]*openapi.Schema,
	prefix string,
) error {
	if schema == nil {
		return errors.New(prefix + ": schema is missing")
	}
	resolved, err := resolveFormSchema(schema, components, prefix+": ", 0, map[string]bool{})
	if err != nil {
		return err
	}
	if resolved.IsBoolean() {
		return errors.New(prefix + ": boolean schemas are not supported in form bodies")
	}
	if len(resolved.OneOf) > 0 || resolved.Not != nil ||
		(len(resolved.AnyOf) > 0 && !NullableAnyOf(resolved)) {
		return errors.New(prefix + ": unions are not supported in form bodies")
	}
	types := formTypes(resolved)
	if len(types) == 0 {
		if resolved.Items != nil {
			types = openapi.Type{openapi.TypeArray}
		} else if resolved.Properties != nil || resolved.AdditionalProperties != nil {
			return nil
		} else {
			return nil
		}
	}
	if len(types) != 1 {
		return fmt.Errorf("%s: union type %v is not supported in form bodies", prefix, []string(types))
	}
	switch types[0] {
	case openapi.TypeArray:
		if resolved.Items == nil {
			return nil
		}
		items, err := resolveFormSchema(
			resolved.Items,
			components,
			prefix+" items: ",
			0,
			map[string]bool{},
		)
		if err != nil {
			return err
		}
		itemTypes := formTypes(items)
		if len(itemTypes) == 0 && items.Items != nil {
			itemTypes = openapi.Type{openapi.TypeArray}
		}
		if len(itemTypes) == 1 && itemTypes[0] == openapi.TypeArray {
			return errors.New(prefix + ": nested arrays are not supported in form bodies")
		}
		return nil
	case openapi.TypeObject:
		// Nested objects are encoded as JSON text values.
		return nil
	case openapi.TypeString, openapi.TypeInteger, openapi.TypeNumber, openapi.TypeBoolean:
		return nil
	default:
		return fmt.Errorf("%s: unsupported type %q in a form body", prefix, types[0])
	}
}

func resolveFormSchema(
	schema *openapi.Schema,
	components map[string]*openapi.Schema,
	prefix string,
	depth int,
	refs map[string]bool,
) (*openapi.Schema, error) {
	if schema == nil || depth > MaxSchemaDepth {
		return nil, errors.New(prefix + "schema is too deep or cyclic")
	}
	if len(schema.AllOf) > 0 {
		merged, err := MergeAllOf(schema, components, strings.TrimSuffix(prefix, ": "))
		if err != nil {
			return nil, err
		}
		schema = merged
	}
	if NullableAnyOf(schema) {
		branch := schema.AnyOf[0]
		if IsNullSchema(branch) {
			branch = schema.AnyOf[1]
		}
		return resolveFormSchema(branch, components, prefix, depth+1, refs)
	}
	if schema.Ref == "" {
		return schema, nil
	}
	name, err := ComponentNameFromRef(schema.Ref)
	if err != nil {
		return nil, fmt.Errorf("%s%w", prefix, err)
	}
	if refs[name] {
		return nil, fmt.Errorf("%sreference cycle through component %q", prefix, name)
	}
	target := components[name]
	if target == nil {
		return nil, fmt.Errorf("%sreference to missing component %q", prefix, name)
	}
	refs[name] = true
	return resolveFormSchema(target, components, prefix, depth+1, refs)
}

func formObjectSchema(schema *openapi.Schema) bool {
	types := formTypes(schema)
	if len(types) == 0 {
		return schema.Properties != nil || schema.AdditionalProperties != nil
	}
	return len(types) == 1 && types[0] == openapi.TypeObject
}

func formTypes(schema *openapi.Schema) openapi.Type {
	types := make(openapi.Type, 0, len(schema.Type))
	for _, typ := range schema.Type {
		if typ != openapi.TypeNull {
			types = append(types, typ)
		}
	}
	return types
}

func pickRequestBodyContent(
	content map[string]*openapi.MediaType,
	preferred string,
) (string, *openapi.MediaType, BodyKind, bool) {
	keys := make([]string, 0, len(content))
	for key := range content {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	if base := MediaBase(preferred); base != "" {
		for _, key := range keys {
			mediaType := content[key]
			if mediaType == nil || MediaBase(key) != base {
				continue
			}
			_, kind := bodyMediaRank(base)
			return key, mediaType, kind, true
		}
	}

	bestRank := 1 << 30
	var bestKey string
	var bestMediaType *openapi.MediaType
	var bestKind BodyKind
	found := false
	for _, key := range keys {
		mediaType := content[key]
		if mediaType == nil {
			continue
		}
		rank, kind := bodyMediaRank(MediaBase(key))
		if rank < bestRank {
			bestRank = rank
			bestKey = key
			bestMediaType = mediaType
			bestKind = kind
			found = true
		}
	}
	return bestKey, bestMediaType, bestKind, found
}

func bodyMediaRank(base string) (int, BodyKind) {
	switch {
	case base == "application/json" || strings.HasSuffix(base, "+json"):
		return 0, BodyJSON
	case base == "application/x-www-form-urlencoded":
		return 1, BodyForm
	case base == "multipart/form-data":
		return 2, BodyMultipart
	case base == "text/plain":
		return 3, BodyText
	case strings.HasPrefix(base, "text/"):
		return 4, BodyText
	case base == "application/octet-stream":
		return 5, BodyStream
	default:
		return 6, BodyBinary
	}
}

func pickResponseContent(
	content map[string]*openapi.MediaType,
) (string, *openapi.MediaType, ResponseKind, bool) {
	keys := make([]string, 0, len(content))
	for key := range content {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	bestRank := 1 << 30
	var bestKey string
	var bestMediaType *openapi.MediaType
	var bestKind ResponseKind
	found := false
	for _, key := range keys {
		mediaType := content[key]
		if mediaType == nil {
			continue
		}
		rank, kind := responseMediaRank(MediaBase(key))
		if rank < bestRank {
			bestRank = rank
			bestKey = key
			bestMediaType = mediaType
			bestKind = kind
			found = true
		}
	}
	return bestKey, bestMediaType, bestKind, found
}

func responseMediaRank(base string) (int, ResponseKind) {
	switch {
	case base == "application/json" || strings.HasSuffix(base, "+json"):
		return 0, ResponseJSON
	case base == "text/event-stream":
		return 2, ResponseStream
	case strings.HasPrefix(base, "text/"):
		return 1, ResponseText
	default:
		return 2, ResponseStream
	}
}

func MediaBase(mediaType string) string {
	if i := strings.IndexByte(mediaType, ';'); i >= 0 {
		mediaType = mediaType[:i]
	}
	return strings.ToLower(strings.TrimSpace(mediaType))
}

// pickJSONContent prefers application/json and otherwise accepts any media
// type with a +json suffix.
func pickJSONContent(content map[string]*openapi.MediaType) (string, *openapi.MediaType, bool) {
	if len(content) == 0 {
		return "", nil, false
	}
	if mediaType, ok := content["application/json"]; ok && mediaType != nil {
		return "application/json", mediaType, true
	}

	keys := make([]string, 0, len(content))
	for key := range content {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		mediaType := content[key]
		if mediaType == nil {
			continue
		}
		base := key
		if i := strings.IndexByte(base, ';'); i >= 0 {
			base = base[:i]
		}
		base = strings.ToLower(strings.TrimSpace(base))
		if base == "application/json" || strings.HasSuffix(base, "+json") {
			return key, mediaType, true
		}
	}
	return "", nil, false
}

func mergeParameters(base, override []*openapi.Parameter) []*openapi.Parameter {
	merged := make([]*openapi.Parameter, 0, len(base)+len(override))
	merged = append(merged, base...)

	for _, param := range override {
		if param == nil {
			continue
		}
		replaced := false
		for i, existing := range merged {
			if existing != nil && existing.In == param.In && existing.Name == param.Name {
				merged[i] = param
				replaced = true
				break
			}
		}
		if !replaced {
			merged = append(merged, param)
		}
	}
	return merged
}

// ignoredHeaderParameter reports whether an OpenAPI header parameter must be
// ignored because the runtime owns that header.
func ignoredHeaderParameter(name string) bool {
	switch strings.ToLower(name) {
	case "accept", "content-type", "authorization":
		return true
	default:
		return false
	}
}

// isExtensionKey reports whether name is an OpenAPI specification extension.
// Extension values are not responses even when they sit in a Responses object.
func isExtensionKey(name string) bool {
	return strings.HasPrefix(strings.ToLower(name), "x-")
}

// validResponseStatus reports whether status is a canonical OpenAPI response
// key: default, an exact 100-599 code without leading zeros, or 1XX-5XX.
func validResponseStatus(status string) bool {
	if status == "default" {
		return true
	}
	if len(status) != 3 || status[0] < '1' || status[0] > '5' {
		return false
	}
	if status[1] == 'X' && status[2] == 'X' {
		return true
	}
	for i := 0; i < len(status); i++ {
		if status[i] < '0' || status[i] > '9' {
			return false
		}
	}
	return true
}

// responseStatusError reports an invalid response key with its method and path.
func responseStatusError(method, path, status string) error {
	return fmt.Errorf(
		"clientgen: %s %s: response status %q is not a canonical OpenAPI status key",
		method, path, status,
	)
}

// supportedOpenAPIVersion reports whether version is the 3.1 document
// version, with an optional numeric patch level. A prefix match would accept
// future 3.10-style versions.
func supportedOpenAPIVersion(version string) bool {
	if version == "3.1" {
		return true
	}
	patch, ok := strings.CutPrefix(version, "3.1.")
	if !ok || patch == "" {
		return false
	}
	for i := 0; i < len(patch); i++ {
		if patch[i] < '0' || patch[i] > '9' {
			return false
		}
	}
	return true
}

// validHTTPToken reports whether name is an RFC 9110 token. Header names use
// this grammar, and HTTP client APIs reject or ignore anything else.
func validHTTPToken(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.ContainsRune("!#$%&'*+-.^_`|~", rune(c)):
		default:
			return false
		}
	}
	return true
}

// validateResponseHeaderNames rejects response header names that generated
// clients cannot address through HTTP header APIs.
func validateResponseHeaderNames(
	method, path, status string,
	headers map[string]*openapi.Header,
) error {
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !validHTTPToken(name) {
			return fmt.Errorf(
				"clientgen: %s %s: response %s header %q is not a valid HTTP header name",
				method, path, status, name,
			)
		}
	}
	return nil
}

func pathParameterNames(path string) []string {
	var names []string
	seen := make(map[string]bool)
	for segment := range strings.SplitSeq(path, "/") {
		for {
			start := strings.IndexByte(segment, '{')
			if start < 0 {
				break
			}
			end := strings.IndexByte(segment[start+1:], '}')
			if end < 0 {
				break
			}
			end += start + 1
			name := segment[start+1 : end]
			if name != "" && !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
			segment = segment[end+1:]
		}
	}
	return names
}

func cloneSecurity(in []openapi.SecurityRequirement) []openapi.SecurityRequirement {
	if in == nil {
		return nil
	}
	out := make([]openapi.SecurityRequirement, len(in))
	for i, requirement := range in {
		if requirement == nil {
			continue
		}
		cloned := make(openapi.SecurityRequirement, len(requirement))
		for name, scopes := range requirement {
			cloned[name] = append([]string(nil), scopes...)
		}
		out[i] = cloned
	}
	return out
}

// JSONPointer builds a JSON Pointer diagnostic for parts.
func JSONPointer(parts ...string) string {
	var b strings.Builder
	b.WriteByte('#')
	for _, part := range parts {
		b.WriteByte('/')
		part = strings.ReplaceAll(part, "~", "~0")
		part = strings.ReplaceAll(part, "/", "~1")
		b.WriteString(part)
	}
	return b.String()
}
