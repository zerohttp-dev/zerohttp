package engine

import (
	"fmt"
	"strconv"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

// paginationCoreHeaders are the headers a response must declare before a
// generator treats it as paginated. The previous and next page headers are
// optional because their absence is meaningful on the first and last pages.
var paginationCoreHeaders = []string{
	"x-total",
	"x-total-pages",
	"x-page",
	"x-per-page",
}

// OperationParameterPointer returns the JSON pointer to an operation
// parameter. Parameters are identified by index when the operation lists them.
func OperationParameterPointer(op *Operation, name string) string {
	if op != nil {
		for i, parameter := range op.Parameters {
			if parameter != nil && parameter.Name == name {
				return JSONPointer(
					"paths", op.Path, strings.ToLower(op.Method),
					"parameters", strconv.Itoa(i),
				)
			}
		}
	}
	path := ""
	method := ""
	if op != nil {
		path = op.Path
		method = strings.ToLower(op.Method)
	}
	return JSONPointer("paths", path, method, "parameters", name)
}

// UniqueArgName returns base, made unique against used, and marks the result
// as used. It is shared by language backends so generated argument names are
// deterministic.
func UniqueArgName(base string, used map[string]bool) string {
	base = strings.TrimSpace(base)
	if base == "" {
		base = "value"
	}
	name := base
	for i := 2; used[name]; i++ {
		name = fmt.Sprintf("%s%d", base, i)
	}
	used[name] = true
	return name
}

// DefaultServerURL returns the first declared server URL when it resolves
// without variables, or the empty string.
func DefaultServerURL(api *API) string {
	if api == nil {
		return ""
	}
	return defaultServerURL(api.Servers)
}

func defaultServerURL(servers []openapi.Server) string {
	if len(servers) == 0 {
		return ""
	}
	resolved, err := ResolveServerURL(servers[0], "")
	if err != nil {
		return ""
	}
	return resolved
}

// FindQueryParameter returns the named query parameter of op, or nil.
func FindQueryParameter(op *Operation, name string) *Parameter {
	for _, parameter := range op.NonPathParameters {
		if parameter.In == "query" && parameter.Name == name {
			return parameter
		}
	}
	return nil
}

// HasPaginationHeaderNames reports whether names declares the core pagination
// response headers. Header names are matched case-insensitively.
func HasPaginationHeaderNames(names []string) bool {
	if len(names) == 0 {
		return false
	}
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		seen[strings.ToLower(name)] = true
	}
	for _, name := range paginationCoreHeaders {
		if !seen[name] {
			return false
		}
	}
	return true
}

// UniqueResultField returns a unique result field name derived from base. An
// empty or generic base uses fallback.
func UniqueResultField(base string, used map[string]bool, fallback string) string {
	if base == "" || base == "Value" {
		base = fallback
	}
	name := base
	for i := 2; used[name]; i++ {
		name = base + strconv.Itoa(i)
	}
	used[name] = true
	return name
}
