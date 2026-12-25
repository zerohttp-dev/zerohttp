// Package golang renders Go client packages from a shared OpenAPI IR.
package golang

// Options configures Go rendering.
type Options struct {
	// Package is the generated Go package name.
	Package string
	// AllowAny emits json.RawMessage for unconstrained schemas.
	AllowAny bool
}
