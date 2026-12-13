package mwutil

import (
	"context"
	"net/http"
)

type pathAliasKey struct{}

// WithPathAlias records an additional path spelling that inclusion filters
// should consider. It exists for middleware that registers a route under a
// prefix the client may include explicitly, such as API version negotiation.
// Without an alias, an inclusion filter written against the logical route
// would not match the prefixed request and could be skipped.
//
// Aliases are only consulted for IncludedPaths. Exclusion filters keep using
// the escaped request path and remain fail-closed.
func WithPathAlias(ctx context.Context, path string) context.Context {
	return context.WithValue(ctx, pathAliasKey{}, path)
}

// PathAlias returns the path alias stored by WithPathAlias, if any.
func PathAlias(r *http.Request) (string, bool) {
	path, ok := r.Context().Value(pathAliasKey{}).(string)
	return path, ok && path != ""
}
