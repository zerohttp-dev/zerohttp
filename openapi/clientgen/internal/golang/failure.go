package golang

import (
	"fmt"
	"strings"

	engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

// failureIR describes the documented non-2xx responses of an operation.
type failureIR struct {
	Statuses    []failureStatusIR
	RateLimited bool
}

type failureStatusIR struct {
	Code  string
	Field string
	Kind  engine.ResponseKind
	Type  string
	Doc   string
}

// buildFailure creates the typed error for an operation with documented
// non-2xx responses.
func (g *goBuilder) buildFailure(methodName, ptr string, failures []*engine.Response) (string, error) {
	name := g.tb.uniqueInlineName(methodName+"Error", ptr+"/error")
	def := &typeIR{
		Name:    name,
		Doc:     name + " is returned by " + methodName + " for documented non-2xx responses.",
		Kind:    typeFailure,
		Failure: &failureIR{},
	}
	g.tb.types[name] = def

	used := make(map[string]bool, len(failures))
	var headerNames []string
	for _, failure := range failures {
		for name := range failure.Headers {
			headerNames = append(headerNames, name)
		}
		field := failureField(failure.Status, used)
		status := failureStatusIR{
			Code:  failure.Status,
			Field: field,
			Kind:  failure.Kind,
			Doc:   failure.Description,
		}
		switch failure.Kind {
		case engine.ResponseJSON:
			typ, err := g.tb.goTypeDir(
				failure.Schema,
				name+field,
				ptr+"/"+engine.EscapePointerToken(failure.Status)+"/content/"+engine.EscapePointerToken(failure.MediaType)+"/schema",
				engine.DirOutput,
			)
			if err != nil {
				return "", err
			}
			status.Type = typ
		case engine.ResponseText:
			status.Type = "string"
		case engine.ResponseNone, engine.ResponseStream:
			// The base error retains the raw body and headers.
		}
		def.Failure.Statuses = append(def.Failure.Statuses, status)
	}
	def.Failure.RateLimited = engine.HasRateLimitHeaders(headerNames)
	return name, nil
}

func failureField(status string, used map[string]bool) string {
	base := "Status" + status
	if status == "default" {
		base = "Default"
	}
	name := base
	for i := 2; used[name]; i++ {
		name = base + fmt.Sprint(i)
	}
	used[name] = true
	return name
}

func failureImportPaths(def *typeIR) []string {
	paths := []string{`zhclient "go.zerohttp.dev/client/v2"`}
	if def.Failure == nil {
		return paths
	}
	if def.Failure.RateLimited {
		paths = append(paths, `zhratelimit "go.zerohttp.dev/client/v2/ratelimit"`)
	}
	for _, status := range def.Failure.Statuses {
		if status.Kind == engine.ResponseJSON {
			paths = append(paths, `"encoding/json"`)
		}
		paths = append(paths, typeImportPathsForString(status.Type)...)
	}
	return paths
}

// writeFailure emits a typed error and its error decoder.
func writeFailure(b *strings.Builder, def *typeIR) {
	failure := def.Failure
	if failure == nil {
		return
	}
	fmt.Fprintf(b, "type %s struct {\n\tBase *zhclient.Error\n", def.Name)
	for _, status := range failure.Statuses {
		if status.Type == "" {
			continue
		}
		if status.Doc != "" {
			writeComment(b, status.Doc)
		}
		fmt.Fprintf(b, "\t%s %s\n", status.Field, resultFieldType(status.Type))
	}
	b.WriteString("}\n\n")

	b.WriteString("// Error implements error.\n")
	fmt.Fprintf(b, "func (e *%s) Error() string {\n\treturn e.Base.Error()\n}\n\n", def.Name)

	b.WriteString("// Unwrap returns the underlying client error.\n")
	fmt.Fprintf(b, "func (e *%s) Unwrap() error {\n\treturn e.Base\n}\n\n", def.Name)

	if failure.RateLimited {
		b.WriteString("// RateLimitInfo returns the rate limit metadata from the response headers.\n")
		fmt.Fprintf(b, "func (e *%s) RateLimitInfo() (zhratelimit.Info, bool) {\n", def.Name)
		b.WriteString("\tif e.Base == nil {\n\t\treturn zhratelimit.Info{}, false\n\t}\n")
		b.WriteString("\treturn zhratelimit.FromHeader(e.Base.Header)\n}\n\n")
	}

	b.WriteString("// DecodeError implements zhclient.ErrorDecoder.\n")
	fmt.Fprintf(b, "func (e *%s) DecodeError(base *zhclient.Error) error {\n", def.Name)
	b.WriteString("\te.Base = base\n")

	wildcard := false
	for _, status := range failure.Statuses {
		if engine.IsStatusWildcard(status.Code) {
			wildcard = true
		}
	}
	if wildcard {
		b.WriteString("\tswitch {\n")
		for _, status := range failure.Statuses {
			if status.Code == "default" {
				b.WriteString("\tdefault:\n")
			} else {
				fmt.Fprintf(b, "\tcase %s:\n", failureCondition(status.Code))
			}
			writeFailureStatus(b, status)
		}
	} else {
		b.WriteString("\tswitch base.StatusCode {\n")
		for _, status := range failure.Statuses {
			if status.Code == "default" {
				b.WriteString("\tdefault:\n")
			} else {
				fmt.Fprintf(b, "\tcase %s:\n", status.Code)
			}
			writeFailureStatus(b, status)
		}
	}
	b.WriteString("\t}\n\treturn nil\n}\n")
}

func writeFailureStatus(b *strings.Builder, status failureStatusIR) {
	switch status.Kind {
	case engine.ResponseJSON:
		b.WriteString("\t\tif len(base.Body) > 0 {\n")
		fmt.Fprintf(b, "\t\t\tvar value %s\n", status.Type)
		b.WriteString("\t\t\tif err := json.Unmarshal(base.Body, &value); err != nil {\n")
		b.WriteString("\t\t\t\treturn err\n\t\t\t}\n")
		if strings.HasPrefix(status.Type, "*") {
			fmt.Fprintf(b, "\t\t\te.%s = value\n", status.Field)
		} else {
			fmt.Fprintf(b, "\t\t\te.%s = &value\n", status.Field)
		}
		b.WriteString("\t\t}\n")
	case engine.ResponseText:
		b.WriteString("\t\tvalue := string(base.Body)\n")
		fmt.Fprintf(b, "\t\te.%s = &value\n", status.Field)
	}
}

func failureCondition(code string) string {
	if code == "default" {
		return "default"
	}
	if engine.IsStatusWildcard(code) {
		digit := int(code[0] - '0')
		return fmt.Sprintf("base.StatusCode >= %d00 && base.StatusCode < %d00", digit, digit+1)
	}
	return "base.StatusCode == " + code
}
