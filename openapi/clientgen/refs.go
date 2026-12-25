package clientgen

import (
	"fmt"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

const (
	parameterRefPrefix   = "#/components/parameters/"
	requestBodyRefPrefix = "#/components/requestBodies/"
	headerRefPrefix      = "#/components/headers/"
)

// resolveParameterList resolves component parameter references before
// parameters are merged, because merging needs the referenced name and
// location.
func resolveParameterList(
	components map[string]*openapi.Parameter,
	params []*openapi.Parameter,
) ([]*openapi.Parameter, error) {
	resolved := make([]*openapi.Parameter, 0, len(params))
	for _, param := range params {
		target, err := resolveParameter(components, param)
		if err != nil {
			return nil, err
		}
		if target != nil {
			resolved = append(resolved, target)
		}
	}
	return resolved, nil
}

func resolveParameter(
	components map[string]*openapi.Parameter,
	param *openapi.Parameter,
) (*openapi.Parameter, error) {
	seen := make(map[string]bool)
	for param != nil && param.Ref != "" {
		if seen[param.Ref] {
			return nil, fmt.Errorf("cyclic parameter reference %q", param.Ref)
		}
		seen[param.Ref] = true

		name, ok := strings.CutPrefix(param.Ref, parameterRefPrefix)
		if !ok || name == "" {
			return nil, fmt.Errorf("unsupported parameter reference %q", param.Ref)
		}
		next := components[name]
		if next == nil {
			return nil, fmt.Errorf("parameter component %q is missing", name)
		}
		param = next
	}
	return param, nil
}

func resolveRequestBody(
	components map[string]*openapi.RequestBody,
	body *openapi.RequestBody,
) (*openapi.RequestBody, error) {
	seen := make(map[string]bool)
	for body != nil && body.Ref != "" {
		if seen[body.Ref] {
			return nil, fmt.Errorf("cyclic request body reference %q", body.Ref)
		}
		seen[body.Ref] = true

		name, ok := strings.CutPrefix(body.Ref, requestBodyRefPrefix)
		if !ok || name == "" {
			return nil, fmt.Errorf("unsupported request body reference %q", body.Ref)
		}
		next := components[name]
		if next == nil {
			return nil, fmt.Errorf("request body component %q is missing", name)
		}
		body = next
	}
	return body, nil
}

// resolveHeaderMap resolves references in a response header map. The map key
// is the wire header name and stays unchanged.
func resolveHeaderMap(
	components map[string]*openapi.Header,
	headers map[string]*openapi.Header,
) (map[string]*openapi.Header, error) {
	if len(headers) == 0 {
		return headers, nil
	}
	resolved := make(map[string]*openapi.Header, len(headers))
	for name, header := range headers {
		target, err := resolveHeader(components, header)
		if err != nil {
			return nil, fmt.Errorf("header %q: %w", name, err)
		}
		if target != nil {
			resolved[name] = target
		}
	}
	return resolved, nil
}

func resolveHeader(
	components map[string]*openapi.Header,
	header *openapi.Header,
) (*openapi.Header, error) {
	seen := make(map[string]bool)
	for header != nil && header.Ref != "" {
		if seen[header.Ref] {
			return nil, fmt.Errorf("cyclic header reference %q", header.Ref)
		}
		seen[header.Ref] = true

		name, ok := strings.CutPrefix(header.Ref, headerRefPrefix)
		if !ok || name == "" {
			return nil, fmt.Errorf("unsupported header reference %q", header.Ref)
		}
		next := components[name]
		if next == nil {
			return nil, fmt.Errorf("header component %q is missing", name)
		}
		header = next
	}
	return header, nil
}
