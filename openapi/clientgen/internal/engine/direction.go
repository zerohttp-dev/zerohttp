package engine

import (
	"fmt"
	"slices"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

type Direction int

const (
	DirNone Direction = iota
	DirInput
	DirOutput
)

type ComponentUsage struct {
	// Input reports whether the component is used in a request.
	Input bool
	// Output reports whether the component is used in a response.
	Output bool
}

type usageKey struct {
	component string
	dir       Direction
}

type directionAnalysis struct {
	components map[string]*openapi.Schema
	usage      map[string]ComponentUsage
	visited    map[usageKey]bool
}

// AnalyzeDirections records which components are used in request bodies and
// which are used in responses, and whether components used in both directions
// need Input and Output variants.
func AnalyzeDirections(api *API) (map[string]ComponentUsage, map[string]bool, error) {
	analysis := &directionAnalysis{
		components: api.Components,
		usage:      make(map[string]ComponentUsage),
		visited:    make(map[usageKey]bool),
	}

	for _, op := range api.Operations {
		if op.RequestBody != nil {
			switch op.RequestBody.Kind {
			case BodyJSON, BodyForm, BodyMultipart, BodyText:
				ptr := JSONPointer(
					"paths", op.Path, strings.ToLower(op.Method), "requestBody",
					"content", op.RequestBody.MediaType, "schema",
				)
				if err := analysis.visit(op.RequestBody.Schema, DirInput, 0, ptr); err != nil {
					return nil, nil, err
				}
			}
		}
		for _, param := range op.Parameters {
			ptr := OperationParameterPointer(op, param.Name) + "/schema"
			if err := analysis.visit(param.Schema, DirInput, 0, ptr); err != nil {
				return nil, nil, err
			}
		}
		for _, response := range slices.Concat(op.Successes, op.Failures) {
			switch response.Kind {
			case ResponseJSON, ResponseStream:
				ptr := JSONPointer(
					"paths", op.Path, strings.ToLower(op.Method), "responses",
					response.Status, "content", response.MediaType, "schema",
				)
				if err := analysis.visit(response.Schema, DirOutput, 0, ptr); err != nil {
					return nil, nil, err
				}
			}
			for name, header := range response.Headers {
				if header != nil {
					ptr := JSONPointer(
						"paths", op.Path, strings.ToLower(op.Method), "responses",
						response.Status, "headers", name, "schema",
					)
					if err := analysis.visit(header.Schema, DirOutput, 0, ptr); err != nil {
						return nil, nil, err
					}
				}
			}
		}
	}

	directional := computeDirectional(api.Components)
	variants := make(map[string]bool)
	for name, usage := range analysis.usage {
		if usage.Input && usage.Output && directional[name] {
			variants[name] = true
		}
	}
	return analysis.usage, variants, nil
}

func (a *directionAnalysis) visit(schema *openapi.Schema, dir Direction, depth int, ptr string) error {
	if schema == nil {
		return nil
	}
	if depth > MaxSchemaDepth {
		return fmt.Errorf("clientgen: %s: schema reference is too deep or cyclic", ptr)
	}
	if schema.Ref != "" {
		name, err := ComponentNameFromRef(schema.Ref)
		if err != nil {
			return fmt.Errorf("clientgen: %s: %w", ptr, err)
		}
		target := a.components[name]
		if target == nil {
			return fmt.Errorf("clientgen: %s: reference to missing component %q", ptr, name)
		}
		usage := a.usage[name]
		switch dir {
		case DirInput:
			usage.Input = true
		case DirOutput:
			usage.Output = true
		}
		a.usage[name] = usage

		key := usageKey{component: name, dir: dir}
		if !a.visited[key] {
			a.visited[key] = true
			if err := a.visit(target, dir, depth+1, ptr); err != nil {
				return err
			}
		}
		for _, branch := range schema.AllOf {
			if err := a.visit(branch, dir, depth+1, ptr); err != nil {
				return err
			}
		}
		return nil
	}

	for _, property := range schema.Properties {
		if err := a.visit(property, dir, depth+1, ptr); err != nil {
			return err
		}
	}
	if err := a.visit(schema.Items, dir, depth+1, ptr); err != nil {
		return err
	}
	if err := a.visit(schema.AdditionalProperties, dir, depth+1, ptr); err != nil {
		return err
	}
	for _, branch := range schema.AllOf {
		if err := a.visit(branch, dir, depth+1, ptr); err != nil {
			return err
		}
	}
	for _, branch := range schema.AnyOf {
		if err := a.visit(branch, dir, depth+1, ptr); err != nil {
			return err
		}
	}
	for _, branch := range schema.OneOf {
		if err := a.visit(branch, dir, depth+1, ptr); err != nil {
			return err
		}
	}
	return a.visit(schema.Not, dir, depth+1, ptr)
}

// computeDirectional reports components whose schema tree applies readOnly or
// writeOnly, including through component references. A fixed point handles
// reference cycles.
func computeDirectional(components map[string]*openapi.Schema) map[string]bool {
	directional := make(map[string]bool, len(components))
	for name, schema := range components {
		directional[name] = schemaHasDirectionalInline(schema, 0)
	}

	for changed := true; changed; {
		changed = false
		for name, schema := range components {
			if directional[name] {
				continue
			}
			if schemaReferencesDirectional(schema, directional, 0) {
				directional[name] = true
				changed = true
			}
		}
	}
	return directional
}

func schemaHasDirectionalInline(schema *openapi.Schema, depth int) bool {
	if schema == nil || depth > MaxSchemaDepth {
		return false
	}
	if schema.ReadOnly || schema.WriteOnly {
		return true
	}
	for _, property := range schema.Properties {
		if schemaHasDirectionalInline(property, depth+1) {
			return true
		}
	}
	if schemaHasDirectionalInline(schema.Items, depth+1) ||
		schemaHasDirectionalInline(schema.AdditionalProperties, depth+1) ||
		schemaHasDirectionalInline(schema.Not, depth+1) {
		return true
	}
	for _, branch := range schema.AllOf {
		if schemaHasDirectionalInline(branch, depth+1) {
			return true
		}
	}
	for _, branch := range schema.AnyOf {
		if schemaHasDirectionalInline(branch, depth+1) {
			return true
		}
	}
	for _, branch := range schema.OneOf {
		if schemaHasDirectionalInline(branch, depth+1) {
			return true
		}
	}
	return false
}

func schemaReferencesDirectional(
	schema *openapi.Schema,
	directional map[string]bool,
	depth int,
) bool {
	if schema == nil || depth > MaxSchemaDepth {
		return false
	}
	if schema.Ref != "" {
		name, err := ComponentNameFromRef(schema.Ref)
		if err == nil && directional[name] {
			return true
		}
		for _, branch := range schema.AllOf {
			if schemaReferencesDirectional(branch, directional, depth+1) {
				return true
			}
		}
		return false
	}
	for _, property := range schema.Properties {
		if schemaReferencesDirectional(property, directional, depth+1) {
			return true
		}
	}
	if schemaReferencesDirectional(schema.Items, directional, depth+1) ||
		schemaReferencesDirectional(schema.AdditionalProperties, directional, depth+1) ||
		schemaReferencesDirectional(schema.Not, directional, depth+1) {
		return true
	}
	for _, branch := range schema.AllOf {
		if schemaReferencesDirectional(branch, directional, depth+1) {
			return true
		}
	}
	for _, branch := range schema.AnyOf {
		if schemaReferencesDirectional(branch, directional, depth+1) {
			return true
		}
	}
	for _, branch := range schema.OneOf {
		if schemaReferencesDirectional(branch, directional, depth+1) {
			return true
		}
	}
	return false
}
