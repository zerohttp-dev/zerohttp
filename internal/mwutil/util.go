// Package mwutil provides shared utilities for middleware implementations.
package mwutil

import (
	"fmt"
	"net/http"
	"strings"
)

// PathMatches checks if a request path matches an excluded path.
// Supports:
//   - Exact matches
//   - Prefix matches (paths ending with /)
//   - Wildcard suffix matches (paths ending with *)
//
// For example:
//   - "/api/public/" matches "/api/public", "/api/public/users", "/api/public/status"
//   - "/api/live*" matches "/api/live", "/api/livez", "/api/live/status"
func PathMatches(requestPath, excludedPath string) bool {
	if excludedPath == requestPath {
		return true
	}

	// Support wildcard suffix matching for paths ending with *
	if base, hasSuffix := strings.CutSuffix(excludedPath, "*"); hasSuffix {
		return strings.HasPrefix(requestPath, base)
	}

	// Support prefix matching for paths ending with /
	if base, hasSuffix := strings.CutSuffix(excludedPath, "/"); hasSuffix {
		// Also match the path without the trailing slash (e.g., "/api/public" matches "/api/public/")
		if requestPath == base {
			return true
		}
		return strings.HasPrefix(requestPath, excludedPath)
	}

	return false
}

// ShouldProcessMiddleware checks if a path should be processed by middleware based on
// IncludedPaths and ExcludedPaths configuration. Returns true if the middleware should run.
//
// Rules:
//   - If IncludedPaths is set, the path must match one of the allowed patterns
//   - If ExcludedPaths is set, the path must NOT match any of the excluded patterns
//   - If both are empty, the middleware runs for all paths
func ShouldProcessMiddleware(path string, includedPaths, excludedPaths []string) bool {
	// If IncludedPaths is set, only process matching paths
	if len(includedPaths) > 0 {
		for _, allowedPath := range includedPaths {
			if PathMatches(path, allowedPath) {
				return true
			}
		}
		return false
	}

	// Check excluded paths
	for _, excludedPath := range excludedPaths {
		if PathMatches(path, excludedPath) {
			return false
		}
	}

	return true
}

// ShouldProcessRequest reports whether middleware should process r based on
// IncludedPaths and ExcludedPaths.
//
// Inclusion is deliberately conservative: a path is included when either its
// escaped form or its decoded form matches an included pattern. This prevents
// percent-encoded characters from hiding a path that ServeMux would route to an
// included prefix. Matching also considers trailing-slash variants and the
// logical path behind an API version prefix, so an inclusion such as "/admin/"
// still applies to "/v2/admin/users" before the versioning middleware rewrites
// the path.
//
// Exclusion matches only the escaped path. This prevents an encoded slash such
// as %2F from making a protected path look like an excluded prefix. When the
// request path ends in a slash, an exclusion must also cover the path without
// the slash; otherwise a trailing-slash or version rewrite could reach a route
// the exclusion did not intend to cover. This fails closed.
func ShouldProcessRequest(r *http.Request, includedPaths, excludedPaths []string) bool {
	if len(includedPaths) > 0 {
		// Gather the possible public and routed spellings of the path. Only a
		// routed form may be split at a version prefix: after a rewrite the
		// public form no longer describes where the request will be routed.
		type pathForm struct {
			path   string
			routed bool
		}
		forms := make([]pathForm, 0, 5)
		addForm := func(path string, routed bool) {
			if path != "" {
				forms = append(forms, pathForm{path: path, routed: routed})
			}
		}
		noURL := r.URL == nil
		addForm(EscapedPath(r), noURL)
		addForm(OriginalPath(r), noURL)
		if r.URL != nil {
			addForm(r.URL.EscapedPath(), true)
			addForm(r.URL.Path, true)
		}
		if alias, ok := PathAlias(r); ok {
			addForm(alias, false)
		}

		for _, form := range forms {
			for _, candidate := range pathCandidates(form.path, form.routed) {
				for _, allowedPath := range includedPaths {
					if PathMatches(candidate, allowedPath) {
						return true
					}
					// An inclusion written in routed form, such as
					// "/v2/admin/", must also match the pre-rewrite path.
					if prefix, _, ok := versionPrefix(allowedPath); ok {
						joined := prefix + "/" + strings.TrimPrefix(candidate, "/")
						if PathMatches(joined, allowedPath) {
							return true
						}
					}
				}
			}
		}
		return false
	}

	path := EscapedPath(r)
	if len(excludedPaths) > 0 && strings.HasSuffix(path, "/") && path != "/" {
		trimmed := strings.TrimSuffix(path, "/")
		matched := false
		coveredTrimmed := false
		for _, excludedPath := range excludedPaths {
			if !PathMatches(path, excludedPath) {
				continue
			}
			matched = true
			if PathMatches(trimmed, excludedPath) {
				coveredTrimmed = true
				break
			}
		}
		if matched && !coveredTrimmed {
			// A rewrite can strip the trailing slash and reach the trimmed
			// path, which this exclusion does not cover. Process the request.
			return true
		}
	}

	return ShouldProcessMiddleware(path, nil, excludedPaths)
}

// pathCandidates returns path together with its trailing-slash variant and,
// when stripVersion is true, the path with an API version prefix removed.
func pathCandidates(path string, stripVersion bool) []string {
	candidates := []string{path}
	add := func(candidate string) {
		if candidate != "" && candidate != path {
			candidates = append(candidates, candidate)
		}
	}

	if strings.HasSuffix(path, "/") && path != "/" {
		add(strings.TrimSuffix(path, "/"))
	} else if path != "/" {
		add(path + "/")
	}

	if stripVersion {
		if _, rest, ok := versionPrefix(path); ok {
			if rest == "" {
				rest = "/"
			}
			add(rest)
			if strings.HasSuffix(rest, "/") && rest != "/" {
				add(strings.TrimSuffix(rest, "/"))
			}
		}
	}
	return candidates
}

// versionPrefix splits an API version prefix from path. It recognizes "/v2"
// and "/2" (with any number of digits) and requires the prefix to end at a
// segment boundary. The rest is returned with its leading slash.
func versionPrefix(path string) (prefix, rest string, ok bool) {
	if len(path) < 2 || path[0] != '/' {
		return "", "", false
	}
	i := 1
	if path[i] == 'v' || path[i] == 'V' {
		i++
		if i >= len(path) || !isDigit(path[i]) {
			return "", "", false
		}
	} else if !isDigit(path[i]) {
		return "", "", false
	}
	startDigits := i
	for i < len(path) && isDigit(path[i]) {
		i++
	}
	if i == startDigits || (i != len(path) && path[i] != '/') {
		return "", "", false
	}
	return path[:i], path[i:], true
}

func isDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

// ValidatePathConfig checks that ExcludedPaths and IncludedPaths are not both set,
// which would be a configuration error. The middleware name is used for the panic message.
func ValidatePathConfig(excludedPaths, includedPaths []string, middlewareName string) {
	if len(excludedPaths) > 0 && len(includedPaths) > 0 {
		panic(fmt.Sprintf("%s: cannot set both ExcludedPaths and IncludedPaths", middlewareName))
	}
}
