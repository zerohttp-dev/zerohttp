package golang

import (
	"fmt"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

// goPagination describes the generated page iterator for one operation.
type goPagination struct {
	// ResultStatus is the result field holding the current page.
	ResultStatus string
	// PageType is the Go type of one page.
	PageType string
	// PageField is the params field name for the page query parameter.
	PageField string
	// PageGoType is the params field type for the page query parameter.
	PageGoType string
}

// HasPaginationHeaders reports whether headers declares the core pagination
// response headers. Header names are matched case-insensitively.
func HasPaginationHeaders(headers map[string]*openapi.Header) bool {
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	return engine.HasPaginationHeaderNames(names)
}

// buildPagination returns iterator metadata for a paginated list operation.
// It returns nil when the operation does not have exactly one body-bearing
// success, that success is not a JSON array, or the page query parameter is
// not an integer. Bodyless successes such as 304 Not Modified are allowed. The
// result type still exposes pagination metadata whenever the headers are
// declared.
func (g *goBuilder) buildPagination(
	op *engine.Operation,
	resultName string,
	queryParams []goParam,
) (*goPagination, error) {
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
	if !HasPaginationHeaders(response.Headers) {
		return nil, nil
	}

	ptr := engine.JSONPointer("paths", op.Path, strings.ToLower(op.Method), "responses", response.Status, "content", response.MediaType, "schema")
	array, err := g.tb.isArraySchema(response.Schema, ptr)
	if err != nil {
		return nil, err
	}
	if !array {
		return nil, nil
	}

	def := g.tb.types[resultName]
	if def == nil || def.Result == nil {
		return nil, nil
	}
	var status *resultStatusIR
	for i := range def.Result.Statuses {
		if def.Result.Statuses[i].Kind == engine.ResponseJSON && def.Result.Statuses[i].Type != "" {
			status = &def.Result.Statuses[i]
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
	integer, err := g.tb.isIntegerSchema(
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
	pageType := ""
	for _, param := range queryParams {
		if param.Name == "page" {
			pageField = strings.TrimPrefix(param.Field, "params.")
			pageType = param.Type
			break
		}
	}
	if pageField == "" || pageType == "" {
		return nil, nil
	}

	return &goPagination{
		ResultStatus: status.Field,
		PageType:     status.Type,
		PageField:    pageField,
		PageGoType:   pageType,
	}, nil
}

// writePaginationMethods emits one page iterator method per paginated list
// operation.
func writePaginationMethods(b *strings.Builder, methods []goMethod) {
	for _, method := range methods {
		page := method.Pagination
		if page == nil {
			continue
		}
		signature := make([]string, 0, len(method.Args))
		callArgs := make([]string, 0, len(method.Args))
		for _, arg := range method.Args {
			signature = append(signature, arg.Name+" "+arg.Type)
			if arg.Name == "params" {
				callArgs = append(callArgs, "next")
				continue
			}
			callArgs = append(callArgs, arg.Name)
		}
		b.WriteString("\n")
		fmt.Fprintf(b, "// %sPages iterates over the pages returned by %s.\n", method.Name, method.Name)
		b.WriteString("//\n")
		b.WriteString("// It starts with params and requests the next page while the response reports\n")
		b.WriteString("// one. Path and body arguments are sent with every request. The caller's\n")
		b.WriteString("// params are not modified. Request and response errors are yielded as they\n")
		b.WriteString("// occur. A response without a page body, such as 304 Not Modified, stops\n")
		b.WriteString("// iteration without yielding a page.\n")
		fmt.Fprintf(
			b,
			"func (c *Client) %sPages(%s) iter.Seq2[%s, error] {\n",
			method.Name, strings.Join(signature, ", "), page.PageType,
		)
		fmt.Fprintf(b, "\treturn func(yield func(%s, error) bool) {\n", page.PageType)
		b.WriteString("\t\tnext := params\n")
		b.WriteString("\t\tfor {\n")
		fmt.Fprintf(b, "\t\t\tpageResult, err := c.%s(%s)\n", method.Name, strings.Join(callArgs, ", "))
		b.WriteString("\t\t\tif err != nil {\n\t\t\t\tyield(nil, err)\n\t\t\t\treturn\n\t\t\t}\n")
		fmt.Fprintf(b, "\t\t\tif pageResult.%s == nil {\n\t\t\t\treturn\n\t\t\t}\n", page.ResultStatus)
		b.WriteString("\t\t\tpageInfo, err := pageResult.Pagination()\n")
		b.WriteString("\t\t\tif err != nil {\n\t\t\t\tyield(nil, err)\n\t\t\t\treturn\n\t\t\t}\n")
		fmt.Fprintf(b, "\t\t\tif !yield(*pageResult.%s, nil) {\n\t\t\t\treturn\n\t\t\t}\n", page.ResultStatus)
		b.WriteString("\t\t\tpageNumber, pageOK := pageInfo.Next()\n")
		b.WriteString("\t\t\tif !pageOK {\n\t\t\t\treturn\n\t\t\t}\n")
		fmt.Fprintf(b, "\t\t\tvar nextParams %sParams\n", method.Name)
		b.WriteString("\t\t\tif next != nil {\n\t\t\t\tnextParams = *next\n\t\t\t}\n")
		writePaginationPageAssignment(b, page)
		b.WriteString("\t\t\tnext = &nextParams\n")
		b.WriteString("\t\t}\n\t}\n}\n")
	}
}

func writePaginationPageAssignment(b *strings.Builder, page *goPagination) {
	goType := page.PageGoType
	field := page.PageField
	switch {
	case strings.HasPrefix(goType, "zhclient.Optional[") && strings.HasSuffix(goType, "]"):
		inner := strings.TrimSuffix(strings.TrimPrefix(goType, "zhclient.Optional["), "]")
		if after, ok := strings.CutPrefix(inner, "*"); ok {
			fmt.Fprintf(b, "\t\t\tpageValue := %s(pageNumber)\n", after)
			fmt.Fprintf(b, "\t\t\tnextParams.%s = zhclient.Some(&pageValue)\n", field)
			return
		}
		fmt.Fprintf(b, "\t\t\tnextParams.%s = zhclient.Some(%s(pageNumber))\n", field, inner)
	case strings.HasPrefix(goType, "*"):
		fmt.Fprintf(b, "\t\t\tpageValue := %s(pageNumber)\n", strings.TrimPrefix(goType, "*"))
		fmt.Fprintf(b, "\t\t\tnextParams.%s = &pageValue\n", field)
	default:
		fmt.Fprintf(b, "\t\t\tnextParams.%s = %s(pageNumber)\n", field, goType)
	}
}

// resolvedSchemaTypes returns the non-null JSON types of schema after
// resolving references, allOf merges, and nullable anyOf wrappers.
func (b *typeBuilder) resolvedSchemaTypes(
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

	types := b.effectiveTypes(schema)
	result := make(openapi.Type, 0, len(types))
	for _, typ := range types {
		if typ != openapi.TypeNull {
			result = append(result, typ)
		}
	}
	return result, nil
}

func (b *typeBuilder) isArraySchema(schema *openapi.Schema, ptr string) (bool, error) {
	types, err := b.resolvedSchemaTypes(schema, ptr, 0)
	if err != nil || len(types) != 1 {
		return false, err
	}
	return types[0] == openapi.TypeArray, nil
}

func (b *typeBuilder) isIntegerSchema(schema *openapi.Schema, ptr string) (bool, error) {
	types, err := b.resolvedSchemaTypes(schema, ptr, 0)
	if err != nil || len(types) != 1 {
		return false, err
	}
	return types[0] == openapi.TypeInteger, nil
}
