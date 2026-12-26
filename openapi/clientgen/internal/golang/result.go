package golang

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

// buildResult creates the typed result type for an operation with multiple
// success statuses or response headers.
func (g *goBuilder) buildResult(methodName, ptr string, successes []*engine.Response) (string, error) {
	name := g.tb.uniqueInlineName(methodName+"Result", ptr+"/result")
	def := &typeIR{
		Name:   name,
		Doc:    name + " is the result of " + methodName + ".",
		Kind:   typeResult,
		Result: &resultIR{},
	}
	g.tb.types[name] = def

	used := map[string]bool{
		"StatusCode": true, "Header": true, "DecodeResponse": true,
	}
	type headerRef struct {
		header *openapi.Header
		status string
	}
	headers := make(map[string][]headerRef)
	for _, success := range successes {
		names := make([]string, 0, len(success.Headers))
		for headerName := range success.Headers {
			names = append(names, headerName)
		}
		sort.Strings(names)
		for _, headerName := range names {
			header := success.Headers[headerName]
			if header != nil {
				headers[headerName] = append(headers[headerName], headerRef{
					header: header,
					status: success.Status,
				})
			}
		}
	}
	headerNames := make([]string, 0, len(headers))
	for headerName := range headers {
		headerNames = append(headerNames, headerName)
	}
	sort.Strings(headerNames)

	def.Result.Paginated = engine.HasPaginationHeaderNames(headerNames)
	if def.Result.Paginated {
		// Pagination is a generated method, so a header named Pagination must
		// not claim the same Go field name.
		used["Pagination"] = true
	}
	def.Result.NotModified = slices.ContainsFunc(successes, func(response *engine.Response) bool {
		return response.Status == "304"
	})
	if def.Result.NotModified {
		used["NotModified"] = true
	}
	def.Result.RateLimited = engine.HasRateLimitHeaders(headerNames)
	if def.Result.RateLimited {
		// RateLimitInfo is a generated method, so a header named RateLimitInfo
		// must not claim the same Go field name.
		used["RateLimitInfo"] = true
	}

	for _, headerName := range headerNames {
		var (
			fieldType string
			parse     string
			doc       string
		)
		for _, ref := range headers[headerName] {
			headerPtr := ptr + "/" + engine.EscapePointerToken(ref.status) +
				"/headers/" + engine.EscapePointerToken(headerName)
			typ, kind, err := g.tb.headerSchemaType(ref.header.Schema, headerPtr)
			if err != nil {
				return "", err
			}
			if fieldType != "" && (fieldType != typ || parse != kind) {
				return "", fmt.Errorf(
					"clientgen: %s: response header %q has conflicting schemas",
					headerPtr, headerName,
				)
			}
			fieldType, parse = typ, kind
			if doc == "" {
				doc = ref.header.Description
			}
		}
		field := engine.UniqueResultField(engine.GoExported(headerName), used, "HeaderValue")
		def.Result.Headers = append(def.Result.Headers, resultHeaderIR{
			Name:  headerName,
			Field: field,
			Type:  fieldType,
			Parse: parse,
			Doc:   doc,
		})
	}

	for _, success := range successes {
		field := engine.UniqueResultField("Status"+success.Status, used, "Status")
		status := resultStatusIR{
			Code:  success.Status,
			Field: field,
			Kind:  success.Kind,
			Doc:   success.Description,
		}
		switch success.Kind {
		case engine.ResponseJSON:
			typ, err := g.tb.goTypeDir(
				success.Schema,
				name+field,
				ptr+"/"+engine.EscapePointerToken(success.Status)+"/content/"+engine.EscapePointerToken(success.MediaType)+"/schema",
				engine.DirOutput,
			)
			if err != nil {
				return "", err
			}
			status.Type = typ
		case engine.ResponseText:
			status.Type = "string"
		case engine.ResponseNone:
		default:
			return "", fmt.Errorf(
				"clientgen: %s: response status %s cannot be decoded into a result",
				ptr, success.Status,
			)
		}
		def.Result.Statuses = append(def.Result.Statuses, status)
	}
	return name, nil
}

// headerSchemaType maps a response header schema to a primitive Go type. Headers
// are not JSON models, so enums and component references are reduced to their
// wire primitive.
func (b *typeBuilder) headerSchemaType(schema *openapi.Schema, ptr string) (string, string, error) {
	return b.headerSchemaTypeDepth(schema, ptr, 0)
}

func (b *typeBuilder) headerSchemaTypeDepth(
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
		return b.headerSchemaTypeDepth(target, ptr, depth+1)
	}
	if len(schema.AnyOf) == 2 {
		switch {
		case engine.IsNullSchema(schema.AnyOf[0]):
			return b.headerSchemaTypeDepth(schema.AnyOf[1], ptr, depth+1)
		case engine.IsNullSchema(schema.AnyOf[1]):
			return b.headerSchemaTypeDepth(schema.AnyOf[0], ptr, depth+1)
		}
	}
	if len(schema.AnyOf) > 0 || len(schema.OneOf) > 0 {
		return "", "", fmt.Errorf("clientgen: %s: union schemas are not supported in response headers", ptr)
	}
	if schema.IsFalse() {
		return "", "", fmt.Errorf("clientgen: %s: false schemas are not supported", ptr)
	}

	types := b.effectiveTypes(schema)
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
				return "time.Time", "time", nil
			}
			return "string", "string", nil
		case openapi.TypeInteger:
			if schema.Format == "int32" {
				return "int32", "int32", nil
			}
			return "int64", "int64", nil
		case openapi.TypeNumber:
			if schema.Format == "float" {
				return "float32", "float32", nil
			}
			return "float64", "float64", nil
		case openapi.TypeBoolean:
			return "bool", "bool", nil
		}
	}
	return "string", "string", nil
}

func resultImportPaths(def *typeIR) []string {
	paths := []string{`"net/http"`}
	if def.Result == nil {
		return paths
	}
	if def.Result.Paginated {
		paths = append(paths, `zhpagination "go.zerohttp.dev/client/v2/pagination"`)
	}
	if def.Result.RateLimited {
		paths = append(paths, `zhratelimit "go.zerohttp.dev/client/v2/ratelimit"`)
	}
	needsJSON := false
	needsFmt := false
	needsStrconv := false
	needsTime := false
	wildcard := false
	for _, status := range def.Result.Statuses {
		if status.Kind == engine.ResponseJSON {
			needsJSON = true
		}
		if status.Code == "2XX" {
			wildcard = true
		}
		paths = append(paths, typeImportPathsForString(status.Type)...)
	}
	if !wildcard {
		needsFmt = true
	}
	for _, header := range def.Result.Headers {
		switch header.Parse {
		case "int32", "int64", "float32", "float64", "bool":
			needsStrconv = true
			needsFmt = true
		case "time":
			needsTime = true
			needsFmt = true
		}
	}
	if needsJSON {
		paths = append(paths, `"encoding/json"`)
	}
	if needsFmt {
		paths = append(paths, `"fmt"`)
	}
	if needsStrconv {
		paths = append(paths, `"strconv"`)
	}
	if needsTime {
		paths = append(paths, `"time"`)
	}
	return paths
}

// writeResult emits a response result struct and its response decoder.
func writeResult(b *strings.Builder, def *typeIR) {
	result := def.Result
	if result == nil {
		return
	}
	fmt.Fprintf(b, "type %s struct {\n", def.Name)
	b.WriteString("\tStatusCode int\n")
	b.WriteString("\tHeader http.Header\n")
	if result.NotModified {
		b.WriteString("\tNotModified bool\n")
	}
	for _, header := range result.Headers {
		if header.Doc != "" {
			writeComment(b, header.Doc)
		}
		fmt.Fprintf(b, "\t%s %s\n", header.Field, header.Type)
	}
	for _, status := range result.Statuses {
		if status.Type == "" {
			continue
		}
		if status.Doc != "" {
			writeComment(b, status.Doc)
		}
		fmt.Fprintf(b, "\t%s %s\n", status.Field, resultFieldType(status.Type))
	}
	b.WriteString("}\n\n")

	b.WriteString("// DecodeResponse implements client.ResponseDecoder.\n")
	fmt.Fprintf(b, "func (r *%s) DecodeResponse(status int, header http.Header, body []byte) error {\n", def.Name)
	b.WriteString("\tr.StatusCode = status\n")
	b.WriteString("\tr.Header = header\n")
	if result.NotModified {
		b.WriteString("\tr.NotModified = status == http.StatusNotModified\n")
	}
	for _, header := range result.Headers {
		writeResultHeader(b, header)
	}

	b.WriteString("\tswitch status {\n")
	var wildcard *resultStatusIR
	for i := range result.Statuses {
		status := &result.Statuses[i]
		if status.Code == "2XX" {
			wildcard = status
			continue
		}
		fmt.Fprintf(b, "\tcase %s:\n", status.Code)
		writeResultStatus(b, *status)
	}
	if wildcard != nil {
		b.WriteString("\tdefault:\n")
		writeResultStatus(b, *wildcard)
	} else {
		b.WriteString("\tdefault:\n")
		b.WriteString("\t\treturn fmt.Errorf(\"unexpected status %d\", status)\n")
	}
	b.WriteString("\t}\n\treturn nil\n}\n")
	if result.Paginated {
		b.WriteString("\n// Pagination returns the pagination metadata from the response headers.\n")
		fmt.Fprintf(b, "func (r *%s) Pagination() (zhpagination.Info, error) {\n", def.Name)
		b.WriteString("\treturn zhpagination.FromHeader(r.Header)\n}\n")
	}
	if result.RateLimited {
		b.WriteString("\n// RateLimitInfo returns the rate limit metadata from the response headers.\n")
		fmt.Fprintf(b, "func (r *%s) RateLimitInfo() (zhratelimit.Info, bool) {\n", def.Name)
		b.WriteString("\treturn zhratelimit.FromHeader(r.Header)\n}\n")
	}
}

func resultFieldType(typ string) string {
	if strings.HasPrefix(typ, "*") {
		return typ
	}
	return "*" + typ
}

func writeResultStatus(b *strings.Builder, status resultStatusIR) {
	switch status.Kind {
	case engine.ResponseJSON:
		fmt.Fprintf(b, "\t\tvar value %s\n", status.Type)
		b.WriteString("\t\tif err := json.Unmarshal(body, &value); err != nil {\n")
		b.WriteString("\t\t\treturn err\n\t\t}\n")
		if strings.HasPrefix(status.Type, "*") {
			fmt.Fprintf(b, "\t\tr.%s = value\n", status.Field)
		} else {
			fmt.Fprintf(b, "\t\tr.%s = &value\n", status.Field)
		}
	case engine.ResponseText:
		b.WriteString("\t\tvalue := string(body)\n")
		fmt.Fprintf(b, "\t\tr.%s = &value\n", status.Field)
	}
}

func writeResultHeader(b *strings.Builder, header resultHeaderIR) {
	errFormat := strconv.Quote("response header " + header.Name + ": %w")
	writeParseError := func() {
		fmt.Fprintf(b, "\t\tif err != nil {\n\t\t\treturn fmt.Errorf(%s, err)\n\t\t}\n", errFormat)
	}
	fmt.Fprintf(b, "\tif value := header.Get(%q); value != \"\" {\n", header.Name)
	switch header.Parse {
	case "int32":
		b.WriteString("\t\tparsed, err := strconv.ParseInt(value, 10, 32)\n")
		writeParseError()
		fmt.Fprintf(b, "\t\tr.%s = int32(parsed)\n", header.Field)
	case "int64":
		b.WriteString("\t\tparsed, err := strconv.ParseInt(value, 10, 64)\n")
		writeParseError()
		fmt.Fprintf(b, "\t\tr.%s = parsed\n", header.Field)
	case "float32":
		b.WriteString("\t\tparsed, err := strconv.ParseFloat(value, 32)\n")
		writeParseError()
		fmt.Fprintf(b, "\t\tr.%s = float32(parsed)\n", header.Field)
	case "float64":
		b.WriteString("\t\tparsed, err := strconv.ParseFloat(value, 64)\n")
		writeParseError()
		fmt.Fprintf(b, "\t\tr.%s = parsed\n", header.Field)
	case "bool":
		b.WriteString("\t\tparsed, err := strconv.ParseBool(value)\n")
		writeParseError()
		fmt.Fprintf(b, "\t\tr.%s = parsed\n", header.Field)
	case "time":
		b.WriteString("\t\tparsed, err := time.Parse(time.RFC3339, value)\n")
		writeParseError()
		fmt.Fprintf(b, "\t\tr.%s = parsed\n", header.Field)
	default:
		fmt.Fprintf(b, "\t\tr.%s = value\n", header.Field)
	}
	b.WriteString("\t}\n")
}
