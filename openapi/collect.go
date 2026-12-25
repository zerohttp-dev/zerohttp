package openapi

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/internal/naming"
	"go.zerohttp.dev/zerohttp/v2/internal/status"
)

// Config configures [Collect].
type Config struct {
	Info         Info
	Servers      []Server
	Tags         []Tag
	ExternalDocs *ExternalDocumentation

	// Security declares security schemes and the middleware that implements
	// each one. Collect adds the schemes to the document and marks operations
	// whose routes use the middleware as requiring them.
	Security []Security

	// ServeDocument registers a GET route that serves the generated document.
	// The path comes from DocumentPath, or is inferred from the documented
	// routes when DocumentPath is empty.
	// Default: false.
	ServeDocument bool

	// DocumentPath overrides the path used when ServeDocument is true. An empty
	// value uses a conventional path: /openapi.json, or the API mount prefix
	// plus /openapi.json when every documented route shares a leading /api,
	// /api/vN, or /vN prefix.
	DocumentPath string
}

// Collect builds an OpenAPI document from the typed handlers registered on r.
// Routes registered with a plain http.Handler are ignored.
//
// Set Config.ServeDocument to register a GET route that serves the document.
// The path comes from Config.DocumentPath, or is inferred from the documented
// routes: /openapi.json by default, or the API mount prefix plus /openapi.json
// when every documented route shares a leading /api, /api/vN, or /vN prefix.
//
// Example:
//
//	if _, err := openapi.Collect(app, openapi.Config{
//	    Info:          openapi.Info{Title: "Users API", Version: "1.0.0"},
//	    ServeDocument: true,
//	}); err != nil {
//	    return err
//	}
func Collect(r zh.Router, cfg Config) (*Document, error) {
	doc := New(cfg.Info)
	doc.Servers = cfg.Servers
	doc.Tags = cfg.Tags
	doc.ExternalDocs = cfg.ExternalDocs

	b := &builder{set: NewSchemaSet()}
	security := newSecurityIndex(cfg.Security)
	declared := make(map[string]bool, len(cfg.Security))
	operationIDs := make(map[string]string)
	derivedIDs := make(map[string]bool)
	var documented []string

	if len(cfg.Security) > 0 {
		doc.Components.SecuritySchemes = make(map[string]*SecurityScheme, len(cfg.Security))
		for _, s := range cfg.Security {
			if s.Name == "" {
				return nil, fmt.Errorf("openapi: security scheme name must not be empty")
			}
			if declared[s.Name] {
				return nil, fmt.Errorf("openapi: security scheme %q is declared more than once", s.Name)
			}
			declared[s.Name] = true
			scheme := s.Scheme
			doc.Components.SecuritySchemes[s.Name] = &scheme
		}
	}

	for _, route := range r.Routes() {
		// An implicit HEAD route reuses the GET handler. Documenting it would
		// duplicate the GET operation, including its operationId and response
		// body schema, so only explicit registrations become operations.
		if route.Implicit {
			continue
		}

		handler, ok := r.RouteHandler(route.Method, route.Pattern)
		if !ok {
			continue
		}
		info, ok := operationInfoOf(handler)
		if !ok {
			continue
		}

		if err := validateSecurityNames(info.Endpoint.Security, declared); err != nil {
			return nil, fmt.Errorf("%s %s: %w", route.Method, route.Pattern, err)
		}

		path := pathTemplate(route.Pattern)
		operationID := info.Endpoint.OperationID
		derived := operationID == ""
		if derived {
			operationID = deriveOperationID(route.Method, path)
		}
		routeName := route.Method + " " + path
		if previous, exists := operationIDs[operationID]; exists {
			if !derived || !derivedIDs[operationID] {
				return nil, fmt.Errorf(
					"openapi: duplicate operation ID %q for %s and %s",
					operationID, previous, routeName,
				)
			}
			operationID = disambiguatedOperationID(operationID, route.Method, path, operationIDs)
		}
		operationIDs[operationID] = routeName
		derivedIDs[operationID] = derived

		documented = append(documented, path)
		item := doc.Paths[path]
		if item == nil {
			item = &PathItem{}
			doc.Paths[path] = item
		}

		op, err := b.operation(info, route.Method, route.Pattern, operationID)
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", route.Method, route.Pattern, err)
		}
		chain := r.RouteMiddleware(route.Method, route.Pattern)
		if len(info.middleware) > 0 {
			chain = append(slices.Clone(chain), info.middleware...)
		}
		op.Security = security.requirements(
			info.Endpoint.Security,
			chain,
			route.Pattern,
		)
		setPathOperation(item, route.Method, op)
	}

	if schemas := b.set.Schemas(); len(schemas) > 0 {
		doc.Components.Schemas = schemas
	}
	if cfg.ServeDocument {
		path := cfg.DocumentPath
		if path == "" {
			path = inferredDocumentPath(documented)
		}
		if !strings.HasPrefix(path, "/") {
			return nil, fmt.Errorf("openapi: document path %q must start with /", path)
		}
		if _, exists := r.RouteHandler(http.MethodGet, path); !exists {
			r.GET(path, doc.Handler())
		}
	}
	return doc, nil
}

// disambiguatedOperationID returns a stable operation ID for a derived ID
// that collides with another route. The suffix hashes the route so the same
// route always receives the same disambiguated name.
func disambiguatedOperationID(base, method, path string, used map[string]string) string {
	for n := 1; ; n++ {
		sum := sha256.Sum256([]byte(method + " " + path + " " + strconv.Itoa(n)))
		candidate := base + "_" + hex.EncodeToString(sum[:4])
		if _, exists := used[candidate]; !exists {
			return candidate
		}
	}
}

// inferredDocumentPath returns the default document path for the documented
// route patterns. It only strips a leading mount prefix when every route shares
// conventional mount segments such as /api or /api/v1.
func inferredDocumentPath(paths []string) string {
	segments := commonLeadingSegments(paths)
	if len(segments) == 0 || !isMountSegment(segments[0]) {
		return "/openapi.json"
	}

	n := 1
	for n < len(segments) && isVersionSegment(segments[n]) {
		n++
	}
	return "/" + strings.Join(segments[:n], "/") + "/openapi.json"
}

// commonLeadingSegments returns the static path segments shared by every
// pattern, stopping at the first parameter or difference.
func commonLeadingSegments(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}

	var common []string
	for i := 0; ; i++ {
		segment := ""
		for j, path := range paths {
			segments := pathSegments(path)
			if i >= len(segments) {
				return common
			}
			current := segments[i]
			if strings.ContainsAny(current, "{}") {
				return common
			}
			if j == 0 {
				segment = current
				continue
			}
			if current != segment {
				return common
			}
		}
		common = append(common, segment)
	}
}

// pathSegments splits a route pattern into non-empty path segments.
func pathSegments(pattern string) []string {
	pattern = strings.Trim(pattern, "/")
	if pattern == "" {
		return nil
	}
	return strings.Split(pattern, "/")
}

// isMountSegment reports whether segment looks like an API mount prefix.
func isMountSegment(segment string) bool {
	return segment == "api" || isVersionSegment(segment)
}

// isVersionSegment reports whether segment is a version such as v1 or v2.
func isVersionSegment(segment string) bool {
	if len(segment) < 2 || segment[0] != 'v' {
		return false
	}
	for _, c := range segment[1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// validateSecurityNames reports an error when a requirement references a
// scheme that Config.Security does not declare.
func validateSecurityNames(names []string, declared map[string]bool) error {
	for _, name := range names {
		if name == "" {
			return fmt.Errorf("security scheme name must not be empty")
		}
		if !declared[name] {
			return fmt.Errorf("security scheme %q is not declared in Config.Security", name)
		}
	}
	return nil
}

type builder struct {
	set     *SchemaSet
	problem bool
}

func (b *builder) operation(info operationInfo, method, pattern, operationID string) (*Operation, error) {
	op := &Operation{
		OperationID: operationID,
		Summary:     info.Endpoint.Summary,
		Description: info.Endpoint.Description,
		Tags:        info.Endpoint.Tags,
		Deprecated:  info.Endpoint.Deprecated,
	}

	params, err := b.parameters(info.Req, pattern)
	if err != nil {
		return nil, err
	}
	if info.Endpoint.Idempotent {
		params = append(params, idempotencyParameter())
	}
	if info.Endpoint.Conditional {
		params = append(params, conditionalParameters()...)
	}
	if info.Endpoint.Prefer {
		params = append(params, preferParameter())
	}
	op.Parameters = params

	if hasRequestBody(method, info.Req) {
		schema, err := b.set.Schema(info.Req)
		if err != nil {
			return nil, err
		}
		op.RequestBody = &RequestBody{
			Required: requestBodyRequired(info.Req),
			Content: map[string]*MediaType{
				httpx.MIMEApplicationJSON: {Schema: schema},
			},
		}
	}

	statusCode := info.Endpoint.Status
	if info.Resp == noContentType {
		statusCode = http.StatusNoContent
	}
	if statusCode == 0 {
		statusCode = http.StatusOK
	}
	if err := validateEndpointStatus(statusCode, info.Resp); err != nil {
		return nil, err
	}

	responses := Responses{}
	success := &Response{Description: statusText(statusCode)}
	success.Headers = clientResponseHeaders(info.Endpoint)
	// HEAD responses never carry a body, so their representation schema is
	// not documented even when the handler's response type has one.
	if status.BodyAllowed(statusCode) && method != http.MethodHead {
		schema, err := b.set.Schema(info.Resp)
		if err != nil {
			return nil, err
		}
		success.Content = map[string]*MediaType{
			httpx.MIMEApplicationJSON: {Schema: schema},
		}
	}
	responses[strconv.Itoa(statusCode)] = success

	for _, code := range []int{
		http.StatusBadRequest,
		http.StatusUnprocessableEntity,
		http.StatusInternalServerError,
	} {
		if code == statusCode {
			continue
		}
		responses[strconv.Itoa(code)] = &Response{
			Description: statusText(code),
			Content: map[string]*MediaType{
				httpx.MIMEApplicationProblemJSON: {Schema: b.problemRef()},
			},
		}
	}
	if info.Endpoint.Conditional {
		if method == http.MethodGet || method == http.MethodHead {
			responses[strconv.Itoa(http.StatusNotModified)] = &Response{
				Description: statusText(http.StatusNotModified),
				Headers:     conditionalResponseHeaders(),
			}
		}
		if statusCode != http.StatusPreconditionFailed {
			responses[strconv.Itoa(http.StatusPreconditionFailed)] = &Response{
				Description: statusText(http.StatusPreconditionFailed),
				Content: map[string]*MediaType{
					httpx.MIMEApplicationProblemJSON: {Schema: b.problemRef()},
				},
			}
		}
	}
	if info.Endpoint.RateLimited && statusCode != http.StatusTooManyRequests {
		responses[strconv.Itoa(http.StatusTooManyRequests)] = &Response{
			Description: statusText(http.StatusTooManyRequests),
			Headers:     rateLimitRejectionHeaders(),
			Content: map[string]*MediaType{
				httpx.MIMEApplicationProblemJSON: {Schema: b.problemRef()},
			},
		}
	}
	op.Responses = responses

	return op, nil
}

// paginationResponseHeaders returns the headers written by the pagination
// package. Each call builds fresh schemas so callers may modify the document
// without sharing state.
func paginationResponseHeaders() map[string]*Header {
	integer := func(description string, required bool) *Header {
		return &Header{
			Description: description,
			Required:    required,
			Schema:      &Schema{Type: Type{TypeInteger}, Format: "int64"},
		}
	}
	return map[string]*Header{
		httpx.HeaderXTotal:      integer("Total number of items available.", true),
		httpx.HeaderXTotalPages: integer("Total number of pages.", true),
		httpx.HeaderXPage:       integer("Current page number.", true),
		httpx.HeaderXPerPage:    integer("Number of items per page.", true),
		httpx.HeaderXPrevPage:   integer("Previous page number, when one exists.", false),
		httpx.HeaderXNextPage:   integer("Next page number, when one exists.", false),
		httpx.HeaderLink: {
			Description: "RFC 8288 links for the first, previous, next, and last pages.",
			Schema:      &Schema{Type: Type{TypeString}},
		},
	}
}

// idempotencyParameter returns the request header understood by the
// idempotency middleware.
func idempotencyParameter() *Parameter {
	return &Parameter{
		Name:        httpx.HeaderIdempotencyKey,
		In:          "header",
		Description: "Key that identifies one logical request across retries.",
		Schema:      &Schema{Type: Type{TypeString}},
	}
}

// conditionalParameters returns the standard conditional request headers.
func conditionalParameters() []*Parameter {
	return []*Parameter{
		{
			Name:        httpx.HeaderIfNoneMatch,
			In:          "header",
			Description: "Entity tags to match for a 304 Not Modified response.",
			Schema:      &Schema{Type: Type{TypeString}},
		},
		{
			Name:        httpx.HeaderIfMatch,
			In:          "header",
			Description: "Entity tags that must match for the request to proceed.",
			Schema:      &Schema{Type: Type{TypeString}},
		},
	}
}

// conditionalResponseHeaders returns the response headers used by conditional
// requests.
func conditionalResponseHeaders() map[string]*Header {
	return map[string]*Header{
		httpx.HeaderETag: {
			Description: "Entity tag for the selected representation.",
			Schema:      &Schema{Type: Type{TypeString}},
		},
	}
}

// preferParameter returns the RFC 7240 preference request header.
func preferParameter() *Parameter {
	return &Parameter{
		Name:        httpx.HeaderPrefer,
		In:          "header",
		Description: "RFC 7240 preferences for this request.",
		Schema:      &Schema{Type: Type{TypeString}},
	}
}

// rateLimitResponseHeaders returns the response headers written by the rate
// limit middleware on every response. Retry-After is documented on the 429
// response only because the middleware sets it only when a request is
// rejected.
func rateLimitResponseHeaders() map[string]*Header {
	integer := func(description string) *Header {
		return &Header{
			Description: description,
			Schema:      &Schema{Type: Type{TypeInteger}, Format: "int64"},
		}
	}
	stringHeader := func(description string) *Header {
		return &Header{
			Description: description,
			Schema:      &Schema{Type: Type{TypeString}},
		}
	}
	return map[string]*Header{
		httpx.HeaderRateLimitPolicy:     stringHeader("Rate limit policy quota fields."),
		httpx.HeaderRateLimit:           stringHeader("Rate limit quota fields."),
		httpx.HeaderXRateLimitLimit:     integer("Configured requests per window."),
		httpx.HeaderXRateLimitRemaining: integer("Requests remaining in the window."),
		httpx.HeaderXRateLimitReset:     integer("Unix time when the window resets."),
		httpx.HeaderXRateLimitWindow:    stringHeader("Rate limit window duration."),
	}
}

// rateLimitRejectionHeaders returns the headers of a rate-limited response.
func rateLimitRejectionHeaders() map[string]*Header {
	headers := rateLimitResponseHeaders()
	headers[httpx.HeaderRetryAfter] = &Header{
		Description: "Delay before retrying a limited request.",
		Schema:      &Schema{Type: Type{TypeString}},
	}
	return headers
}

// clientResponseHeaders returns the success response headers implied by the
// endpoint's client contract flags. Each call builds fresh schemas.
func clientResponseHeaders(endpoint Endpoint) map[string]*Header {
	headers := make(map[string]*Header)
	if endpoint.Paginated {
		maps.Copy(headers, paginationResponseHeaders())
	}
	if endpoint.Idempotent {
		headers[httpx.HeaderXIdempotencyReplay] = &Header{
			Description: "True when the response was replayed from the idempotency store.",
			Schema:      &Schema{Type: Type{TypeBoolean}},
		}
	}
	if endpoint.Conditional {
		maps.Copy(headers, conditionalResponseHeaders())
	}
	if endpoint.Prefer {
		headers[httpx.HeaderPreferenceApplied] = &Header{
			Description: "Preferences the server applied to this response.",
			Schema:      &Schema{Type: Type{TypeString}},
		}
	}
	if endpoint.RateLimited {
		maps.Copy(headers, rateLimitResponseHeaders())
	}
	if len(headers) == 0 {
		return nil
	}
	return headers
}

// problemRef registers the shared Problem Details schema and returns a
// reference to it.
func (b *builder) problemRef() *Schema {
	if !b.problem {
		b.set.AddComponent("ProblemDetail", problemDetailSchema())
		b.problem = true
	}
	return &Schema{Ref: Ref("ProblemDetail")}
}

func problemDetailSchema() *Schema {
	return &Schema{
		Type: Type{TypeObject},
		Properties: map[string]*Schema{
			"type":     {Type: Type{TypeString}, Format: "uri"},
			"title":    {Type: Type{TypeString}},
			"status":   {Type: Type{TypeInteger}, Format: "int32"},
			"detail":   {Type: Type{TypeString}},
			"instance": {Type: Type{TypeString}, Format: "uri"},
			"errors": {
				Type: Type{TypeArray},
				Items: &Schema{
					Type: Type{TypeObject},
					Properties: map[string]*Schema{
						"detail":  {Type: Type{TypeString}},
						"pointer": {Type: Type{TypeString}},
						"field":   {Type: Type{TypeString}},
					},
				},
			},
		},
		// RFC 9457 allows problem types to add extension members.
		AdditionalProperties: &Schema{},
	}
}

func statusText(code int) string {
	if text := http.StatusText(code); text != "" {
		return text
	}
	return "Response"
}

type requestField struct {
	name       string
	typ        reflect.Type
	validate   string
	pathTag    string
	queryTag   string
	doc        string
	example    string
	hasExample bool
}

func (b *builder) parameters(reqType reflect.Type, pattern string) ([]*Parameter, error) {
	fields := requestFields(reqType)

	byPath := make(map[string]requestField)
	bySnake := make(map[string]requestField)
	var queryFields []requestField
	for _, field := range fields {
		if field.pathTag != "" {
			byPath[field.pathTag] = field
		}
		bySnake[naming.SnakeCase(field.name)] = field
		if field.queryTag != "" {
			queryFields = append(queryFields, field)
		}
	}

	var params []*Parameter
	seen := make(map[string]bool)

	for _, name := range pathParams(pattern) {
		param := &Parameter{Name: name, In: "path", Required: true}

		field, ok := byPath[name]
		if !ok {
			field, ok = bySnake[name]
		}
		if ok {
			schema, err := b.fieldSchema(field)
			if err != nil {
				return nil, err
			}
			param.Schema = schema
			b.applyParameterMetadata(param, field)
		} else {
			param.Schema = &Schema{Type: Type{TypeString}}
		}

		params = append(params, param)
		seen[name] = true
	}

	for _, field := range queryFields {
		if seen[field.queryTag] {
			continue
		}
		param := &Parameter{
			Name:     field.queryTag,
			In:       "query",
			Required: validationHas(field.validate, "required"),
		}
		schema, err := b.fieldSchema(field)
		if err != nil {
			return nil, err
		}
		param.Schema = schema
		b.applyParameterMetadata(param, field)

		params = append(params, param)
		seen[field.queryTag] = true
	}

	return params, nil
}

func (b *builder) fieldSchema(field requestField) (*Schema, error) {
	schema, err := b.set.Schema(field.typ)
	if err != nil {
		return nil, err
	}
	applyValidation(schema, field.typ, field.validate)
	return schema, nil
}

// applyParameterMetadata copies doc and example tags onto a parameter. An
// example that cannot be decoded for the field type is kept as its raw string
// so documentation tags used by other tools do not break collection.
func (b *builder) applyParameterMetadata(param *Parameter, field requestField) {
	if field.doc != "" {
		param.Description = field.doc
	}
	if !field.hasExample {
		return
	}
	example, err := b.set.exampleValue(field.typ, field.example)
	if err != nil {
		example = field.example
	}
	param.Example = example
}

// requestFields flattens the fields of a request struct, including embedded
// structs, in declaration order.
func requestFields(t reflect.Type) []requestField {
	if t == nil || t.Kind() != reflect.Struct {
		return nil
	}

	var fields []requestField
	visited := map[reflect.Type]bool{t: true}

	var walk func(reflect.Type)
	walk = func(rt reflect.Type) {
		for field := range rt.Fields() {
			ft := field.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if field.Anonymous && ft.Kind() == reflect.Struct {
				if !visited[ft] {
					visited[ft] = true
					walk(ft)
				}
				continue
			}
			if field.PkgPath != "" {
				continue
			}

			example, hasExample := field.Tag.Lookup("example")
			fields = append(fields, requestField{
				name:       field.Name,
				typ:        field.Type,
				validate:   field.Tag.Get("validate"),
				pathTag:    tagName(field.Tag.Get("path")),
				queryTag:   tagName(field.Tag.Get("query")),
				doc:        field.Tag.Get("doc"),
				example:    example,
				hasExample: hasExample,
			})
		}
	}
	walk(t)

	return fields
}

// tagName returns the name part of a struct tag, or "" when the tag is absent
// or explicitly skipped.
func tagName(tag string) string {
	if tag == "" {
		return ""
	}
	if idx := strings.Index(tag, ","); idx >= 0 {
		tag = tag[:idx]
	}
	if tag == "-" {
		return ""
	}
	return tag
}

// pathTemplate converts a zerohttp route pattern into an OpenAPI path
// template. The trailing wildcard is not part of OpenAPI, so {name...}
// becomes {name}.
func pathTemplate(pattern string) string {
	pattern = strings.ReplaceAll(pattern, "...}", "}")
	if pattern == "/{$}" {
		return "/"
	}
	return pattern
}

// pathParams returns the parameter names in a route pattern, in order.
func pathParams(pattern string) []string {
	var params []string
	for segment := range strings.SplitSeq(pattern, "/") {
		if !strings.HasPrefix(segment, "{") || !strings.HasSuffix(segment, "}") {
			continue
		}
		name := strings.TrimSuffix(segment[1:len(segment)-1], "...")
		if name == "" || name == "$" {
			continue
		}
		params = append(params, name)
	}
	return params
}

func setPathOperation(item *PathItem, method string, op *Operation) {
	switch method {
	case http.MethodGet:
		item.Get = op
	case http.MethodPut:
		item.Put = op
	case http.MethodPost:
		item.Post = op
	case http.MethodDelete:
		item.Delete = op
	case http.MethodOptions:
		item.Options = op
	case http.MethodHead:
		item.Head = op
	case http.MethodPatch:
		item.Patch = op
	case http.MethodTrace:
		item.Trace = op
	}
}
