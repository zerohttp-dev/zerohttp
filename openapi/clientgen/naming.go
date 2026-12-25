package clientgen

import engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"

// GoExported converts s to an exported Go identifier.
func GoExported(s string) string {
	return engine.GoExported(s)
}

// GoLocal converts s to a lower camel case Go identifier.
func GoLocal(s string) string {
	return engine.GoLocal(s)
}
