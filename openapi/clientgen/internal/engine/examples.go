package engine

import "encoding/json"

// ExampleJSON formats a parameter or schema example as compact JSON. It
// reports false when the value cannot be encoded, so renderers can omit the
// example instead of failing generation.
func ExampleJSON(value any) (string, bool) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", false
	}
	return string(data), true
}

// ParameterExamples returns the examples declared for a parameter. The
// parameter-level example wins over examples on its schema.
func ParameterExamples(param *Parameter) []any {
	if param == nil {
		return nil
	}
	if param.Example != nil {
		return []any{param.Example}
	}
	if param.Schema != nil {
		return param.Schema.Examples
	}
	return nil
}
