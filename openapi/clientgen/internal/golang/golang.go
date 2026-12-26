package golang

import (
	"fmt"
	"go/format"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

type goArg struct {
	Name string
	Type string
}

type goMethod struct {
	Name               string
	Doc                string
	Args               []goArg
	Response           string
	ResponseValue      string
	Method             string
	PathExpr           string
	Query              []goParam
	Header             []goParam
	Cookies            []goParam
	BodyArg            string
	BodyRequired       bool
	BodyPresence       string
	BodyKind           engine.BodyKind
	FormEncodings      []engine.FormEncoding
	ContentType        string
	Accept             string
	RawQuery           bool
	BaseURL            string
	Security           [][]goSecurityScheme
	SecuritySet        bool
	ResponseKind       engine.ResponseKind
	ErrorDecoder       string
	Pagination         *goPagination
	SSE                *goSSE
	AutoIdempotencyKey bool
	AllowNotModified   bool
}

// goSSE describes a typed Server-Sent Events response.
type goSSE struct {
	EventType string
	Decode    string
}

// reservedGoMethods names runtime Client methods that an operation must not
// shadow through the embedded client.
var reservedGoMethods = map[string]bool{
	"BaseURL":        true,
	"CSRFToken":      true,
	"Do":             true,
	"DoStream":       true,
	"DoText":         true,
	"FetchCSRFToken": true,
	"HTTPClient":     true,
	"Refresh":        true,
}

type goParam struct {
	Name               string
	Field              string
	Type               string
	Pointer            bool
	GuardNil           bool
	Slice              bool
	Kind               engine.ParameterKind
	Style              string
	Explode            bool
	AllowReserved      bool
	AutoIdempotencyKey bool
}

type goParams struct {
	Name   string
	Doc    string
	Fields []fieldIR
}

type goBuilder struct {
	tb       *typeBuilder
	methods  []goMethod
	params   []goParams
	security []engine.SecurityConstant
}

// Render generates the files of a Go client package.
func Render(api *engine.API, opts Options, header string) ([]engine.File, error) {
	g, err := buildGo(api, opts)
	if err != nil {
		return nil, err
	}

	type sourceFile struct {
		path   string
		source string
	}
	sources := []sourceFile{
		{"doc.gen.go", renderDocFile(api, opts, header)},
		{"client.gen.go", renderClientFile(api, opts, g, header)},
	}
	if len(g.tb.types) > 0 {
		sources = append(sources, sourceFile{"models.gen.go", renderModelsFile(opts, g, header)})
	}
	if len(g.params) > 0 {
		sources = append(sources, sourceFile{"params.gen.go", renderParamsFile(opts, g, header)})
	}

	files := make([]engine.File, 0, len(sources))
	for _, src := range sources {
		data, err := formatGo(src.path, src.source)
		if err != nil {
			return nil, err
		}
		files = append(files, engine.File{Path: src.path, Data: data})
	}
	return files, nil
}

func formatGo(path, source string) ([]byte, error) {
	formatted, err := format.Source([]byte(source))
	if err != nil {
		return nil, fmt.Errorf("clientgen: format %s: %w", path, err)
	}
	if len(formatted) == 0 || formatted[len(formatted)-1] != '\n' {
		formatted = append(formatted, '\n')
	}
	return formatted, nil
}

func buildGo(api *engine.API, opts Options) (*goBuilder, error) {
	g := &goBuilder{tb: newTypeBuilder(api.Components, opts.AllowAny)}
	defaultURL := engine.DefaultServerURL(api)
	usage, variants, err := engine.AnalyzeDirections(api)
	if err != nil {
		return nil, err
	}
	if err := g.tb.configureDirections(usage, variants); err != nil {
		return nil, err
	}

	methodNames := make(map[string]string)
	for _, op := range api.Operations {
		methodName := engine.GoExported(op.ID)
		if methodName == "Client" {
			return nil, fmt.Errorf(
				"clientgen: operationId %q maps to method Client, which conflicts with the generated Client type",
				op.ID,
			)
		}
		if reservedGoMethods[methodName] {
			return nil, fmt.Errorf(
				"clientgen: operationId %q maps to method %s, which shadows the embedded runtime Client method",
				op.ID, methodName,
			)
		}
		if previous, exists := methodNames[methodName]; exists {
			return nil, fmt.Errorf(
				"clientgen: operationIds %q and %q both map to Go method %s",
				previous, op.ID, methodName,
			)
		}
		methodNames[methodName] = op.ID
	}

	// Claim generated parameter type names before any schema is built so that
	// inline types and enum constants cannot steal them.
	for _, op := range api.Operations {
		if len(op.NonPathParameters) == 0 {
			continue
		}
		paramsName := engine.GoExported(op.ID) + "Params"
		if source, exists := g.tb.names[paramsName]; exists {
			return nil, fmt.Errorf(
				"clientgen: parameter type %s for operation %q collides with %s",
				paramsName, op.ID, source,
			)
		}
		g.tb.names[paramsName] = "parameters for operation " + op.ID
	}

	for _, op := range api.Operations {
		methodName := engine.GoExported(op.ID)
		operationBaseURL := ""
		if len(op.ServerOverride) > 0 {
			var err error
			operationBaseURL, err = engine.ResolveServerURL(op.ServerOverride[0], defaultURL)
			if err != nil {
				return nil, fmt.Errorf("clientgen: operation %q: %w", op.ID, err)
			}
		}

		usedArgs := map[string]bool{
			"c": true, "ctx": true, "params": true, "body": true,
			"path": true, "query": true, "header": true, "cookies": true,
			"req": true, "out": true,
			"context": true, "http": true, "url": true, "zhclient": true,
			"json": true, "time": true, "io": true, "zhsse": true, "rawQuery": true,
			"data": true, "stream": true, "err": true,
			"reconnect": true, "lastEventID": true,
			"next": true, "yield": true, "nextParams": true,
			"pageResult": true, "pageInfo": true, "pageNumber": true,
			"pageOK": true, "pageValue": true,
		}
		args := []goArg{{Name: "ctx", Type: "context.Context"}}

		pathArgs := make(map[string]string, len(op.PathParameters))
		for _, param := range op.PathParameters {
			argName := engine.UniqueArgName(engine.GoLocal(param.Name), usedArgs)
			ptr := engine.OperationParameterPointer(op, param.Name)
			argType, err := g.tb.goTypeDir(param.Schema, methodName+engine.GoExported(param.Name)+"Path", ptr, engine.DirInput)
			if err != nil {
				return nil, err
			}
			if strings.HasPrefix(argType, "*") {
				return nil, fmt.Errorf(
					"clientgen: %s %s: path parameter %q is nullable, which is not supported",
					op.Method, op.Path, param.Name,
				)
			}
			pathArgs[param.Name] = argName
			args = append(args, goArg{Name: argName, Type: argType})
		}

		pathExpr, err := goPathExpression(op.Path, pathArgs)
		if err != nil {
			return nil, err
		}

		var queryParams, headerParams, cookieParams []goParam
		if len(op.NonPathParameters) > 0 {
			paramsName := methodName + "Params"

			params := goParams{
				Name: paramsName,
				Doc:  paramsName + " are the parameters for " + methodName + ".",
			}
			usedFields := make(map[string]string)
			for _, param := range op.NonPathParameters {
				fieldName := engine.GoExported(param.Name)
				if previous, exists := usedFields[fieldName]; exists {
					return nil, fmt.Errorf(
						"clientgen: operation %q has parameters %q and %q that both map to field %s",
						op.ID, previous, param.Name, fieldName,
					)
				}
				usedFields[fieldName] = param.Name

				ptr := engine.OperationParameterPointer(op, param.Name)
				fieldType, err := g.tb.goTypeDir(param.Schema, paramsName+fieldName, ptr, engine.DirInput)
				if err != nil {
					return nil, err
				}
				if !param.Required {
					fieldType = optionalType(fieldType)
				}

				tag, err := structTag(param.In, param.Name)
				if err != nil {
					return nil, fmt.Errorf("clientgen: %s: %w", ptr, err)
				}
				params.Fields = append(params.Fields, fieldIR{
					Name: fieldName,
					Type: fieldType,
					Tag:  tag,
					Doc:  docWithExamples(param.Description, engine.ParameterExamples(param)...),
				})

				goParam := goParam{
					Name:          param.Name,
					Field:         "params." + fieldName,
					Type:          fieldType,
					Pointer:       strings.HasPrefix(fieldType, "*"),
					GuardNil:      !param.Required && !strings.HasPrefix(fieldType, "*") && isNilable(fieldType),
					Slice:         param.Kind == engine.ParameterArray,
					Kind:          param.Kind,
					Style:         param.Style,
					Explode:       param.Explode,
					AllowReserved: param.AllowReserved,
					AutoIdempotencyKey: param.In == "header" &&
						strings.EqualFold(param.Name, "Idempotency-Key") &&
						!param.Required,
				}
				switch param.In {
				case "query":
					queryParams = append(queryParams, goParam)
				case "header":
					headerParams = append(headerParams, goParam)
				case "cookie":
					cookieParams = append(cookieParams, goParam)
				}
			}
			g.params = append(g.params, params)
			args = append(args, goArg{Name: "params", Type: "*" + paramsName})
		}

		bodyArg := ""
		bodyRequired := false
		bodyPresence := "body != nil"
		bodyKind := engine.BodyJSON
		var formEncodings []engine.FormEncoding
		contentType := ""
		if op.RequestBody != nil {
			bodyKind = op.RequestBody.Kind
			var bodyType string
			switch bodyKind {
			case engine.BodyStream:
				bodyType = "io.Reader"
			case engine.BodyBinary:
				bodyType = "[]byte"
			default:
				if op.RequestBody.Schema != nil {
					ptr := engine.JSONPointer(
						"paths", op.Path, strings.ToLower(op.Method), "requestBody",
						"content", op.RequestBody.MediaType, "schema",
					)
					var err error
					bodyType, err = g.tb.goTypeDir(op.RequestBody.Schema, methodName+"Request", ptr, engine.DirInput)
					if err != nil {
						return nil, err
					}
					if bodyKind == engine.BodyJSON && !op.RequestBody.Required {
						nullable, err := g.tb.isNullableSchema(op.RequestBody.Schema, ptr, 0)
						if err != nil {
							return nil, err
						}
						if nullable {
							bodyType = "zhclient.Optional[" + bodyType + "]"
							bodyPresence = "body.IsSet()"
						}
					}
				} else {
					bodyType = "string"
				}
				if !strings.HasPrefix(bodyType, "zhclient.Optional[") && !isNilable(bodyType) {
					bodyType = "*" + bodyType
				}
			}
			args = append(args, goArg{Name: "body", Type: bodyType})
			bodyArg = "body"
			bodyRequired = op.RequestBody.Required
			formEncodings = op.RequestBody.FormEncodings
			if bodyKind != engine.BodyMultipart &&
				(bodyKind != engine.BodyJSON || op.RequestBody.MediaType != "application/json") {
				contentType = op.RequestBody.MediaType
			}
		}

		responseType := ""
		responseValue := ""
		accept := ""
		responseKind := engine.ResponseJSON
		var pageIter *goPagination
		var sseInfo *goSSE
		if op.NeedsResult {
			pointer := engine.JSONPointer("paths", op.Path, strings.ToLower(op.Method), "responses")
			resultName, err := g.buildResult(methodName, pointer, op.Successes)
			if err != nil {
				return nil, err
			}
			responseType = "*" + resultName
			responseValue = resultName
			accept = responseAccept(op.Successes)

			pageIter, err = g.buildPagination(op, resultName, queryParams)
			if err != nil {
				return nil, err
			}
			if pageIter != nil {
				pagesName := methodName + "Pages"
				if previous, exists := methodNames[pagesName]; exists {
					return nil, fmt.Errorf(
						"clientgen: operationId %q generates page iterator %s, which conflicts with operation %q",
						op.ID, pagesName, previous,
					)
				}
				methodNames[pagesName] = op.ID
			}
		} else if op.Success != nil && op.Success.HasContent {
			responseKind = op.Success.Kind
			switch responseKind {
			case engine.ResponseJSON:
				ptr := engine.JSONPointer(
					"paths", op.Path, strings.ToLower(op.Method), "responses",
					op.Success.Status, "content", op.Success.MediaType, "schema",
				)
				t, err := g.tb.goTypeDir(op.Success.Schema, methodName+"Response", ptr, engine.DirOutput)
				if err != nil {
					return nil, err
				}
				if !isNilable(t) {
					t = "*" + t
				}
				responseType = t
				responseValue = t
			case engine.ResponseText:
				responseType = "string"
				responseValue = "string"
			case engine.ResponseStream:
				responseType = "*zhclient.Stream"
				responseValue = "zhclient.Stream"
				ptr := engine.JSONPointer(
					"paths", op.Path, strings.ToLower(op.Method), "responses",
					op.Success.Status, "content", op.Success.MediaType, "schema",
				)
				if engine.MediaBase(op.Success.MediaType) == "text/event-stream" && op.Success.Schema != nil {
					eventType, err := g.tb.goTypeDir(
						op.Success.Schema,
						methodName+"Event",
						ptr,
						engine.DirOutput,
					)
					if err != nil {
						return nil, err
					}
					decode, err := g.sseDecodeFor(op.Success.Schema, ptr, eventType)
					if err != nil {
						return nil, err
					}
					sseInfo = &goSSE{EventType: eventType, Decode: decode}
					responseType = "*zhsse.Stream[" + eventType + "]"
					responseValue = "zhsse.Stream[" + eventType + "]"
				}
			}
			if op.Success.MediaType != "application/json" {
				accept = op.Success.MediaType
			}
		}

		var errorDecoder string
		if len(op.Failures) > 0 {
			pointer := engine.JSONPointer("paths", op.Path, strings.ToLower(op.Method), "responses")
			errorDecoder, err = g.buildFailure(methodName, pointer, op.Failures)
			if err != nil {
				return nil, err
			}
		}

		rawQuery := slices.ContainsFunc(queryParams, func(param goParam) bool {
			return param.AllowReserved
		})
		var methodSecurity [][]goSecurityScheme
		securitySet := op.Security != nil
		for _, requirement := range op.Security {
			names := make([]string, 0, len(requirement))
			for name := range requirement {
				names = append(names, name)
			}
			sort.Strings(names)
			schemes := make([]goSecurityScheme, 0, len(names))
			for _, name := range names {
				schemes = append(schemes, goSecurityScheme{
					Name:   name,
					Scopes: append([]string(nil), requirement[name]...),
				})
			}
			methodSecurity = append(methodSecurity, schemes)
		}
		methodDocumentation := methodDoc(op, methodName)
		if sseInfo != nil {
			methodDocumentation += "\n\nThe response is read as a typed Server-Sent Events stream. Use Events or Next and close the stream when done."
		}
		g.methods = append(g.methods, goMethod{
			Name:          methodName,
			Doc:           methodDocumentation,
			Args:          args,
			Response:      responseType,
			ResponseValue: responseValue,
			Method:        op.Method,
			PathExpr:      pathExpr,
			Query:         queryParams,
			Header:        headerParams,
			Cookies:       cookieParams,
			BodyArg:       bodyArg,
			BodyRequired:  bodyRequired,
			BodyPresence:  bodyPresence,
			BodyKind:      bodyKind,
			FormEncodings: formEncodings,
			ContentType:   contentType,
			Accept:        accept,
			RawQuery:      rawQuery,
			BaseURL:       operationBaseURL,
			Security:      methodSecurity,
			SecuritySet:   securitySet,
			ResponseKind:  responseKind,
			ErrorDecoder:  errorDecoder,
			Pagination:    pageIter,
			SSE:           sseInfo,
			AutoIdempotencyKey: slices.ContainsFunc(headerParams, func(param goParam) bool {
				return param.AutoIdempotencyKey
			}),
			AllowNotModified: slices.ContainsFunc(op.Successes, func(response *engine.Response) bool {
				return response.Status == "304"
			}),
		})
	}
	g.security = buildSecurityConstants(api, g.tb.names)

	return g, nil
}

func responseAccept(responses []*engine.Response) string {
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

func goPathExpression(path string, pathArgs map[string]string) (string, error) {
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
			parts = append(parts, strconv.Quote(rest[:open]))
		}
		name := rest[open+1 : closeIndex]
		arg, ok := pathArgs[name]
		if !ok {
			return "", fmt.Errorf("clientgen: path %q uses undocumented parameter %q", path, name)
		}
		parts = append(parts, "zhclient.PathParam("+arg+")")
		rest = rest[closeIndex+1:]
	}
	if rest != "" || len(parts) == 0 {
		parts = append(parts, strconv.Quote(rest))
	}

	return strings.Join(parts, " + "), nil
}

func methodDoc(op *engine.Operation, methodName string) string {
	doc := op.Summary
	if doc == "" {
		doc = methodName + " performs " + op.Method + " " + op.Path + "."
	}
	if op.Description != "" && op.Description != op.Summary {
		doc += "\n\n" + op.Description
	}
	doc += "\n\n" + op.Method + " " + op.Path
	if op.Deprecated {
		doc += "\n\nDeprecated: this operation is deprecated."
	}
	return doc
}

func renderDocFile(api *engine.API, opts Options, header string) string {
	title := commentLine(api.Info.Title)
	if title == "" {
		title = "the API"
	}

	var b strings.Builder
	b.WriteString(header)
	fmt.Fprintf(&b, "// Package %s provides a client for %s.\n", opts.Package, title)
	if api.Info.Description != "" {
		b.WriteString("//\n")
		writeComment(&b, api.Info.Description)
	}
	if version := commentLine(api.Info.Version); version != "" {
		b.WriteString("//\n")
		fmt.Fprintf(&b, "// API version: %s.\n", version)
	}
	b.WriteString("//\n")
	b.WriteString("// Configure authentication, cookie sessions, CSRF, and session refresh\n")
	b.WriteString("// with client runtime options passed to NewClient.\n")
	fmt.Fprintf(&b, "package %s\n", opts.Package)
	return b.String()
}

func clientImports(g *goBuilder) []string {
	imports := []string{`zhclient "go.zerohttp.dev/client/v2"`}
	if len(g.methods) > 0 {
		imports = append(imports, `"context"`, `"net/http"`)
	}
	for _, method := range g.methods {
		if len(method.Query) > 0 {
			imports = append(imports, `"net/url"`)
		}
		if method.BodyKind == engine.BodyStream {
			imports = append(imports, `"io"`)
		}
		if method.Pagination != nil {
			imports = append(imports, `"iter"`)
			imports = append(imports, typeImportPathsForString(method.Pagination.PageType)...)
		}
		if method.SSE != nil {
			imports = append(imports, `zhsse "go.zerohttp.dev/client/v2/sse"`)
			imports = append(imports, typeImportPathsForString(method.SSE.EventType)...)
		}
		for _, arg := range method.Args {
			imports = append(imports, typeImportPathsForString(arg.Type)...)
		}
		imports = append(imports, typeImportPathsForString(method.Response)...)
	}
	return uniqueStrings(imports)
}

func renderClientFile(api *engine.API, opts Options, g *goBuilder, header string) string {
	title := commentLine(api.Info.Title)
	if title == "" {
		title = "the API"
	}
	defaultBaseURL := engine.DefaultServerURL(api)

	var b strings.Builder
	b.WriteString(header)
	fmt.Fprintf(&b, "package %s\n\n", opts.Package)

	imports := clientImports(g)
	b.WriteString(importBlock(imports))

	if defaultBaseURL != "" {
		b.WriteString("// DefaultBaseURL is the first server URL from the OpenAPI document.\n")
		fmt.Fprintf(&b, "const DefaultBaseURL = %q\n\n", defaultBaseURL)
	}
	for _, constant := range g.security {
		writeComment(&b, constant.Doc)
		fmt.Fprintf(&b, "const %s = %q\n\n", constant.Name, constant.Value)
	}

	fmt.Fprintf(&b, "// Client is an HTTP client for %s. It embeds the client runtime.\n", title)
	b.WriteString("type Client struct {\n")
	b.WriteString("\t*zhclient.Client\n")
	b.WriteString("}\n\n")

	b.WriteString("// NewClient returns a Client configured with opts.\n")
	if defaultBaseURL != "" {
		b.WriteString("// DefaultBaseURL is applied first, so a WithBaseURL option overrides it.\n")
	} else {
		b.WriteString("// A client.WithBaseURL option is required.\n")
	}
	b.WriteString("func NewClient(opts ...zhclient.Option) (*Client, error) {\n")
	if defaultBaseURL != "" {
		b.WriteString("\topts = append([]zhclient.Option{zhclient.WithBaseURL(DefaultBaseURL)}, opts...)\n")
	}
	b.WriteString("\truntime, err := zhclient.New(opts...)\n")
	b.WriteString("\tif err != nil {\n")
	b.WriteString("\t\treturn nil, err\n")
	b.WriteString("\t}\n")
	b.WriteString("\treturn &Client{Client: runtime}, nil\n")
	b.WriteString("}\n")

	for _, method := range g.methods {
		b.WriteString("\n")
		writeComment(&b, method.Doc)
		fmt.Fprintf(&b, "func (c *Client) %s(", method.Name)
		for i, arg := range method.Args {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s %s", arg.Name, arg.Type)
		}
		b.WriteString(")")
		if method.Response != "" {
			fmt.Fprintf(&b, " (%s, error)", method.Response)
		} else {
			b.WriteString(" error")
		}
		b.WriteString(" {\n")

		fmt.Fprintf(&b, "\tpath := %s\n", method.PathExpr)
		if len(method.Query) > 0 {
			b.WriteString("\tvar query url.Values\n")
		}
		if method.RawQuery {
			b.WriteString("\tvar rawQuery string\n")
		}
		if len(method.Header) > 0 {
			b.WriteString("\tvar header http.Header\n")
		}
		if method.AutoIdempotencyKey {
			b.WriteString("\theader = make(http.Header)\n")
			b.WriteString("\theader.Set(\"Idempotency-Key\", zhclient.NewIdempotencyKey())\n")
		}
		if len(method.Cookies) > 0 {
			b.WriteString("\tvar cookies []*http.Cookie\n")
		}
		if len(method.Query)+len(method.Header)+len(method.Cookies) > 0 {
			returnOnError := methodErrorReturn(method)
			b.WriteString("\tif params != nil {\n")
			if len(method.Query) > 0 {
				b.WriteString("\t\tquery = make(url.Values)\n")
			}
			if len(method.Header) > 0 && !method.AutoIdempotencyKey {
				b.WriteString("\t\tif header == nil {\n\t\t\theader = make(http.Header)\n\t\t}\n")
			}
			for _, param := range method.Query {
				writeQueryParam(&b, param, returnOnError)
			}
			for _, param := range method.Header {
				writeHeaderParam(&b, param, returnOnError)
			}
			for _, param := range method.Cookies {
				writeCookieParam(&b, param)
			}
			b.WriteString("\t}\n")
		}

		b.WriteString("\treq := zhclient.Request{\n")
		fmt.Fprintf(&b, "\t\tMethod: %s,\n", httpMethodConstant(method.Method))
		b.WriteString("\t\tPath:   path,\n")
		if len(method.Query) > 0 {
			b.WriteString("\t\tQuery:  query,\n")
		}
		if method.RawQuery {
			b.WriteString("\t\tRawQuery: rawQuery,\n")
		}
		if method.BaseURL != "" {
			fmt.Fprintf(&b, "\t\tBaseURL: %q,\n", method.BaseURL)
		}
		if len(method.Header) > 0 {
			b.WriteString("\t\tHeader: header,\n")
		}
		if len(method.Cookies) > 0 {
			b.WriteString("\t\tCookies: cookies,\n")
		}
		if method.ContentType != "" &&
			(method.BodyArg == "" || method.BodyRequired) {
			fmt.Fprintf(&b, "\t\tContentType: %q,\n", method.ContentType)
		}
		if method.Accept != "" {
			fmt.Fprintf(&b, "\t\tAccept: %q,\n", method.Accept)
		}
		b.WriteString("\t}\n")
		if method.ContentType != "" && method.BodyArg != "" && !method.BodyRequired {
			fmt.Fprintf(&b, "\tif %s {\n", method.BodyPresence)
			fmt.Fprintf(&b, "\t\treq.ContentType = %q\n", method.ContentType)
			b.WriteString("\t}\n")
		}
		if method.ErrorDecoder != "" {
			fmt.Fprintf(&b, "\treq.ErrorDecoder = &%s{}\n", method.ErrorDecoder)
		}
		if method.AllowNotModified {
			b.WriteString("\treq.AllowNotModified = true\n")
		}
		writeRequestBody(&b, method)
		writeSecurity(&b, method)

		switch method.ResponseKind {
		case engine.ResponseStream:
			if method.SSE == nil {
				b.WriteString("\treturn c.Client.DoStream(ctx, req)\n")
				break
			}
			b.WriteString("\tstream, err := c.Client.DoStream(ctx, req)\n")
			b.WriteString("\tif err != nil {\n\t\treturn nil, err\n\t}\n")
			b.WriteString("\treconnect := func(ctx context.Context, lastEventID string) (*zhclient.Stream, error) {\n")
			b.WriteString("\t\tnext := req\n")
			b.WriteString("\t\tif req.Header != nil {\n\t\t\tnext.Header = req.Header.Clone()\n")
			b.WriteString("\t\t} else {\n\t\t\tnext.Header = make(http.Header)\n\t\t}\n")
			b.WriteString("\t\tif lastEventID != \"\" {\n")
			b.WriteString("\t\t\tnext.Header.Set(zhsse.LastEventIDHeader, lastEventID)\n")
			b.WriteString("\t\t}\n")
			b.WriteString("\t\treturn c.Client.DoStream(ctx, next)\n\t}\n")
			fmt.Fprintf(
				&b,
				"\treturn zhsse.NewStream(ctx, stream, zhsse.StreamConfig[%s]{Decode: %s, Reconnect: reconnect}), nil\n",
				method.SSE.EventType, method.SSE.Decode,
			)
		case engine.ResponseText:
			b.WriteString("\treturn c.Client.DoText(ctx, req)\n")
		default:
			if method.Response != "" {
				fmt.Fprintf(&b, "\tvar out %s\n", method.ResponseValue)
				b.WriteString("\tif err := c.Client.Do(ctx, req, &out); err != nil {\n")
				b.WriteString("\t\treturn nil, err\n")
				b.WriteString("\t}\n")
				switch {
				case strings.HasPrefix(method.ResponseValue, "*"):
					b.WriteString("\treturn out, nil\n")
				case strings.HasPrefix(method.Response, "*"):
					b.WriteString("\treturn &out, nil\n")
				default:
					b.WriteString("\treturn out, nil\n")
				}
			} else {
				b.WriteString("\treturn c.Client.Do(ctx, req, nil)\n")
			}
		}
		b.WriteString("}\n")
	}

	writePaginationMethods(&b, g.methods)

	return b.String()
}

func methodErrorReturn(method goMethod) string {
	if method.Response == "" {
		return "return err"
	}
	if method.ResponseKind == engine.ResponseText {
		return `return "", err`
	}
	return "return nil, err"
}

func formEncodingArgs(encodings []engine.FormEncoding) string {
	if len(encodings) == 0 {
		return ""
	}
	var args strings.Builder
	for _, encoding := range encodings {
		args.WriteString(", zhclient.FormEncoding{Name: ")
		args.WriteString(strconv.Quote(encoding.Name))
		args.WriteString(", Separator: ")
		args.WriteString(strconv.Quote(encoding.Separator))
		if encoding.ContentType != "" {
			args.WriteString(", ContentType: ")
			args.WriteString(strconv.Quote(encoding.ContentType))
		}
		if encoding.Base64 {
			args.WriteString(", Base64: true")
		}
		args.WriteString("}")
	}
	return args.String()
}

func writeRequestBody(b *strings.Builder, method goMethod) {
	if method.BodyArg == "" {
		return
	}
	errReturn := methodErrorReturn(method)
	switch method.BodyKind {
	case engine.BodyStream:
		if method.BodyRequired {
			b.WriteString("\treq.BodyReader = body\n")
		} else {
			b.WriteString("\tif body != nil {\n\t\treq.BodyReader = body\n\t}\n")
		}
	case engine.BodyBinary:
		b.WriteString("\treq.Body = body\n")
	case engine.BodyText:
		if method.BodyRequired {
			b.WriteString("\treq.Body = []byte(zhclient.Value(body))\n")
		} else {
			b.WriteString("\tif body != nil {\n\t\treq.Body = []byte(zhclient.Value(body))\n\t}\n")
		}
	case engine.BodyForm:
		if method.BodyRequired {
			b.WriteString("\tdata, err := zhclient.FormBody(body" + formEncodingArgs(method.FormEncodings) + ")\n")
			b.WriteString("\tif err != nil {\n\t\t" + errReturn + "\n\t}\n")
			b.WriteString("\treq.Body = data\n")
		} else {
			b.WriteString("\tif body != nil {\n")
			b.WriteString("\t\tdata, err := zhclient.FormBody(body" + formEncodingArgs(method.FormEncodings) + ")\n")
			b.WriteString("\t\tif err != nil {\n\t\t\t" + errReturn + "\n\t\t}\n")
			b.WriteString("\t\treq.Body = data\n\t}\n")
		}
	case engine.BodyMultipart:
		if method.BodyRequired {
			b.WriteString("\tdata, contentType, err := zhclient.MultipartBody(body" + formEncodingArgs(method.FormEncodings) + ")\n")
			b.WriteString("\tif err != nil {\n\t\t" + errReturn + "\n\t}\n")
			b.WriteString("\treq.Body = data\n\treq.ContentType = contentType\n")
		} else {
			b.WriteString("\tif body != nil {\n")
			b.WriteString("\t\tdata, contentType, err := zhclient.MultipartBody(body" + formEncodingArgs(method.FormEncodings) + ")\n")
			b.WriteString("\t\tif err != nil {\n\t\t\t" + errReturn + "\n\t\t}\n")
			b.WriteString("\t\treq.Body = data\n\t\treq.ContentType = contentType\n\t}\n")
		}
	default:
		if method.BodyRequired {
			b.WriteString("\treq.JSON = body\n")
		} else {
			fmt.Fprintf(b, "\tif %s {\n\t\treq.JSON = body\n\t}\n", method.BodyPresence)
		}
	}
}

func writeSecurity(b *strings.Builder, method goMethod) {
	if !method.SecuritySet {
		return
	}
	b.WriteString("\treq.Security = [][]zhclient.SecurityScheme{\n")
	for _, requirement := range method.Security {
		b.WriteString("\t\t{\n")
		for _, scheme := range requirement {
			if len(scheme.Scopes) == 0 {
				fmt.Fprintf(b, "\t\t\t{Name: %q},\n", scheme.Name)
				continue
			}
			fmt.Fprintf(b, "\t\t\t{Name: %q, Scopes: []string{", scheme.Name)
			for i, scope := range scheme.Scopes {
				if i > 0 {
					b.WriteString(", ")
				}
				b.WriteString(strconv.Quote(scope))
			}
			b.WriteString("}},\n")
		}
		b.WriteString("\t\t},\n")
	}
	b.WriteString("\t}\n")
}

func writeQueryParam(b *strings.Builder, param goParam, returnOnError string) {
	switch param.Kind {
	case engine.ParameterArray:
		writeQueryArray(b, param)
	case engine.ParameterObject:
		writeQueryObject(b, param, returnOnError)
	default:
		writeQueryScalar(b, param)
	}
}

func writeQueryScalar(b *strings.Builder, param goParam) {
	write := func(indent, value string) {
		if param.AllowReserved {
			fmt.Fprintf(
				b,
				"%srawQuery += %q + zhclient.QueryValueReserved(%s)\n",
				indent, "&"+param.Name+"=", value,
			)
			return
		}
		fmt.Fprintf(b, "%squery.Set(%q, zhclient.Value(%s))\n", indent, param.Name, value)
	}
	if param.Pointer {
		fmt.Fprintf(b, "\t\tif %s != nil {\n", param.Field)
		write("\t\t\t", "*"+param.Field)
		b.WriteString("\t\t}\n")
		return
	}
	if param.GuardNil {
		fmt.Fprintf(b, "\t\tif %s != nil {\n", param.Field)
		write("\t\t\t", param.Field)
		b.WriteString("\t\t}\n")
		return
	}
	write("\t\t", param.Field)
}

func writeQueryArray(b *strings.Builder, param goParam) {
	value := param.Field
	guard := "\t\tif %s != nil {\n"
	if param.Pointer {
		value = "*" + param.Field
	}
	if param.Style == "form" && param.Explode {
		writeSliceLoop(b, param, func(indent, item string) {
			fmt.Fprintf(b, "%squery.Add(%q, zhclient.Value(%s))\n", indent, param.Name, item)
		})
		return
	}

	fmt.Fprintf(b, guard, param.Field)
	var expression string
	switch param.Style {
	case "spaceDelimited":
		expression = fmt.Sprintf("zhclient.JoinValuesSep(%s, \" \")", value)
	case "pipeDelimited":
		expression = fmt.Sprintf("zhclient.JoinValuesSep(%s, \"|\")", value)
	default:
		expression = fmt.Sprintf("zhclient.JoinValues(%s)", value)
	}
	fmt.Fprintf(b, "\t\t\tquery.Set(%q, %s)\n", param.Name, expression)
	b.WriteString("\t\t}\n")
}

func writeQueryObject(b *strings.Builder, param goParam, returnOnError string) {
	value := param.Field
	indent := "\t\t"
	if param.Pointer {
		value = "*" + param.Field
		indent = "\t\t\t"
		fmt.Fprintf(b, "\t\tif %s != nil {\n", param.Field)
	}
	closeGuard := func() {
		if param.Pointer {
			b.WriteString("\t\t}\n")
		}
	}

	if param.Style == "form" && !param.Explode {
		local := "value" + strings.TrimPrefix(param.Field, "params.")
		fmt.Fprintf(b, "%s%s, err := zhclient.JoinObject(%s, false, \",\")\n", indent, local, value)
		fmt.Fprintf(b, "%sif err != nil {\n%s\t%s\n%s}\n", indent, indent, returnOnError, indent)
		fmt.Fprintf(b, "%squery.Set(%q, %s)\n", indent, param.Name, local)
		closeGuard()
		return
	}

	local := "values" + strings.TrimPrefix(param.Field, "params.")
	if param.Style == "deepObject" {
		fmt.Fprintf(b, "%s%s, err := zhclient.DeepObject(%q, %s)\n", indent, local, param.Name, value)
	} else {
		fmt.Fprintf(b, "%s%s, err := zhclient.ObjectValues(%s)\n", indent, local, value)
	}
	fmt.Fprintf(b, "%sif err != nil {\n%s\t%s\n%s}\n", indent, indent, returnOnError, indent)
	fmt.Fprintf(b, "%sfor name, items := range %s {\n", indent, local)
	fmt.Fprintf(b, "%s\tfor _, item := range items {\n", indent)
	fmt.Fprintf(b, "%s\t\tquery.Add(name, item)\n", indent)
	fmt.Fprintf(b, "%s\t}\n%s}\n", indent, indent)
	closeGuard()
}

func writeHeaderParam(b *strings.Builder, param goParam, returnOnError string) {
	if param.Slice {
		if param.Pointer {
			fmt.Fprintf(b, "\t\tif %s != nil {\n", param.Field)
			fmt.Fprintf(b, "\t\t\theader.Set(%q, zhclient.JoinValues(*%s))\n", param.Name, param.Field)
			b.WriteString("\t\t}\n")
			return
		}
		fmt.Fprintf(b, "\t\tif %s != nil {\n", param.Field)
		fmt.Fprintf(b, "\t\t\theader.Set(%q, zhclient.JoinValues(%s))\n", param.Name, param.Field)
		b.WriteString("\t\t}\n")
		return
	}
	if param.Kind == engine.ParameterObject {
		value := param.Field
		if param.Pointer {
			value = "*" + param.Field
			fmt.Fprintf(b, "\t\tif %s != nil {\n", param.Field)
		}
		indent := "\t\t"
		if param.Pointer {
			indent = "\t\t\t"
		}
		local := "value" + strings.TrimPrefix(param.Field, "params.")
		fmt.Fprintf(
			b,
			"%s%s, err := zhclient.JoinObject(%s, %v, \",\")\n",
			indent, local, value, param.Explode,
		)
		fmt.Fprintf(b, "%sif err != nil {\n%s\t%s\n%s}\n", indent, indent, returnOnError, indent)
		fmt.Fprintf(b, "%sheader.Set(%q, %s)\n", indent, param.Name, local)
		if param.Pointer {
			b.WriteString("\t\t}\n")
		}
		return
	}
	if param.Pointer {
		fmt.Fprintf(b, "\t\tif %s != nil {\n", param.Field)
		fmt.Fprintf(b, "\t\t\theader.Set(%q, zhclient.Value(*%s))\n", param.Name, param.Field)
		b.WriteString("\t\t}\n")
		return
	}
	if param.GuardNil {
		fmt.Fprintf(b, "\t\tif %s != nil {\n", param.Field)
		fmt.Fprintf(b, "\t\t\theader.Set(%q, zhclient.Value(%s))\n", param.Name, param.Field)
		b.WriteString("\t\t}\n")
		return
	}
	fmt.Fprintf(b, "\t\theader.Set(%q, zhclient.Value(%s))\n", param.Name, param.Field)
}

func writeCookieParam(b *strings.Builder, param goParam) {
	if param.Slice {
		if !param.Explode {
			value := param.Field
			fmt.Fprintf(b, "\t\tif %s != nil {\n", param.Field)
			if param.Pointer {
				value = "*" + param.Field
			}
			fmt.Fprintf(
				b,
				"\t\t\tcookies = append(cookies, &http.Cookie{Name: %q, Value: zhclient.JoinValues(%s)})\n",
				param.Name, value,
			)
			b.WriteString("\t\t}\n")
			return
		}
		writeSliceLoop(b, param, func(indent, value string) {
			fmt.Fprintf(
				b,
				"%scookies = append(cookies, &http.Cookie{Name: %q, Value: zhclient.Value(%s)})\n",
				indent, param.Name, value,
			)
		})
		return
	}
	if param.Pointer {
		fmt.Fprintf(b, "\t\tif %s != nil {\n", param.Field)
		fmt.Fprintf(
			b,
			"\t\t\tcookies = append(cookies, &http.Cookie{Name: %q, Value: zhclient.Value(*%s)})\n",
			param.Name, param.Field,
		)
		b.WriteString("\t\t}\n")
		return
	}
	if param.GuardNil {
		fmt.Fprintf(b, "\t\tif %s != nil {\n", param.Field)
		fmt.Fprintf(
			b,
			"\t\t\tcookies = append(cookies, &http.Cookie{Name: %q, Value: zhclient.Value(%s)})\n",
			param.Name, param.Field,
		)
		b.WriteString("\t\t}\n")
		return
	}
	fmt.Fprintf(
		b,
		"\t\tcookies = append(cookies, &http.Cookie{Name: %q, Value: zhclient.Value(%s)})\n",
		param.Name, param.Field,
	)
}

func writeSliceLoop(b *strings.Builder, param goParam, body func(indent, value string)) {
	if param.Pointer {
		fmt.Fprintf(b, "\t\tif %s != nil {\n", param.Field)
		fmt.Fprintf(b, "\t\t\tfor _, value := range *%s {\n", param.Field)
		body("\t\t\t\t", "value")
		b.WriteString("\t\t\t}\n")
		b.WriteString("\t\t}\n")
		return
	}
	fmt.Fprintf(b, "\t\tfor _, value := range %s {\n", param.Field)
	body("\t\t\t", "value")
	b.WriteString("\t\t}\n")
}

func renderModelsFile(opts Options, g *goBuilder, header string) string {
	names := make([]string, 0, len(g.tb.types))
	for name := range g.tb.types {
		names = append(names, name)
	}
	sort.Strings(names)

	var imports []string
	for _, name := range names {
		def := g.tb.types[name]
		imports = append(imports, typeImportPaths(def)...)
		if needsCustomJSON(def) {
			imports = append(imports, `"encoding/json"`)
		}
		if def.AdditionalField != "" {
			imports = append(imports, `"fmt"`, `"strings"`)
		}
		if def.Kind == typeResult {
			imports = append(imports, resultImportPaths(def)...)
		}
		if def.Kind == typeFailure {
			imports = append(imports, failureImportPaths(def)...)
		}
	}
	imports = uniqueStrings(imports)

	var b strings.Builder
	b.WriteString(header)
	fmt.Fprintf(&b, "package %s\n\n", opts.Package)
	b.WriteString(importBlock(imports))

	for i, name := range names {
		if i > 0 {
			b.WriteString("\n")
		}
		def := g.tb.types[name]
		if def.Doc != "" {
			writeComment(&b, def.Doc)
		} else {
			fmt.Fprintf(&b, "// %s is generated from the OpenAPI document.\n", def.Name)
		}

		switch def.Kind {
		case typeAlias:
			fmt.Fprintf(&b, "type %s = %s\n", def.Name, def.Underlying)
		case typeDefined:
			fmt.Fprintf(&b, "type %s %s\n", def.Name, def.Underlying)
		case typeStruct:
			fmt.Fprintf(&b, "type %s struct {\n", def.Name)
			for _, field := range def.Fields {
				if field.Doc != "" {
					writeComment(&b, field.Doc)
				}
				fmt.Fprintf(&b, "\t%s %s %s\n", field.Name, field.Type, field.Tag)
			}
			b.WriteString("}\n")
		case typeUnion:
			writeUnion(&b, def)
		case typeResult:
			writeResult(&b, def)
		case typeFailure:
			writeFailure(&b, def)
		}

		if len(def.Enum) > 0 {
			b.WriteString("\nconst (\n")
			for _, value := range def.Enum {
				fmt.Fprintf(&b, "\t%s %s = %s\n", value.Name, def.Name, value.Literal)
			}
			b.WriteString(")\n")
		}

		if needsCustomJSON(def) {
			writeCustomJSON(&b, def)
		}
	}

	return b.String()
}

func hasOptionalFields(def *typeIR) bool {
	for _, field := range def.Fields {
		if field.Optional {
			return true
		}
	}
	return false
}

func needsCustomJSON(def *typeIR) bool {
	return hasOptionalFields(def) || def.AdditionalField != ""
}

// writeUnion emits a typed discriminated union or a raw union wrapper.
func writeUnion(b *strings.Builder, def *typeIR) {
	union := def.Union
	if union == nil {
		return
	}
	if union.Raw {
		fmt.Fprintf(b, "type %s struct {\n\tValue json.RawMessage\n}\n", def.Name)
		b.WriteString("\n")
		fmt.Fprintf(b, "func (u %s) MarshalJSON() ([]byte, error) {\n", def.Name)
		b.WriteString("\tif len(u.Value) == 0 {\n\t\treturn []byte(\"null\"), nil\n\t}\n")
		b.WriteString("\treturn u.Value, nil\n}\n")
		b.WriteString("\n")
		fmt.Fprintf(b, "func (u *%s) UnmarshalJSON(data []byte) error {\n", def.Name)
		b.WriteString("\tu.Value = append(u.Value[:0], data...)\n\treturn nil\n}\n")
		return
	}

	fmt.Fprintf(b, "type %s struct {\n\tValue %s\n}\n", def.Name, union.Interface)
	fmt.Fprintf(b, "\ntype %s interface {\n\t%s()\n}\n", union.Interface, union.Marker)
	for _, variant := range union.Variants {
		fmt.Fprintf(b, "\nfunc (%s) %s() {}\n", variant.Type, union.Marker)
	}

	b.WriteString("\n")
	fmt.Fprintf(b, "func (u %s) MarshalJSON() ([]byte, error) {\n", def.Name)
	b.WriteString("\tif u.Value == nil {\n\t\treturn []byte(\"null\"), nil\n\t}\n")
	b.WriteString("\tvar discriminator string\n")
	b.WriteString("\tswitch u.Value.(type) {\n")
	for _, variant := range union.Variants {
		fmt.Fprintf(
			b,
			"\tcase %s, *%s:\n\t\tdiscriminator = %q\n",
			variant.Type,
			variant.Type,
			variant.Value,
		)
	}
	b.WriteString("\tdefault:\n")
	fmt.Fprintf(b, "\t\treturn nil, fmt.Errorf(\"%s: unsupported variant %%T\", u.Value)\n", def.Name)
	b.WriteString("\t}\n")
	b.WriteString("\tdata, err := json.Marshal(u.Value)\n")
	b.WriteString("\tif err != nil {\n\t\treturn nil, err\n\t}\n")
	b.WriteString("\tif bytes.Equal(bytes.TrimSpace(data), []byte(\"null\")) {\n\t\treturn data, nil\n\t}\n")
	b.WriteString("\tmembers := make(map[string]json.RawMessage)\n")
	b.WriteString("\tif err := json.Unmarshal(data, &members); err != nil {\n\t\treturn nil, err\n\t}\n")
	fmt.Fprintf(b, "\tif current, ok := members[%q]; ok {\n", union.Discriminator)
	b.WriteString("\t\tvar value string\n")
	b.WriteString("\t\tif err := json.Unmarshal(current, &value); err == nil && value != \"\" && value != discriminator {\n")
	fmt.Fprintf(
		b,
		"\t\t\treturn nil, fmt.Errorf(\"%s: discriminator %%q does not match variant %%q\", value, discriminator)\n",
		def.Name,
	)
	b.WriteString("\t\t}\n\t}\n")
	b.WriteString("\tencoded, err := json.Marshal(discriminator)\n")
	b.WriteString("\tif err != nil {\n\t\treturn nil, err\n\t}\n")
	fmt.Fprintf(b, "\tmembers[%q] = encoded\n", union.Discriminator)
	b.WriteString("\treturn json.Marshal(members)\n}\n")
	b.WriteString("\n")
	fmt.Fprintf(b, "func (u *%s) UnmarshalJSON(data []byte) error {\n", def.Name)
	b.WriteString("\tif bytes.Equal(bytes.TrimSpace(data), []byte(\"null\")) {\n")
	b.WriteString("\t\tu.Value = nil\n\t\treturn nil\n\t}\n")
	b.WriteString("\tvar envelope struct {\n")
	fmt.Fprintf(b, "\t\tDiscriminator string %s\n", union.DiscriminatorTag)
	b.WriteString("\t}\n")
	b.WriteString("\tif err := json.Unmarshal(data, &envelope); err != nil {\n\t\treturn err\n\t}\n")
	b.WriteString("\tswitch envelope.Discriminator {\n")
	for _, variant := range union.Variants {
		fmt.Fprintf(b, "\tcase %q:\n", variant.Value)
		fmt.Fprintf(b, "\t\tvar value %s\n", variant.Type)
		b.WriteString("\t\tif err := json.Unmarshal(data, &value); err != nil {\n\t\t\treturn err\n\t\t}\n")
		b.WriteString("\t\tu.Value = value\n")
	}
	b.WriteString("\tdefault:\n")
	fmt.Fprintf(
		b,
		"\t\treturn fmt.Errorf(%s, envelope.Discriminator)\n",
		strconv.Quote("unknown "+union.Discriminator+" %q"),
	)
	b.WriteString("\t}\n\treturn nil\n}\n")
}

// writeCustomJSON emits the marshal and unmarshal methods needed to omit
// absent optionals and to preserve members captured by additionalProperties.
func writeCustomJSON(b *strings.Builder, def *typeIR) {
	b.WriteString("\n")
	fmt.Fprintf(b, "func (m %s) MarshalJSON() ([]byte, error) {\n", def.Name)
	fmt.Fprintf(b, "\ttype plain %s\n", def.Name)
	b.WriteString("\tdata, err := json.Marshal(plain(m))\n")
	b.WriteString("\tif err != nil {\n\t\treturn nil, err\n\t}\n")
	b.WriteString("\tvar members map[string]json.RawMessage\n")
	b.WriteString("\tif err := json.Unmarshal(data, &members); err != nil {\n\t\treturn nil, err\n\t}\n")
	for _, field := range def.Fields {
		if !field.Optional {
			continue
		}
		fmt.Fprintf(b, "\tif !m.%s.IsSet() {\n\t\tdelete(members, %q)\n\t}\n", field.Name, field.JSONName)
	}
	if def.AdditionalField != "" {
		fmt.Fprintf(b, "\tfor name, value := range m.%s {\n", def.AdditionalField)
		b.WriteString("\t\tif _, exists := members[name]; exists {\n")
		b.WriteString("\t\t\treturn nil, fmt.Errorf(\"additional property %q conflicts with a known field\", name)\n")
		b.WriteString("\t\t}\n")
		b.WriteString("\t\traw, err := json.Marshal(value)\n")
		b.WriteString("\t\tif err != nil {\n\t\t\treturn nil, err\n\t\t}\n")
		b.WriteString("\t\tmembers[name] = raw\n")
		b.WriteString("\t}\n")
	}
	b.WriteString("\treturn json.Marshal(members)\n}\n")

	if def.AdditionalField == "" {
		return
	}

	b.WriteString("\n")
	fmt.Fprintf(b, "func (m *%s) UnmarshalJSON(data []byte) error {\n", def.Name)
	fmt.Fprintf(b, "\ttype plain %s\n", def.Name)
	b.WriteString("\tvar decoded plain\n")
	b.WriteString("\tif err := json.Unmarshal(data, &decoded); err != nil {\n\t\treturn err\n\t}\n")
	b.WriteString("\tvar members map[string]json.RawMessage\n")
	b.WriteString("\tif err := json.Unmarshal(data, &members); err != nil {\n\t\treturn err\n\t}\n")

	var known []string
	for _, field := range def.Fields {
		if field.JSONName != "" {
			known = append(known, field.JSONName)
		}
	}
	if len(known) > 0 {
		b.WriteString("\tfor name := range members {\n")
		b.WriteString("\t\tswitch {\n")
		for _, name := range known {
			fmt.Fprintf(b, "\t\tcase strings.EqualFold(name, %q):\n\t\t\tdelete(members, name)\n", name)
		}
		b.WriteString("\t\t}\n")
		b.WriteString("\t}\n")
	}

	fmt.Fprintf(
		b,
		"\tif len(members) > 0 {\n\t\tdecoded.%s = make(map[string]%s, len(members))\n",
		def.AdditionalField,
		def.AdditionalType,
	)
	b.WriteString("\t\tfor name, raw := range members {\n")
	fmt.Fprintf(b, "\t\t\tvar value %s\n", def.AdditionalType)
	b.WriteString("\t\t\tif err := json.Unmarshal(raw, &value); err != nil {\n")
	b.WriteString("\t\t\t\treturn fmt.Errorf(\"additional property %q: %w\", name, err)\n")
	b.WriteString("\t\t\t}\n")
	fmt.Fprintf(b, "\t\t\tdecoded.%s[name] = value\n", def.AdditionalField)
	b.WriteString("\t\t}\n\t}\n")
	fmt.Fprintf(b, "\t*m = %s(decoded)\n", def.Name)
	b.WriteString("\treturn nil\n}\n")
}

func renderParamsFile(opts Options, g *goBuilder, header string) string {
	var imports []string
	for _, params := range g.params {
		for _, field := range params.Fields {
			imports = append(imports, typeImportPathsForString(field.Type)...)
		}
	}
	imports = uniqueStrings(imports)

	var b strings.Builder
	b.WriteString(header)
	fmt.Fprintf(&b, "package %s\n\n", opts.Package)
	b.WriteString(importBlock(imports))

	for i, params := range g.params {
		if i > 0 {
			b.WriteString("\n")
		}
		writeComment(&b, params.Doc)
		fmt.Fprintf(&b, "type %s struct {\n", params.Name)
		for _, field := range params.Fields {
			if field.Doc != "" {
				writeComment(&b, field.Doc)
			}
			fmt.Fprintf(&b, "\t%s %s %s\n", field.Name, field.Type, field.Tag)
		}
		b.WriteString("}\n")
	}

	return b.String()
}

func httpMethodConstant(method string) string {
	switch method {
	case "GET":
		return "http.MethodGet"
	case "HEAD":
		return "http.MethodHead"
	case "POST":
		return "http.MethodPost"
	case "PUT":
		return "http.MethodPut"
	case "PATCH":
		return "http.MethodPatch"
	case "DELETE":
		return "http.MethodDelete"
	case "CONNECT":
		return "http.MethodConnect"
	case "OPTIONS":
		return "http.MethodOptions"
	case "TRACE":
		return "http.MethodTrace"
	default:
		return strconv.Quote(method)
	}
}

func typeImportPaths(def *typeIR) []string {
	paths := typeImportPathsForString(def.Underlying)
	for _, field := range def.Fields {
		paths = append(paths, typeImportPathsForString(field.Type)...)
	}
	if def.Union != nil {
		paths = append(paths, `"encoding/json"`)
		if !def.Union.Raw {
			paths = append(paths, `"bytes"`, `"fmt"`)
		}
	}
	return paths
}

func typeImportPathsForString(goType string) []string {
	var paths []string
	if strings.Contains(goType, "json.") {
		paths = append(paths, `"encoding/json"`)
	}
	if strings.Contains(goType, "time.") {
		paths = append(paths, `"time"`)
	}
	if strings.Contains(goType, "zhclient.Optional") {
		paths = append(paths, `zhclient "go.zerohttp.dev/client/v2"`)
	}
	return paths
}

func uniqueStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	sort.Strings(in)
	return slices.Compact(in)
}

func importBlock(imports []string) string {
	if len(imports) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("import (\n")
	for _, path := range imports {
		b.WriteString("\t")
		b.WriteString(path)
		b.WriteString("\n")
	}
	b.WriteString(")\n\n")
	return b.String()
}

// commentLine renders text as one safe comment line. It collapses all
// whitespace and control characters so spec metadata cannot inject directives
// or additional source lines.
func commentLine(text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, text)
	return strings.Join(strings.Fields(text), " ")
}

// docWithExamples appends example values to generated documentation.
func docWithExamples(doc string, examples ...any) string {
	parts := make([]string, 0, len(examples)+1)
	if doc = strings.TrimSpace(doc); doc != "" {
		parts = append(parts, doc)
	}
	for _, example := range examples {
		if text, ok := engine.ExampleJSON(example); ok {
			parts = append(parts, "Example: "+text)
		}
	}
	return strings.Join(parts, "\n\n")
}

func writeComment(b *strings.Builder, text string) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return ' '
		default:
			return r
		}
	}, text)

	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimRight(line, " \t")
		if line == "" {
			b.WriteString("//\n")
			continue
		}
		b.WriteString("// ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
}
