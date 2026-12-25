// Package typescript renders TypeScript client packages from a shared
// OpenAPI IR.
package typescript

// Options configures TypeScript rendering.
type Options struct {
	// RuntimeImport overrides the package generated code imports.
	RuntimeImport string
}

// RuntimePackage is the package generated TypeScript clients import by
// default.
const RuntimePackage = "@zerohttp/client"
