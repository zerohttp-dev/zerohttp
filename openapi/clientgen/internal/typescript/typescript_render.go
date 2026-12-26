package typescript

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

// tsParamsDecl is one generated parameter interface.
type tsParamsDecl struct {
	Name   string
	Doc    string
	Fields []tsParamField
}

type tsParamField struct {
	Name     string
	Type     string
	Optional bool
	Doc      string
}

// tsMethod is one generated client method.
type tsMethod struct {
	Name               string
	Doc                string
	PathArgs           []tsArg
	ParamsName         string
	Params             *tsParamsDecl
	Body               *tsBody
	Result             *tsResultDecl
	Response           *tsResponse
	SSE                *tsSSE
	Failure            *tsFailureDecl
	HTTPMethod         string
	PathExpr           string
	Query              []tsWireParam
	Header             []tsWireParam
	Cookie             []tsWireParam
	Accept             string
	BaseURL            string
	Security           [][]tsSecurityScheme
	SecuritySet        bool
	AutoIdempotencyKey bool
	AllowNotModified   bool
	Pagination         *tsPagination
}

type tsArg struct {
	Name string
	Type string
}

type tsBody struct {
	Kind           engine.BodyKind
	Type           string
	Required       bool
	ContentType    string
	MultipartFiles []tsMultipartFile
	FormEncodings  []engine.FormEncoding
}

// tsMultipartFile describes one multipart member written as a file part.
type tsMultipartFile struct {
	Name        string
	ContentType string
}

type tsResponse struct {
	Kind engine.ResponseKind
	Type string
}

type tsSSE struct {
	EventType    string
	DecodeImport string
	DecodeExpr   string
}

type tsSecurityScheme struct {
	Name   string
	Scopes []string
}

// tsWireParam describes how one parameter is written to the request.
type tsWireParam struct {
	Field         string
	Wire          string
	Kind          engine.ParameterKind
	Style         string
	Explode       bool
	AllowReserved bool
}

type tsPagination struct {
	ResultStatus string
	PageType     string
	PageField    string
}

type tsResultDecl struct {
	Name        string
	Doc         string
	Headers     []tsResultHeader
	Statuses    []tsResultStatus
	NotModified bool
	Paginated   bool
	RateLimited bool
}

type tsResultHeader struct {
	Wire  string
	Field string
	Type  string
	Parse string
	Doc   string
}

type tsResultStatus struct {
	Code  string
	Field string
	Kind  engine.ResponseKind
	Type  string
	Doc   string
}

type tsFailureDecl struct {
	Name        string
	Doc         string
	Statuses    []tsFailureStatus
	RateLimited bool
}

type tsFailureStatus struct {
	Code  string
	Field string
	Kind  engine.ResponseKind
	Type  string
	Doc   string
}

type tsNames struct {
	params  string
	result  string
	failure string
}

// Render generates the files of a TypeScript client package.
func Render(api *engine.API, opts Options, header string) ([]engine.File, error) {
	b := newTSBuilder(api.Components)
	names := preclaimTSNames(b, api)

	usage, variants, err := engine.AnalyzeDirections(api)
	if err != nil {
		return nil, err
	}
	b.configureDirections(usage, variants)

	methods, paramsDecls, resultDecls, failureDecls, err := buildTSMethods(b, api, names)
	if err != nil {
		return nil, err
	}
	security := tsSecurityConstants(api, b.usedNames)

	runtime := opts.RuntimeImport
	if runtime == "" {
		runtime = RuntimePackage
	}

	files := []engine.File{
		{Path: "models.gen.ts", Data: renderTSModels(b, header)},
		{Path: "params.gen.ts", Data: renderTSParams(paramsDecls, header)},
		{Path: "results.gen.ts", Data: renderTSResults(resultDecls, runtime, header)},
		{Path: "errors.gen.ts", Data: renderTSErrors(failureDecls, runtime, header)},
		{Path: "client.gen.ts", Data: renderTSClient(api, methods, security, runtime, header)},
		{Path: "index.gen.ts", Data: renderTSIndex(header)},
	}
	return files, nil
}

func preclaimTSNames(b *tsBuilder, api *engine.API) map[*engine.Operation]*tsNames {
	names := make(map[*engine.Operation]*tsNames, len(api.Operations))
	for _, op := range api.Operations {
		opNames := &tsNames{}
		if len(op.NonPathParameters) > 0 {
			opNames.params = b.uniqueTypeName(engine.GoExported(op.ID) + "Params")
		}
		if op.NeedsResult {
			opNames.result = b.uniqueTypeName(engine.GoExported(op.ID) + "Result")
		}
		if len(op.Failures) > 0 {
			opNames.failure = b.uniqueTypeName(engine.GoExported(op.ID) + "Error")
		}
		names[op] = opNames
	}
	return names
}

func buildTSMethods(
	b *tsBuilder,
	api *engine.API,
	names map[*engine.Operation]*tsNames,
) ([]tsMethod, []tsParamsDecl, []*tsResultDecl, []*tsFailureDecl, error) {
	defaultURL := engine.DefaultServerURL(api)
	methodNames := make(map[string]string)
	methods := make([]tsMethod, 0, len(api.Operations))
	params := make([]tsParamsDecl, 0)
	results := make([]*tsResultDecl, 0)
	failures := make([]*tsFailureDecl, 0)

	for _, op := range api.Operations {
		methodName := engine.GoLocal(op.ID)
		switch methodName {
		case "constructor", "http", "then", "toJSON":
			return nil, nil, nil, nil, fmt.Errorf(
				"clientgen: operationId %q maps to TypeScript method %s, which conflicts with the generated Client class",
				op.ID, methodName,
			)
		}
		if previous, exists := methodNames[methodName]; exists {
			return nil, nil, nil, nil, fmt.Errorf(
				"clientgen: operationIds %q and %q both map to TypeScript method %s",
				previous, op.ID, methodName,
			)
		}
		methodNames[methodName] = op.ID

		operationBaseURL := ""
		if len(op.ServerOverride) > 0 {
			var err error
			operationBaseURL, err = engine.ResolveServerURL(op.ServerOverride[0], defaultURL)
			if err != nil {
				return nil, nil, nil, nil, fmt.Errorf("clientgen: operation %q: %w", op.ID, err)
			}
		}

		method, err := buildTSMethod(b, op, names[op], methodName, operationBaseURL)
		if err != nil {
			return nil, nil, nil, nil, err
		}
		methods = append(methods, method)
		if method.Params != nil {
			params = append(params, *method.Params)
		}
		if method.Result != nil {
			results = append(results, method.Result)
		}
		if method.Failure != nil {
			failures = append(failures, method.Failure)
		}

		if method.Pagination != nil {
			pagesName := methodName + "Pages"
			if previous, exists := methodNames[pagesName]; exists {
				return nil, nil, nil, nil, fmt.Errorf(
					"clientgen: operationId %q generates page iterator %s, which conflicts with operation %q",
					op.ID, pagesName, previous,
				)
			}
			methodNames[pagesName] = op.ID
		}
	}
	return methods, params, results, failures, nil
}

func buildTSMethod(
	b *tsBuilder,
	op *engine.Operation,
	names *tsNames,
	methodName, operationBaseURL string,
) (tsMethod, error) {
	method := tsMethod{
		Name:       methodName,
		Doc:        tsMethodDoc(op),
		HTTPMethod: op.Method,
		BaseURL:    operationBaseURL,
	}

	usedArgs := map[string]bool{
		"body": true, "cookies": true, "deepObject": true,
		"encodePathParam": true, "encodeQueryValueReserved": true,
		"formatCookieValue": true, "formatValue": true, "formBody": true,
		"headers": true, "info": true, "jsonBody": true, "joinObject": true,
		"multipartBody": true, "newIdempotencyKey": true, "next": true,
		"nextHeaders": true, "nextPage": true, "objectValues": true,
		"options": true, "page": true, "params": true, "query": true,
		"rawQuery": true, "reconnect": true, "request": true,
		"response": true, "result": true, "sseJson": true, "sseString": true,
		"SseStream": true, "StreamResponse": true, "CallOptions": true,
		"Params": true, "Models": true, "Results": true, "Errors": true,
	}
	pathArgs := make(map[string]string, len(op.PathParameters))
	for _, param := range op.PathParameters {
		name := engine.UniqueArgName(tsIdentifier(param.Name), usedArgs)
		ptr := engine.OperationParameterPointer(op, param.Name)
		typ, err := b.methodTypeExpr(
			param.Schema,
			methodName+engine.GoExported(param.Name)+"Path",
			ptr,
			engine.DirInput,
		)
		if err != nil {
			return tsMethod{}, err
		}
		nullable, err := b.nullableSchema(param.Schema, ptr, 0)
		if err != nil {
			return tsMethod{}, err
		}
		if nullable {
			return tsMethod{}, fmt.Errorf(
				"clientgen: %s %s: parameter %q: nullable path parameters are not supported by the TypeScript backend",
				op.Method, op.Path, param.Name,
			)
		}
		method.PathArgs = append(method.PathArgs, tsArg{Name: name, Type: typ})
		pathArgs[param.Name] = name
	}
	pathExpr, err := tsPathExpression(op.Path, pathArgs)
	if err != nil {
		return tsMethod{}, err
	}
	method.PathExpr = pathExpr

	if len(op.NonPathParameters) > 0 {
		params, query, header, cookie, autoKey, err := buildTSParams(b, op, names.params, methodName)
		if err != nil {
			return tsMethod{}, err
		}
		method.ParamsName = names.params
		method.Params = params
		method.Query = query
		method.Header = header
		method.Cookie = cookie
		method.AutoIdempotencyKey = autoKey
	}

	if op.RequestBody != nil {
		if op.Method == "GET" || op.Method == "HEAD" {
			return tsMethod{}, fmt.Errorf(
				"clientgen: %s %s: the TypeScript backend cannot send a request body with %s",
				op.Method, op.Path, op.Method,
			)
		}
		body, err := buildTSBody(b, op, methodName)
		if err != nil {
			return tsMethod{}, err
		}
		method.Body = body
	}

	if op.NeedsResult {
		result, err := buildTSResult(b, op, names.result)
		if err != nil {
			return tsMethod{}, err
		}
		method.Result = result
		method.Accept = tsResponseAccept(op.Successes)
		for _, success := range op.Successes {
			if success.Status == "304" {
				method.AllowNotModified = true
			}
		}
	} else {
		response, sse, accept, allowNotModified, err := buildTSResponse(b, op, methodName)
		if err != nil {
			return tsMethod{}, err
		}
		method.Response = response
		method.SSE = sse
		method.Accept = accept
		method.AllowNotModified = allowNotModified
	}

	if len(op.Failures) > 0 {
		failure, err := buildTSFailure(b, op, names.failure)
		if err != nil {
			return tsMethod{}, err
		}
		method.Failure = failure
	}

	method.SecuritySet = op.Security != nil
	for _, requirement := range op.Security {
		schemes := make([]tsSecurityScheme, 0, len(requirement))
		schemeNames := make([]string, 0, len(requirement))
		for name := range requirement {
			schemeNames = append(schemeNames, name)
		}
		sort.Strings(schemeNames)
		for _, name := range schemeNames {
			schemes = append(schemes, tsSecurityScheme{
				Name:   name,
				Scopes: append([]string(nil), requirement[name]...),
			})
		}
		method.Security = append(method.Security, schemes)
	}

	if method.Result != nil {
		pagination, err := buildTSPagination(b, op, method)
		if err != nil {
			return tsMethod{}, err
		}
		method.Pagination = pagination
	}
	return method, nil
}

func buildTSParams(
	b *tsBuilder,
	op *engine.Operation,
	paramsName, methodName string,
) (*tsParamsDecl, []tsWireParam, []tsWireParam, []tsWireParam, bool, error) {
	params := &tsParamsDecl{
		Name: paramsName,
		Doc:  paramsName + " are the parameters for " + methodName + ".",
	}
	usedFields := make(map[string]bool)
	var query, header, cookie []tsWireParam
	autoKey := false

	for _, param := range op.NonPathParameters {
		switch param.In {
		case "path":
			continue
		case "query", "header", "cookie":
		default:
			return nil, nil, nil, nil, false, fmt.Errorf(
				"clientgen: %s %s: parameter %q: unsupported location %q",
				op.Method, op.Path, param.Name, param.In,
			)
		}

		fieldName := engine.UniqueArgName(tsIdentifier(param.Name), usedFields)
		ptr := engine.OperationParameterPointer(op, param.Name)
		typ, err := b.methodTypeExpr(
			param.Schema,
			paramsName+engine.GoExported(param.Name),
			ptr,
			engine.DirInput,
		)
		if err != nil {
			return nil, nil, nil, nil, false, err
		}
		params.Fields = append(params.Fields, tsParamField{
			Name:     fieldName,
			Type:     typ,
			Optional: !param.Required,
			Doc:      tsDocWithExamples(param.Description, engine.ParameterExamples(param)...),
		})

		wire := tsWireParam{
			Field:         fieldName,
			Wire:          param.Name,
			Kind:          param.Kind,
			Style:         param.Style,
			Explode:       param.Explode,
			AllowReserved: param.AllowReserved,
		}
		switch param.In {
		case "query":
			query = append(query, wire)
		case "header":
			header = append(header, wire)
			if strings.EqualFold(param.Name, "Idempotency-Key") && !param.Required {
				autoKey = true
			}
		case "cookie":
			cookie = append(cookie, wire)
		}
	}
	return params, query, header, cookie, autoKey, nil
}

func buildTSBody(b *tsBuilder, op *engine.Operation, methodName string) (*tsBody, error) {
	body := op.RequestBody
	ptr := engine.JSONPointer(
		"paths", op.Path, strings.ToLower(op.Method), "requestBody",
		"content", body.MediaType, "schema",
	)
	out := &tsBody{
		Kind:          body.Kind,
		Required:      body.Required,
		ContentType:   body.MediaType,
		FormEncodings: body.FormEncodings,
	}
	switch body.Kind {
	case engine.BodyJSON, engine.BodyForm, engine.BodyMultipart:
		if body.Schema == nil {
			out.Type = "unknown"
			break
		}
		savedBinaryForm := b.binaryForm
		savedBinaryDepth := b.binaryDepth
		b.binaryForm = body.Kind == engine.BodyMultipart
		b.binaryDepth = 0
		typ, err := b.methodTypeExpr(body.Schema, methodName+"Request", ptr, engine.DirInput)
		b.binaryForm = savedBinaryForm
		b.binaryDepth = savedBinaryDepth
		if err != nil {
			return nil, err
		}
		out.Type = typ
	case engine.BodyText:
		if body.Schema == nil {
			out.Type = "string"
			break
		}
		typ, err := b.methodTypeExpr(body.Schema, methodName+"Request", ptr, engine.DirInput)
		if err != nil {
			return nil, err
		}
		out.Type = typ
	case engine.BodyBinary:
		out.Type = "Uint8Array"
	case engine.BodyStream:
		out.Type = "ReadableStream<Uint8Array>"
	default:
		return nil, fmt.Errorf(
			"clientgen: %s %s: unsupported request body kind",
			op.Method, op.Path,
		)
	}
	if body.Kind == engine.BodyMultipart {
		files, err := b.multipartFiles(body.Schema, ptr)
		if err != nil {
			return nil, err
		}
		contentTypes := make(map[string]string, len(body.FormEncodings))
		for _, encoding := range body.FormEncodings {
			if encoding.ContentType != "" {
				contentTypes[encoding.Name] = encoding.ContentType
			}
		}
		for i := range files {
			files[i].ContentType = contentTypes[files[i].Name]
		}
		out.MultipartFiles = files
		out.ContentType = ""
	}
	return out, nil
}

func buildTSResponse(
	b *tsBuilder,
	op *engine.Operation,
	methodName string,
) (*tsResponse, *tsSSE, string, bool, error) {
	success := op.Success
	if success == nil {
		return nil, nil, "", false, fmt.Errorf("clientgen: %s %s: no success response", op.Method, op.Path)
	}
	allowNotModified := success.Status == "304"
	if !success.HasContent {
		return &tsResponse{Kind: engine.ResponseNone}, nil, "", allowNotModified, nil
	}
	ptr := engine.JSONPointer(
		"paths", op.Path, strings.ToLower(op.Method), "responses",
		success.Status, "content", success.MediaType, "schema",
	)
	accept := ""
	if success.MediaType != "application/json" {
		accept = success.MediaType
	}
	switch success.Kind {
	case engine.ResponseJSON:
		typ, err := b.methodTypeExpr(success.Schema, methodName+"Response", ptr, engine.DirOutput)
		if err != nil {
			return nil, nil, "", false, err
		}
		return &tsResponse{Kind: engine.ResponseJSON, Type: typ}, nil, accept, allowNotModified, nil
	case engine.ResponseText:
		return &tsResponse{Kind: engine.ResponseText, Type: "string"}, nil, accept, allowNotModified, nil
	case engine.ResponseStream:
		response := &tsResponse{Kind: engine.ResponseStream, Type: "StreamResponse"}
		if engine.MediaBase(success.MediaType) != "text/event-stream" || success.Schema == nil {
			return response, nil, accept, allowNotModified, nil
		}
		eventType, err := b.methodTypeExpr(success.Schema, methodName+"Event", ptr, engine.DirOutput)
		if err != nil {
			return nil, nil, "", false, err
		}
		eventType, decode, decodeExpr, err := b.sseDecoder(success.Schema, ptr, eventType)
		if err != nil {
			return nil, nil, "", false, err
		}
		sse := &tsSSE{
			EventType:    eventType,
			DecodeImport: decode,
			DecodeExpr:   decodeExpr,
		}
		response.Type = "SseStream<" + eventType + ">"
		return response, sse, accept, allowNotModified, nil
	case engine.ResponseNone:
		return &tsResponse{Kind: engine.ResponseNone}, nil, "", allowNotModified, nil
	default:
		return nil, nil, "", false, fmt.Errorf(
			"clientgen: %s %s: unsupported response kind", op.Method, op.Path,
		)
	}
}

// sseDecoder returns the runtime event type and decoder expression for an
// event schema. Byte and binary string schemas decode the raw event data;
// other string schemas read the event data as text; everything else decodes
// JSON.
func (b *tsBuilder) sseDecoder(
	schema *openapi.Schema,
	ptr, eventType string,
) (string, string, string, error) {
	resolved, nullable, err := b.eventSchema(schema, ptr, 0)
	if err != nil {
		return "", "", "", err
	}
	if resolved != nil && len(resolved.OneOf) == 0 && len(resolved.AnyOf) == 0 {
		types := effectiveTypes(resolved)
		if len(types) == 1 && types[0] == openapi.TypeString {
			if resolved.Format == "byte" || resolved.Format == "binary" {
				bytesType := tsNullable("Uint8Array", nullable)
				return bytesType, "sseBytes",
					"(data: Uint8Array) => sseBytes(data) as " + bytesType,
					nil
			}
			if len(resolved.Enum) > 0 {
				return eventType, "sseString",
					"(data: Uint8Array) => sseString(data) as " + eventType,
					nil
			}
			return eventType, "sseString", "sseString", nil
		}
	}
	return eventType, "sseJson", "sseJson<" + eventType + ">", nil
}

// eventSchema resolves references, allOf merges, and nullable wrappers so the
// decoder follows the declared wire type. It also reports whether the original
// schema allowed null.
func (b *tsBuilder) eventSchema(
	schema *openapi.Schema,
	ptr string,
	depth int,
) (*openapi.Schema, bool, error) {
	if schema == nil || depth > engine.MaxSchemaDepth {
		return schema, false, nil
	}
	nullable := engine.NullableAnyOf(schema) || engine.HasNullType(schema.Type)
	if len(schema.AllOf) > 0 {
		merged, err := engine.MergeAllOf(schema, b.components, ptr)
		if err != nil {
			return nil, false, err
		}
		schema = merged
		nullable = nullable || engine.HasNullType(schema.Type)
	}
	if schema.Ref != "" {
		name, err := engine.ComponentNameFromRef(schema.Ref)
		if err != nil {
			return nil, false, fmt.Errorf("clientgen: %s: %w", ptr, err)
		}
		target := b.components[name]
		if target == nil {
			return nil, false, fmt.Errorf("clientgen: %s: reference to missing component %q", ptr, name)
		}
		resolved, targetNullable, err := b.eventSchema(target, ptr, depth+1)
		return resolved, nullable || targetNullable, err
	}
	if len(schema.OneOf) == 0 &&
		(engine.NullableAnyOf(schema) || (len(schema.AnyOf) == 0 && engine.HasNullType(schema.Type))) {
		base, wrapped, err := tsUnwrapNullable(schema, ptr)
		if err != nil {
			return nil, false, err
		}
		resolved, baseNullable, err := b.eventSchema(base, ptr, depth+1)
		return resolved, nullable || wrapped || baseNullable, err
	}
	return schema, nullable, nil
}

func buildTSResult(b *tsBuilder, op *engine.Operation, name string) (*tsResultDecl, error) {
	ptr := engine.JSONPointer("paths", op.Path, strings.ToLower(op.Method), "responses")
	result := &tsResultDecl{
		Name: name,
		Doc:  name + " is the result of " + engine.GoLocal(op.ID) + ".",
	}

	type headerRef struct {
		header *openapi.Header
		status string
	}
	headers := make(map[string][]headerRef)
	headerNameSet := make(map[string]bool)
	for _, success := range op.Successes {
		for headerName, header := range success.Headers {
			if header == nil {
				continue
			}
			headers[headerName] = append(headers[headerName], headerRef{
				header: header,
				status: success.Status,
			})
			headerNameSet[headerName] = true
		}
	}
	headerNames := make([]string, 0, len(headers))
	for headerName := range headers {
		headerNames = append(headerNames, headerName)
	}
	sort.Strings(headerNames)

	result.Paginated = engine.HasPaginationHeaderNames(headerNames)
	result.NotModified = hasStatus(op.Successes, "304")
	result.RateLimited = engine.HasRateLimitHeaders(headerNames)

	used := map[string]bool{"statusCode": true, "headers": true}
	if result.NotModified {
		used["notModified"] = true
	}
	if result.Paginated {
		used["pagination"] = true
	}
	if result.RateLimited {
		used["rateLimit"] = true
	}

	for _, headerName := range headerNames {
		var (
			fieldType string
			parse     string
			doc       string
		)
		for _, ref := range headers[headerName] {
			headerPtr := ptr + "/" + engine.EscapePointerToken(ref.status) + "/headers/" + engine.EscapePointerToken(headerName)
			typ, headerParse, err := b.headerType(ref.header.Schema, headerPtr)
			if err != nil {
				return nil, err
			}
			if fieldType != "" && (fieldType != typ || parse != headerParse) {
				return nil, fmt.Errorf(
					"clientgen: %s: response header %q has conflicting schemas",
					headerPtr, headerName,
				)
			}
			fieldType, parse = typ, headerParse
			if doc == "" {
				doc = ref.header.Description
			}
		}
		field := engine.UniqueResultField(tsResultHeaderField(headerName), used, "headerValue")
		result.Headers = append(result.Headers, tsResultHeader{
			Wire:  headerName,
			Field: field,
			Type:  fieldType,
			Parse: parse,
			Doc:   doc,
		})
	}

	for _, success := range op.Successes {
		field := engine.UniqueResultField(tsStatusField(success.Status), used, "status")
		status := tsResultStatus{
			Code:  success.Status,
			Field: field,
			Kind:  success.Kind,
			Doc:   success.Description,
		}
		switch success.Kind {
		case engine.ResponseJSON:
			statusPtr := ptr + "/" + engine.EscapePointerToken(success.Status) + "/content/" + engine.EscapePointerToken(success.MediaType) + "/schema"
			typ, err := b.methodTypeExpr(success.Schema, name+field, statusPtr, engine.DirOutput)
			if err != nil {
				return nil, err
			}
			status.Type = typ
		case engine.ResponseText:
			status.Type = "string"
		case engine.ResponseNone:
		default:
			return nil, fmt.Errorf(
				"clientgen: %s: response status %s cannot be decoded into a result",
				ptr, success.Status,
			)
		}
		result.Statuses = append(result.Statuses, status)
	}
	return result, nil
}

func buildTSFailure(b *tsBuilder, op *engine.Operation, name string) (*tsFailureDecl, error) {
	ptr := engine.JSONPointer("paths", op.Path, strings.ToLower(op.Method), "responses")
	failure := &tsFailureDecl{
		Name: name,
		Doc:  name + " is returned by " + engine.GoLocal(op.ID) + " for documented non-2xx responses.",
	}
	used := map[string]bool{
		"base": true, "statusCode": true, "headers": true, "problem": true,
		"rateLimit": true, "name": true, "message": true,
	}
	var headerNames []string
	for _, response := range op.Failures {
		for headerName := range response.Headers {
			headerNames = append(headerNames, headerName)
		}
		field := engine.UniqueResultField(tsStatusField(response.Status), used, "status")
		status := tsFailureStatus{
			Code:  response.Status,
			Field: field,
			Kind:  response.Kind,
			Doc:   response.Description,
		}
		switch response.Kind {
		case engine.ResponseJSON:
			statusPtr := ptr + "/" + engine.EscapePointerToken(response.Status) + "/content/" + engine.EscapePointerToken(response.MediaType) + "/schema"
			typ, err := b.methodTypeExpr(response.Schema, name+field, statusPtr, engine.DirOutput)
			if err != nil {
				return nil, err
			}
			status.Type = typ
		case engine.ResponseText:
			status.Type = "string"
		case engine.ResponseNone, engine.ResponseStream:
			// The base error retains the raw body and headers.
		}
		failure.Statuses = append(failure.Statuses, status)
	}
	failure.RateLimited = engine.HasRateLimitHeaders(headerNames)
	return failure, nil
}

func (b *tsBuilder) nullableSchema(schema *openapi.Schema, ptr string, depth int) (bool, error) {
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
			return false, fmt.Errorf("clientgen: %s: reference to missing component %q", ptr, name)
		}
		return b.nullableSchema(target, ptr, depth+1)
	}
	if engine.HasNullType(schema.Type) {
		return true, nil
	}
	return len(schema.AnyOf) == 2 &&
		(engine.IsNullSchema(schema.AnyOf[0]) || engine.IsNullSchema(schema.AnyOf[1])), nil
}

func buildTSPagination(b *tsBuilder, op *engine.Operation, method tsMethod) (*tsPagination, error) {
	result := method.Result
	if result == nil || !result.Paginated || method.Body != nil {
		return nil, nil
	}
	var bodies []*engine.Response
	for _, success := range op.Successes {
		if success.HasContent {
			bodies = append(bodies, success)
		}
	}
	if len(bodies) != 1 || bodies[0].Kind != engine.ResponseJSON {
		return nil, nil
	}
	response := bodies[0]
	headerNames := make([]string, 0, len(response.Headers))
	for name := range response.Headers {
		headerNames = append(headerNames, name)
	}
	if !engine.HasPaginationHeaderNames(headerNames) {
		return nil, nil
	}
	ptr := engine.JSONPointer("paths", op.Path, strings.ToLower(op.Method), "responses", response.Status, "content", response.MediaType, "schema")
	array, err := b.isArraySchema(response.Schema, ptr)
	if err != nil {
		return nil, err
	}
	if !array {
		return nil, nil
	}
	var status *tsResultStatus
	for i := range result.Statuses {
		if result.Statuses[i].Kind == engine.ResponseJSON &&
			result.Statuses[i].Code == response.Status &&
			result.Statuses[i].Type != "" {
			status = &result.Statuses[i]
			break
		}
	}
	if status == nil {
		return nil, nil
	}
	parameter := engine.FindQueryParameter(op, "page")
	if parameter == nil {
		return nil, nil
	}
	integer, err := b.isIntegerSchema(
		parameter.Schema,
		engine.OperationParameterPointer(op, parameter.Name),
	)
	if err != nil {
		return nil, err
	}
	if !integer {
		return nil, nil
	}
	pageField := ""
	for _, param := range method.Query {
		if param.Wire == "page" {
			pageField = param.Field
			break
		}
	}
	if pageField == "" {
		return nil, nil
	}
	return &tsPagination{
		ResultStatus: status.Field,
		PageType:     status.Type,
		PageField:    pageField,
	}, nil
}

func hasStatus(responses []*engine.Response, status string) bool {
	for _, response := range responses {
		if response.Status == status {
			return true
		}
	}
	return false
}

func tsStatusField(status string) string {
	if status == "default" {
		return "default"
	}
	if engine.IsStatusWildcard(status) {
		return "status" + strings.ToLower(status)
	}
	return "status" + status
}

func tsResultHeaderField(name string) string {
	if strings.EqualFold(name, "ETag") {
		return "etag"
	}
	return tsIdentifier(name)
}

func tsPathExpression(path string, pathArgs map[string]string) (string, error) {
	var parts []string
	rest := path
	for {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			break
		}
		closeIndex := strings.IndexByte(rest[open:], '}')
		if closeIndex < 0 {
			return "", fmt.Errorf("clientgen: path %q has an unterminated parameter", path)
		}
		closeIndex += open
		if open > 0 {
			parts = append(parts, tsQuote(rest[:open]))
		}
		name := rest[open+1 : closeIndex]
		arg, ok := pathArgs[name]
		if !ok {
			return "", fmt.Errorf("clientgen: path %q uses undocumented parameter %q", path, name)
		}
		parts = append(parts, "encodePathParam("+arg+")")
		rest = rest[closeIndex+1:]
	}
	if rest != "" || len(parts) == 0 {
		parts = append(parts, tsQuote(rest))
	}
	return strings.Join(parts, " + "), nil
}

// tsJoinSeparator returns the separator used to flatten an array parameter, or
// the empty string when the runtime should repeat the parameter.
func tsJoinSeparator(param *engine.Parameter) string {
	if param.Kind != engine.ParameterArray {
		return ""
	}
	if param.In == "header" {
		return ","
	}
	switch param.Style {
	case "spaceDelimited":
		return " "
	case "pipeDelimited":
		return "|"
	case "form":
		if !param.Explode {
			return ","
		}
	}
	return ""
}

func tsMethodDoc(op *engine.Operation) string {
	doc := op.Summary
	if doc == "" {
		doc = op.ID
	}
	if op.Description != "" && op.Description != op.Summary {
		doc += "\n\n" + op.Description
	}
	doc += "\n\n" + op.Method + " " + op.Path
	if op.NeedsResult {
		doc += "\n\nThe result carries the status code, response headers, and one field per documented success status."
	}
	if len(op.Failures) > 0 {
		doc += "\n\nDocumented failures are returned as typed errors."
	}
	if op.Deprecated {
		doc += "\n\n@deprecated"
	}
	return doc
}

func renderTSModels(b *tsBuilder, header string) []byte {
	var out strings.Builder
	out.WriteString(header)
	if len(b.order) == 0 {
		out.WriteString("export {}\n")
		return []byte(out.String())
	}
	for i, name := range b.order {
		if i > 0 {
			out.WriteString("\n")
		}
		decl := b.decls[name]
		writeTSDoc(&out, decl.Doc, "")
		if decl.Alias != "" {
			fmt.Fprintf(&out, "export type %s = %s\n", name, decl.Alias)
			continue
		}
		fmt.Fprintf(&out, "export interface %s {\n", name)
		for _, field := range decl.Fields {
			writeTSDoc(&out, field.Doc, "  ")
			optional := ""
			if field.Optional {
				optional = "?"
			}
			fmt.Fprintf(&out, "  %s%s: %s\n", tsPropertyName(field.Name), optional, field.Type)
		}
		if decl.IndexType != "" {
			fmt.Fprintf(&out, "  [key: string]: %s\n", decl.IndexType)
		}
		out.WriteString("}\n")
	}
	return []byte(out.String())
}

func renderTSParams(decls []tsParamsDecl, header string) []byte {
	var out strings.Builder
	out.WriteString(header)
	if len(decls) == 0 {
		out.WriteString("export {}\n")
		return []byte(out.String())
	}
	usesModels := false
	for _, decl := range decls {
		for _, field := range decl.Fields {
			if strings.Contains(field.Type, "Models.") {
				usesModels = true
			}
		}
	}
	if usesModels {
		out.WriteString("import type * as Models from \"./models.gen.js\"\n\n")
	}
	for i, decl := range decls {
		if i > 0 {
			out.WriteString("\n")
		}
		writeTSDoc(&out, decl.Doc, "")
		fmt.Fprintf(&out, "export interface %s {\n", decl.Name)
		for _, field := range decl.Fields {
			writeTSDoc(&out, field.Doc, "  ")
			optional := ""
			if field.Optional {
				optional = "?"
			}
			fmt.Fprintf(&out, "  %s%s: %s\n", tsPropertyName(field.Name), optional, field.Type)
		}
		out.WriteString("}\n")
	}
	return []byte(out.String())
}

func renderTSResults(decls []*tsResultDecl, runtime, header string) []byte {
	var out strings.Builder
	out.WriteString(header)
	if len(decls) == 0 {
		out.WriteString("export {}\n")
		return []byte(out.String())
	}
	usesModels := false
	usesJSON := false
	usesText := false
	usesPagination := false
	usesRateLimit := false
	parseKinds := make(map[string]bool)
	for _, decl := range decls {
		usesPagination = usesPagination || decl.Paginated
		usesRateLimit = usesRateLimit || decl.RateLimited
		for _, header := range decl.Headers {
			parseKinds[header.Parse] = true
		}
		for _, status := range decl.Statuses {
			if strings.Contains(status.Type, "Models.") {
				usesModels = true
			}
			switch status.Kind {
			case engine.ResponseJSON:
				if status.Type != "" {
					usesJSON = true
				}
			case engine.ResponseText:
				usesText = true
			}
		}
	}

	out.WriteString("import {\n")
	out.WriteString("  DecodeError,\n")
	out.WriteString("  type ResponseData,\n")
	if usesJSON {
		out.WriteString("  decodeJson,\n")
	}
	if usesText {
		out.WriteString("  decodeText,\n")
	}
	if parseKinds["integer"] {
		out.WriteString("  parseHeaderInteger,\n")
	}
	if parseKinds["number"] {
		out.WriteString("  parseHeaderNumber,\n")
	}
	if parseKinds["boolean"] {
		out.WriteString("  parseHeaderBoolean,\n")
	}
	if parseKinds["date"] {
		out.WriteString("  parseHeaderDate,\n")
	}
	if usesPagination {
		out.WriteString("  type PaginationInfo,\n")
		out.WriteString("  paginationFromHeaders,\n")
	}
	if usesRateLimit {
		out.WriteString("  type RateLimitInfo,\n")
		out.WriteString("  rateLimitFromHeaders,\n")
	}
	fmt.Fprintf(&out, "} from %s\n", tsQuote(runtime))
	if usesModels {
		out.WriteString("\nimport type * as Models from \"./models.gen.js\"\n")
	}
	out.WriteString("\n")

	for i, decl := range decls {
		if i > 0 {
			out.WriteString("\n")
		}
		writeTSDoc(&out, decl.Doc, "")
		fmt.Fprintf(&out, "export interface %s {\n", decl.Name)
		out.WriteString("  statusCode: number\n")
		out.WriteString("  headers: Headers\n")
		if decl.NotModified {
			out.WriteString("  notModified: boolean\n")
		}
		for _, header := range decl.Headers {
			writeTSDoc(&out, header.Doc, "  ")
			fmt.Fprintf(&out, "  %s?: %s\n", header.Field, header.Type)
		}
		for _, status := range decl.Statuses {
			if status.Type == "" {
				continue
			}
			writeTSDoc(&out, status.Doc, "  ")
			fmt.Fprintf(&out, "  %s?: %s\n", status.Field, status.Type)
		}
		if decl.Paginated {
			out.WriteString("\n  /** Returns the pagination metadata from the response headers. */\n")
			out.WriteString("  pagination(): PaginationInfo\n")
		}
		if decl.RateLimited {
			out.WriteString("\n  /** Returns the rate limit metadata from the response headers. */\n")
			out.WriteString("  rateLimit(): RateLimitInfo | undefined\n")
		}
		out.WriteString("}\n\n")

		fmt.Fprintf(&out, "export function decode%s(response: ResponseData): %s {\n", decl.Name, decl.Name)
		out.WriteString("  const { status, headers")
		if tsResultUsesBody(decl) {
			out.WriteString(", body")
		}
		out.WriteString(" } = response\n")
		fmt.Fprintf(&out, "  const result: %s = {\n", decl.Name)
		out.WriteString("    statusCode: status,\n")
		out.WriteString("    headers,\n")
		if decl.NotModified {
			out.WriteString("    notModified: status === 304,\n")
		}
		if decl.Paginated {
			out.WriteString("    pagination: () => paginationFromHeaders(headers),\n")
		}
		if decl.RateLimited {
			out.WriteString("    rateLimit: () => rateLimitFromHeaders(headers),\n")
		}
		out.WriteString("  }\n")

		for _, header := range decl.Headers {
			fmt.Fprintf(&out, "  {\n    const value = headers.get(%s)\n", tsQuote(header.Wire))
			out.WriteString("    if (value !== null && value !== \"\") {\n")
			switch header.Parse {
			case "integer":
				fmt.Fprintf(&out, "      result.%s = parseHeaderInteger(value)\n", header.Field)
			case "number":
				fmt.Fprintf(&out, "      result.%s = parseHeaderNumber(value)\n", header.Field)
			case "boolean":
				fmt.Fprintf(&out, "      result.%s = parseHeaderBoolean(value)\n", header.Field)
			case "date":
				fmt.Fprintf(&out, "      result.%s = parseHeaderDate(value)\n", header.Field)
			default:
				fmt.Fprintf(&out, "      result.%s = value\n", header.Field)
			}
			out.WriteString("    }\n  }\n")
		}

		renderTSResultSwitch(&out, decl)
		out.WriteString("  return result\n}\n")
	}
	return []byte(out.String())
}

func renderTSResultSwitch(out *strings.Builder, decl *tsResultDecl) {
	out.WriteString("  switch (status) {\n")
	var wildcard *tsResultStatus
	hasDefaultCase := false
	for i := range decl.Statuses {
		status := &decl.Statuses[i]
		if status.Code == "2XX" {
			wildcard = status
			continue
		}
		hasDefaultCase = true
		fmt.Fprintf(out, "    case %s:\n", status.Code)
		renderTSStatusAssignment(out, status, "      ")
	}
	if wildcard != nil {
		out.WriteString("    default:\n")
		out.WriteString("      if (status >= 200 && status < 300) {\n")
		renderTSStatusAssignment(out, wildcard, "        ")
		out.WriteString("      }\n")
		out.WriteString("      throw new DecodeError(\n")
		out.WriteString("        status,\n")
		out.WriteString("        new Error(`unexpected status ${status}`),\n")
		out.WriteString("      )\n")
	} else if hasDefaultCase {
		out.WriteString("    default:\n")
		out.WriteString("      throw new DecodeError(\n")
		out.WriteString("        status,\n")
		out.WriteString("        new Error(`unexpected status ${status}`),\n")
		out.WriteString("      )\n")
	}
	out.WriteString("  }\n")
}

func renderTSStatusAssignment(out *strings.Builder, status *tsResultStatus, indent string) {
	switch status.Kind {
	case engine.ResponseJSON:
		fmt.Fprintf(
			out,
			"%sresult.%s = decodeJson<%s>(status, body)\n",
			indent, status.Field, status.Type,
		)
	case engine.ResponseText:
		fmt.Fprintf(out, "%sresult.%s = decodeText(body)\n", indent, status.Field)
	}
	out.WriteString(indent + "break\n")
}

func renderTSErrors(decls []*tsFailureDecl, runtime, header string) []byte {
	var out strings.Builder
	out.WriteString(header)
	if len(decls) == 0 {
		out.WriteString("export {}\n")
		return []byte(out.String())
	}
	usesModels := false
	usesJSON := false
	usesText := false
	usesRateLimit := false
	for _, decl := range decls {
		usesRateLimit = usesRateLimit || decl.RateLimited
		for _, status := range decl.Statuses {
			if strings.Contains(status.Type, "Models.") {
				usesModels = true
			}
			switch status.Kind {
			case engine.ResponseJSON:
				if status.Type != "" {
					usesJSON = true
				}
			case engine.ResponseText:
				usesText = true
			}
		}
	}

	out.WriteString("import {\n")
	out.WriteString("  ApiError,\n")
	out.WriteString("  apiError,\n")
	out.WriteString("  type ErrorDecoder,\n")
	if usesJSON {
		out.WriteString("  decodeJson,\n")
	}
	if usesText {
		out.WriteString("  decodeText,\n")
	}
	if usesRateLimit {
		out.WriteString("  type RateLimitInfo,\n")
		out.WriteString("  rateLimitFromHeaders,\n")
	}
	fmt.Fprintf(&out, "} from %s\n", tsQuote(runtime))
	if usesModels {
		out.WriteString("\nimport type * as Models from \"./models.gen.js\"\n")
	}
	out.WriteString("\n")

	for i, decl := range decls {
		if i > 0 {
			out.WriteString("\n")
		}
		writeTSDoc(&out, decl.Doc, "")
		fmt.Fprintf(&out, "export class %s extends ApiError {\n", decl.Name)
		out.WriteString("  /** The undecorated error from the runtime. */\n")
		out.WriteString("  readonly base: ApiError\n")
		for _, status := range decl.Statuses {
			if status.Type == "" {
				continue
			}
			writeTSDoc(&out, status.Doc, "  ")
			fmt.Fprintf(&out, "  %s?: %s\n", status.Field, status.Type)
		}
		out.WriteString("\n  constructor(base: ApiError) {\n")
		out.WriteString("    super(base.status, base.headers, base.body, base.problem)\n")
		fmt.Fprintf(&out, "    this.name = %s\n", tsQuote(decl.Name))
		out.WriteString("    this.base = base\n")
		out.WriteString("  }\n\n")
		out.WriteString("  /** The HTTP status code of the failed response. */\n")
		out.WriteString("  get statusCode(): number {\n    return this.status\n  }\n")
		if decl.RateLimited {
			out.WriteString("\n  /** Returns the rate limit metadata from the response headers. */\n")
			out.WriteString("  rateLimit(): RateLimitInfo | undefined {\n")
			out.WriteString("    return rateLimitFromHeaders(this.headers)\n  }\n")
		}
		out.WriteString("}\n\n")

		fmt.Fprintf(
			&out,
			"export const %sDecoder: ErrorDecoder = {\n",
			engine.GoLocal(decl.Name),
		)
		out.WriteString("  decode(status, headers, body) {\n")
		out.WriteString("    const base = apiError(status, headers, body)\n")
		fmt.Fprintf(&out, "    const error = new %s(base)\n", decl.Name)
		renderTSFailureBranches(&out, decl)
		out.WriteString("    return error\n")
		out.WriteString("  },\n}\n")
	}
	return []byte(out.String())
}

func renderTSFailureBranches(out *strings.Builder, decl *tsFailureDecl) {
	var branches []*tsFailureStatus
	var fallback *tsFailureStatus
	for i := range decl.Statuses {
		status := &decl.Statuses[i]
		if status.Code == "default" {
			fallback = status
			continue
		}
		branches = append(branches, status)
	}
	for i, status := range branches {
		if i == 0 {
			fmt.Fprintf(out, "    if (%s) {\n", tsStatusCondition(status.Code))
		} else {
			fmt.Fprintf(out, "    } else if (%s) {\n", tsStatusCondition(status.Code))
		}
		renderTSFailureAssignment(out, status, "      ")
	}
	if fallback != nil {
		if len(branches) == 0 {
			renderTSFailureAssignment(out, fallback, "    ")
			return
		}
		out.WriteString("    } else {\n")
		renderTSFailureAssignment(out, fallback, "      ")
	}
	if len(branches) > 0 {
		out.WriteString("    }\n")
	}
}

func renderTSFailureAssignment(out *strings.Builder, status *tsFailureStatus, indent string) {
	switch status.Kind {
	case engine.ResponseJSON:
		if status.Type == "" {
			return
		}
		out.WriteString(indent + "if (body.byteLength > 0) {\n")
		fmt.Fprintf(
			out,
			"%s  error.%s = decodeJson<%s>(status, body)\n",
			indent, status.Field, status.Type,
		)
		out.WriteString(indent + "}\n")
	case engine.ResponseText:
		fmt.Fprintf(out, "%serror.%s = decodeText(body)\n", indent, status.Field)
	}
}

func tsStatusCondition(code string) string {
	if engine.IsStatusWildcard(code) {
		digit := int(code[0] - '0')
		return fmt.Sprintf("status >= %d00 && status < %d00", digit, digit+1)
	}
	return "status === " + code
}

func renderTSClient(
	api *engine.API,
	methods []tsMethod,
	security []engine.SecurityConstant,
	runtime, header string,
) []byte {
	var out strings.Builder
	out.WriteString(header)

	imports := tsClientImports(methods)
	out.WriteString("import {\n")
	for _, name := range imports.runtime {
		out.WriteString("  " + name + ",\n")
	}
	fmt.Fprintf(&out, "} from %s\n", tsQuote(runtime))

	if imports.models {
		out.WriteString("\nimport type * as Models from \"./models.gen.js\"\n")
	}
	if imports.params {
		out.WriteString("import type * as Params from \"./params.gen.js\"\n")
	}
	if imports.results {
		out.WriteString("import * as Results from \"./results.gen.js\"\n")
	}
	if imports.errors {
		out.WriteString("import * as Errors from \"./errors.gen.js\"\n")
	}
	out.WriteString("\n")

	baseURL := engine.DefaultServerURL(api)
	if baseURL == "" {
		out.WriteString("/** No server URL is declared in the OpenAPI document. */\n")
	} else {
		out.WriteString("/** The first server URL in the OpenAPI document. */\n")
	}
	fmt.Fprintf(&out, "export const defaultBaseUrl = %s\n\n", tsQuote(baseURL))

	for _, constant := range security {
		writeTSDoc(&out, constant.Doc, "")
		fmt.Fprintf(&out, "export const %s = %s\n\n", constant.Name, tsQuote(constant.Value))
	}

	out.WriteString("export type ClientOptions = HttpClientOptions\n\n")
	out.WriteString("export class Client {\n")
	out.WriteString("  readonly http: HttpClient\n\n")
	out.WriteString("  constructor(options: ClientOptions = {}) {\n")
	out.WriteString("    const { baseUrl, ...rest } = options\n")
	out.WriteString("    this.http = new HttpClient({\n")
	out.WriteString("      ...rest,\n")
	out.WriteString("      baseUrl: baseUrl ?? defaultBaseUrl,\n")
	out.WriteString("    })\n")
	out.WriteString("  }\n")

	for _, method := range methods {
		renderTSMethod(&out, method)
	}
	for _, method := range methods {
		if method.Pagination != nil {
			renderTSPagesMethod(&out, method)
		}
	}
	out.WriteString("}\n")
	return []byte(out.String())
}

func tsResultUsesBody(decl *tsResultDecl) bool {
	for _, status := range decl.Statuses {
		if status.Type != "" {
			return true
		}
	}
	return false
}

type tsClientImportSet struct {
	runtime []string
	models  bool
	params  bool
	results bool
	errors  bool
}

func tsClientImports(methods []tsMethod) tsClientImportSet {
	set := tsClientImportSet{}
	needs := map[string]bool{
		"HttpClient":             true,
		"type HttpClientOptions": true,
	}
	if len(methods) > 0 {
		needs["type CallOptions"] = true
		needs["type RequestOptions"] = true
	}
	for _, method := range methods {
		if methodHasQueryObject(method) {
			needs["type QueryValues"] = true
			needs["addQueryValue"] = true
		}
		if methodHasRawQuery(method) {
			needs["encodeQueryValueReserved"] = true
		}
		if len(method.PathArgs) > 0 {
			needs["encodePathParam"] = true
		}
		if methodHasQueryArray(method) || methodNeedsFormatValue(method) {
			needs["formatValue"] = true
		}
		if len(method.Cookie) > 0 {
			needs["formatCookieValue"] = true
		}
		for _, param := range method.Query {
			if param.Kind == engine.ParameterObject {
				if param.Style == "deepObject" {
					needs["deepObject"] = true
				} else if param.Explode {
					needs["objectValues"] = true
				} else {
					needs["joinObject"] = true
				}
			}
		}
		for _, param := range method.Header {
			if param.Kind == engine.ParameterObject {
				needs["joinObject"] = true
			}
		}
		if method.AutoIdempotencyKey {
			needs["newIdempotencyKey"] = true
		}
		if method.Body != nil {
			switch method.Body.Kind {
			case engine.BodyJSON:
				needs["jsonBody"] = true
			case engine.BodyForm:
				needs["formBody"] = true
			case engine.BodyMultipart:
				needs["multipartBody"] = true
			}
		}
		if method.SSE != nil {
			needs["SseStream"] = true
			needs[method.SSE.DecodeImport] = true
		}
		if method.Response != nil && method.Response.Kind == engine.ResponseStream && method.SSE == nil {
			needs["type StreamResponse"] = true
		}
		if method.Result != nil {
			set.results = true
		}
		if method.Failure != nil {
			set.errors = true
		}
		if method.ParamsName != "" {
			set.params = true
		}
		if strings.Contains(methodSignatureTypes(method), "Models.") {
			set.models = true
		}
	}
	order := []string{
		"HttpClient",
		"type CallOptions",
		"type HttpClientOptions",
		"type QueryValues",
		"type RequestOptions",
		"type StreamResponse",
		"SseStream",
		"sseJson",
		"sseBytes",
		"sseString",
		"jsonBody",
		"formBody",
		"multipartBody",
		"formatValue",
		"formatCookieValue",
		"newIdempotencyKey",
		"encodeQueryValueReserved",
		"encodePathParam",
		"objectValues",
		"joinObject",
		"deepObject",
		"addQueryValue",
	}
	for _, name := range order {
		if needs[name] {
			set.runtime = append(set.runtime, name)
		}
	}
	return set
}

func methodHasQueryObject(method tsMethod) bool {
	for _, param := range method.Query {
		if param.Kind != engine.ParameterScalar || !param.AllowReserved {
			return true
		}
	}
	return false
}

func methodHasRawQuery(method tsMethod) bool {
	for _, param := range method.Query {
		if param.Kind == engine.ParameterScalar && param.AllowReserved {
			return true
		}
	}
	return false
}

func methodHasQueryArray(method tsMethod) bool {
	for _, param := range method.Query {
		if param.Kind == engine.ParameterArray {
			return true
		}
	}
	return false
}

// methodNeedsFormatValue reports whether a text body, header formatting, or a
// joined cookie array needs the general scalar formatter.
func methodNeedsFormatValue(method tsMethod) bool {
	if method.Body != nil && method.Body.Kind == engine.BodyText {
		return true
	}
	for _, param := range method.Header {
		if param.Kind != engine.ParameterObject {
			return true
		}
	}
	for _, param := range method.Cookie {
		if param.Kind == engine.ParameterArray && !param.Explode {
			return true
		}
	}
	return false
}

func renderTSMethod(out *strings.Builder, method tsMethod) {
	out.WriteString("\n")
	writeTSDoc(out, method.Doc, "  ")

	args := make([]string, 0, len(method.PathArgs)+3)
	for _, arg := range method.PathArgs {
		args = append(args, arg.Name+": "+arg.Type)
	}
	if method.Body != nil {
		optional := "?"
		if method.Body.Required {
			optional = ""
		}
		args = append(args, "body"+optional+": "+method.Body.Type)
	}
	if method.ParamsName != "" {
		args = append(args, "params?: Params."+method.ParamsName)
	}
	args = append(args, "options?: CallOptions")

	returnType := methodReturnType(method)
	oneLine := fmt.Sprintf(
		"  async %s(%s): Promise<%s> {",
		method.Name, strings.Join(args, ", "), returnType,
	)
	if len(oneLine) <= 88 {
		out.WriteString(oneLine)
		out.WriteString("\n")
	} else {
		fmt.Fprintf(out, "  async %s(\n", method.Name)
		for _, arg := range args {
			fmt.Fprintf(out, "    %s,\n", arg)
		}
		fmt.Fprintf(out, "  ): Promise<%s> {\n", returnType)
	}
	out.WriteString("    const headers = new Headers(options?.headers)\n")
	accept := method.Accept
	if accept == "" {
		accept = "application/json"
	}
	fmt.Fprintf(out, "    if (!headers.has(\"Accept\")) {\n      headers.set(\"Accept\", %s)\n    }\n", tsQuote(accept))
	renderTSQuery(out, method)
	renderTSHeaders(out, method)
	renderTSCookies(out, method)
	if method.Body != nil && method.Body.Required && method.Body.ContentType != "" {
		fmt.Fprintf(
			out,
			"    if (!headers.has(\"Content-Type\")) {\n      headers.set(\"Content-Type\", %s)\n    }\n",
			tsQuote(method.Body.ContentType),
		)
	}

	fmt.Fprintf(out, "    const request: RequestOptions = {\n")
	fmt.Fprintf(out, "      method: %s,\n", tsQuote(method.HTTPMethod))
	fmt.Fprintf(out, "      path: %s,\n", method.PathExpr)
	if methodHasQueryObject(method) {
		out.WriteString("      query,\n")
	}
	if methodHasRawQuery(method) {
		out.WriteString("      rawQuery,\n")
	}
	out.WriteString("      headers,\n")
	if len(method.Cookie) > 0 {
		out.WriteString("      cookies,\n")
	}
	if method.Body != nil && method.Body.Required {
		fmt.Fprintf(out, "      body: %s,\n", tsBodyExpression(method.Body))
	}
	out.WriteString("      signal: options?.signal,\n")
	if method.BaseURL != "" {
		fmt.Fprintf(out, "      baseUrl: %s,\n", tsQuote(method.BaseURL))
	}
	if method.AllowNotModified {
		out.WriteString("      allowNotModified: true,\n")
	}
	if method.SecuritySet {
		out.WriteString("      security: ")
		out.WriteString(tsSecurityLiteral(method.Security))
		out.WriteString(",\n")
	}
	if method.Failure != nil {
		fmt.Fprintf(
			out,
			"      errorDecoder: Errors.%sDecoder,\n",
			engine.GoLocal(method.Failure.Name),
		)
	}
	out.WriteString("    }\n")

	if method.Body != nil && !method.Body.Required {
		out.WriteString("    if (body !== undefined) {\n")
		if method.Body.ContentType != "" {
			fmt.Fprintf(
				out,
				"      if (!headers.has(\"Content-Type\")) {\n        headers.set(\"Content-Type\", %s)\n      }\n",
				tsQuote(method.Body.ContentType),
			)
		}
		fmt.Fprintf(out, "      request.body = %s\n", tsBodyExpression(method.Body))
		out.WriteString("    }\n")
	}

	renderTSReturn(out, method)
	out.WriteString("  }\n")
}

func methodReturnType(method tsMethod) string {
	if method.Result != nil {
		return "Results." + method.Result.Name
	}
	if method.SSE != nil {
		return method.Response.Type
	}
	if method.Response == nil {
		return "void"
	}
	switch method.Response.Kind {
	case engine.ResponseJSON, engine.ResponseText, engine.ResponseStream:
		return method.Response.Type
	default:
		return "void"
	}
}

func renderTSQuery(out *strings.Builder, method tsMethod) {
	if methodHasQueryObject(method) {
		out.WriteString("    const query = Object.create(null) as QueryValues\n")
	}
	if methodHasRawQuery(method) {
		out.WriteString("    let rawQuery = \"\"\n")
	}
	for _, param := range method.Query {
		if param.Kind == engine.ParameterScalar && param.AllowReserved {
			fmt.Fprintf(out, "    if (params?.%s != null) {\n", param.Field)
			fmt.Fprintf(
				out,
				"      rawQuery += \"&\" + %s + \"=\" + encodeQueryValueReserved(params.%s)\n",
				tsQuote(param.Wire), param.Field,
			)
			out.WriteString("    }\n")
			continue
		}
		fmt.Fprintf(out, "    if (params?.%s != null) {\n", param.Field)
		switch param.Kind {
		case engine.ParameterArray:
			if param.Style == "form" && param.Explode {
				fmt.Fprintf(
					out,
					"      addQueryValue(query, %s, params.%s.map(formatValue))\n",
					tsQuote(param.Wire), param.Field,
				)
			} else {
				separator := tsJoinSeparator(&engine.Parameter{
					Kind: param.Kind, In: "query", Style: param.Style, Explode: param.Explode,
				})
				fmt.Fprintf(
					out,
					"      addQueryValue(query, %s, params.%s.map(formatValue).join(%s))\n",
					tsQuote(param.Wire), param.Field, tsQuote(separator),
				)
			}
		case engine.ParameterObject:
			switch {
			case param.Style == "deepObject":
				fmt.Fprintf(
					out,
					"      for (const [name, value] of deepObject(%s, params.%s)) {\n",
					tsQuote(param.Wire), param.Field,
				)
				out.WriteString("        addQueryValue(query, name, value)\n      }\n")
			case param.Explode:
				fmt.Fprintf(
					out,
					"      for (const [name, value] of objectValues(params.%s)) {\n",
					param.Field,
				)
				out.WriteString("        addQueryValue(query, name, value)\n      }\n")
			default:
				fmt.Fprintf(
					out,
					"      addQueryValue(query, %s, joinObject(params.%s, false, \",\"))\n",
					tsQuote(param.Wire), param.Field,
				)
			}
		default:
			fmt.Fprintf(out, "      addQueryValue(query, %s, params.%s)\n", tsQuote(param.Wire), param.Field)
		}
		out.WriteString("    }\n")
	}
}

func renderTSHeaders(out *strings.Builder, method tsMethod) {
	if method.AutoIdempotencyKey {
		out.WriteString("    if (!headers.has(\"Idempotency-Key\")) {\n      headers.set(\"Idempotency-Key\", newIdempotencyKey())\n    }\n")
	}
	for _, param := range method.Header {
		fmt.Fprintf(out, "    if (params?.%s != null) {\n", param.Field)
		switch param.Kind {
		case engine.ParameterArray:
			fmt.Fprintf(
				out,
				"      headers.set(%s, params.%s.map(formatValue).join(\",\"))\n",
				tsQuote(param.Wire), param.Field,
			)
		case engine.ParameterObject:
			fmt.Fprintf(
				out,
				"      headers.set(%s, joinObject(params.%s, %t, \",\"))\n",
				tsQuote(param.Wire), param.Field, param.Explode,
			)
		default:
			fmt.Fprintf(
				out,
				"      headers.set(%s, formatValue(params.%s))\n",
				tsQuote(param.Wire), param.Field,
			)
		}
		out.WriteString("    }\n")
	}
}

func renderTSCookies(out *strings.Builder, method tsMethod) {
	if len(method.Cookie) == 0 {
		return
	}
	out.WriteString("    const cookies: string[] = []\n")
	for _, param := range method.Cookie {
		fmt.Fprintf(out, "    if (params?.%s != null) {\n", param.Field)
		switch param.Kind {
		case engine.ParameterArray:
			if param.Explode {
				fmt.Fprintf(out, "      for (const value of params.%s) {\n", param.Field)
				fmt.Fprintf(
					out,
					"        cookies.push(%s + formatCookieValue(value))\n",
					tsQuote(param.Wire+"="),
				)
				out.WriteString("      }\n")
			} else {
				fmt.Fprintf(
					out,
					"      cookies.push(%s + formatCookieValue(params.%s.map(formatValue).join(\",\")))\n",
					tsQuote(param.Wire+"="), param.Field,
				)
			}
		default:
			fmt.Fprintf(
				out,
				"      cookies.push(%s + formatCookieValue(params.%s))\n",
				tsQuote(param.Wire+"="), param.Field,
			)
		}
		out.WriteString("    }\n")
	}
}

func tsBodyExpression(body *tsBody) string {
	switch body.Kind {
	case engine.BodyJSON:
		return "jsonBody(body)"
	case engine.BodyForm:
		return "formBody(body" + tsFormEncodings(body.FormEncodings) + ")"
	case engine.BodyMultipart:
		files := make([]string, 0, len(body.MultipartFiles))
		for _, file := range body.MultipartFiles {
			if file.ContentType == "" {
				files = append(files, tsQuote(file.Name))
				continue
			}
			fields := []string{
				"name: " + tsQuote(file.Name),
				"contentType: " + tsQuote(file.ContentType),
			}
			files = append(files, "{ "+strings.Join(fields, ", ")+" }")
		}
		encodings := tsFormEncodings(body.FormEncodings)
		if len(files) == 0 && encodings == "" {
			return "multipartBody(body)"
		}
		return "multipartBody(body, [" + strings.Join(files, ", ") + "]" + encodings + ")"
	case engine.BodyText:
		return "formatValue(body)"
	default:
		return "body"
	}
}

func tsFormEncodings(encodings []engine.FormEncoding) string {
	if len(encodings) == 0 {
		return ""
	}
	parts := make([]string, 0, len(encodings))
	for _, encoding := range encodings {
		if encoding.Separator == "" {
			continue
		}
		parts = append(parts, tsQuote(encoding.Name)+": { separator: "+tsQuote(encoding.Separator)+" }")
	}
	if len(parts) == 0 {
		return ""
	}
	return ", {" + strings.Join(parts, ", ") + "}"
}

func tsSecurityLiteral(security [][]tsSecurityScheme) string {
	if len(security) == 0 {
		return "[]"
	}
	var out strings.Builder
	out.WriteString("[")
	for i, requirement := range security {
		if i > 0 {
			out.WriteString(", ")
		}
		out.WriteString("[")
		for j, scheme := range requirement {
			if j > 0 {
				out.WriteString(", ")
			}
			fmt.Fprintf(&out, "{ name: %s", tsQuote(scheme.Name))
			if len(scheme.Scopes) > 0 {
				out.WriteString(", scopes: [")
				for k, scope := range scheme.Scopes {
					if k > 0 {
						out.WriteString(", ")
					}
					out.WriteString(tsQuote(scope))
				}
				out.WriteString("]")
			}
			out.WriteString(" }")
		}
		out.WriteString("]")
	}
	out.WriteString("]")
	return out.String()
}

func renderTSReturn(out *strings.Builder, method tsMethod) {
	switch {
	case method.Result != nil:
		fmt.Fprintf(
			out,
			"    return this.http.request<Results.%s>(request, Results.decode%s)\n",
			method.Result.Name, method.Result.Name,
		)
	case method.SSE != nil:
		out.WriteString("    const response = await this.http.stream(request)\n")
		out.WriteString("    const reconnect = async (lastEventID: string) => {\n")
		out.WriteString("      const nextHeaders = new Headers(request.headers)\n")
		out.WriteString("      if (lastEventID !== \"\") {\n")
		out.WriteString("        nextHeaders.set(\"Last-Event-ID\", lastEventID)\n")
		out.WriteString("      }\n")
		out.WriteString("      return this.http.stream({ ...request, headers: nextHeaders })\n")
		out.WriteString("    }\n")
		fmt.Fprintf(
			out,
			"    return new SseStream<%s>(response, {\n",
			method.SSE.EventType,
		)
		fmt.Fprintf(out, "      decode: %s,\n", method.SSE.DecodeExpr)
		out.WriteString("      reconnect,\n")
		out.WriteString("      signal: options?.signal,\n")
		out.WriteString("    })\n")
	case method.Response == nil:
		out.WriteString("    await this.http.requestNoContent(request)\n")
	default:
		switch method.Response.Kind {
		case engine.ResponseJSON:
			fmt.Fprintf(out, "    return this.http.requestJSON<%s>(request)\n", method.Response.Type)
		case engine.ResponseText:
			out.WriteString("    return this.http.requestText(request)\n")
		case engine.ResponseStream:
			out.WriteString("    return this.http.stream(request)\n")
		default:
			out.WriteString("    await this.http.requestNoContent(request)\n")
		}
	}
}

func renderTSPagesMethod(out *strings.Builder, method tsMethod) {
	page := method.Pagination
	if page == nil {
		return
	}
	out.WriteString("\n")
	fmt.Fprintf(out, "  /** %sPages iterates over the pages returned by %s. */\n", method.Name, method.Name)
	args := make([]string, 0, len(method.PathArgs)+2)
	for _, arg := range method.PathArgs {
		args = append(args, arg.Name+": "+arg.Type)
	}
	if method.ParamsName != "" {
		args = append(args, "params?: Params."+method.ParamsName)
	}
	args = append(args, "options?: CallOptions")
	pageType := tsNonNullType(page.PageType)
	oneLine := fmt.Sprintf(
		"  async *%sPages(%s): AsyncGenerator<%s, void, void> {",
		method.Name, strings.Join(args, ", "), pageType,
	)
	if len(oneLine) <= 88 {
		out.WriteString(oneLine)
		out.WriteString("\n")
	} else {
		fmt.Fprintf(out, "  async *%sPages(\n", method.Name)
		for _, arg := range args {
			fmt.Fprintf(out, "    %s,\n", arg)
		}
		fmt.Fprintf(out, "  ): AsyncGenerator<%s, void, void> {\n", pageType)
	}
	out.WriteString("    let next = params\n")
	out.WriteString("    for (;;) {\n")
	fmt.Fprintf(out, "      const result = await this.%s(", method.Name)
	callArgs := make([]string, 0, len(method.PathArgs)+2)
	for _, arg := range method.PathArgs {
		callArgs = append(callArgs, arg.Name)
	}
	if method.ParamsName != "" {
		callArgs = append(callArgs, "next")
	}
	callArgs = append(callArgs, "options")
	out.WriteString(strings.Join(callArgs, ", "))
	out.WriteString(")\n")
	fmt.Fprintf(out, "      const page = result.%s\n", page.ResultStatus)
	out.WriteString("      if (page === undefined || page === null) {\n")
	out.WriteString("        return\n")
	out.WriteString("      }\n")
	out.WriteString("      yield page\n")
	out.WriteString("      const info = result.pagination()\n")
	out.WriteString("      const nextPage = info.next()\n")
	out.WriteString("      if (nextPage === undefined) {\n")
	out.WriteString("        return\n")
	out.WriteString("      }\n")
	fmt.Fprintf(
		out,
		"      next = { ...(next ?? {}), %s: nextPage } as Params.%s\n",
		page.PageField, method.ParamsName,
	)
	out.WriteString("    }\n")
	out.WriteString("  }\n")
}

func renderTSIndex(header string) []byte {
	var out strings.Builder
	out.WriteString(header)
	out.WriteString("export * from \"./models.gen.js\"\n")
	out.WriteString("export * from \"./params.gen.js\"\n")
	out.WriteString("export * from \"./results.gen.js\"\n")
	out.WriteString("export * from \"./errors.gen.js\"\n")
	out.WriteString("export * from \"./client.gen.js\"\n")
	return []byte(out.String())
}

func methodSignatureTypes(method tsMethod) string {
	var out strings.Builder
	for _, arg := range method.PathArgs {
		out.WriteString(arg.Type)
		out.WriteString(" ")
	}
	if method.Body != nil {
		out.WriteString(method.Body.Type)
		out.WriteString(" ")
	}
	if method.Response != nil {
		out.WriteString(method.Response.Type)
	}
	if method.SSE != nil {
		out.WriteString(method.SSE.EventType)
	}
	if method.Pagination != nil {
		out.WriteString(" ")
		out.WriteString(method.Pagination.PageType)
	}
	return out.String()
}

// tsDocWithExamples appends example values to a JSDoc comment.
func tsDocWithExamples(doc string, examples ...any) string {
	parts := make([]string, 0, len(examples)+1)
	if doc = strings.TrimSpace(doc); doc != "" {
		parts = append(parts, doc)
	}
	for _, example := range examples {
		if text, ok := engine.ExampleJSON(example); ok {
			parts = append(parts, "@example "+text)
		}
	}
	return strings.Join(parts, "\n\n")
}

func writeTSDoc(out *strings.Builder, doc, indent string) {
	doc = strings.TrimSpace(doc)
	if doc == "" {
		return
	}
	out.WriteString(indent)
	out.WriteString("/**\n")
	for line := range strings.SplitSeq(doc, "\n") {
		line = strings.TrimRight(line, " \t")
		out.WriteString(indent)
		out.WriteString(" *")
		if line != "" {
			out.WriteString(" ")
			out.WriteString(strings.ReplaceAll(line, "*/", "* /"))
		}
		out.WriteString("\n")
	}
	out.WriteString(indent)
	out.WriteString(" */\n")
}

func tsQuote(s string) string {
	data, err := json.Marshal(s)
	if err != nil {
		return strconv.Quote(s)
	}
	return string(data)
}

// tsIdentifier converts a wire name to a lower camel case TypeScript
// identifier that does not collide with a reserved word.
func tsIdentifier(s string) string {
	name := engine.GoLocal(s)
	if tsReserved[name] {
		name += "Value"
	}
	return name
}

func tsPropertyName(name string) string {
	if isTSIdentifier(name) {
		return name
	}
	return tsQuote(name)
}

func isTSIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		switch {
		case r == '_' || r == '$':
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
			if i == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

var tsReserved = map[string]bool{
	"any": true, "arguments": true, "as": true, "async": true, "await": true,
	"boolean": true,
	"break":   true, "case": true, "catch": true, "class": true, "const": true,
	"constructor": true, "continue": true, "debugger": true, "declare": true,
	"default": true, "delete": true, "do": true, "else": true, "enum": true,
	"eval": true, "export": true, "extends": true, "false": true,
	"finally": true,
	"for":     true, "from": true, "function": true, "get": true, "if": true,
	"implements": true, "import": true, "in": true, "infer": true,
	"instanceof": true, "interface": true, "is": true, "keyof": true,
	"let": true, "module": true, "namespace": true, "never": true,
	"new": true, "null": true, "number": true, "object": true, "of": true,
	"package": true, "private": true, "protected": true, "public": true,
	"readonly": true, "require": true, "return": true, "set": true,
	"static": true, "string": true, "super": true, "switch": true,
	"symbol": true, "this": true, "throw": true, "true": true, "try": true,
	"type": true, "typeof": true, "undefined": true, "unknown": true,
	"var": true, "void": true, "while": true, "with": true, "yield": true,
}
