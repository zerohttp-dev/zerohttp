package clientgen

import "strings"

// rateLimitHeaderNames are the response headers understood by the client
// ratelimit package.
var rateLimitHeaderNames = map[string]bool{
	"ratelimit-policy":      true,
	"ratelimit":             true,
	"x-ratelimit-limit":     true,
	"x-ratelimit-remaining": true,
	"x-ratelimit-reset":     true,
	"x-ratelimit-window":    true,
	"retry-after":           true,
}

func hasRateLimitHeaders(names []string) bool {
	for _, name := range names {
		if rateLimitHeaderNames[strings.ToLower(name)] {
			return true
		}
	}
	return false
}
