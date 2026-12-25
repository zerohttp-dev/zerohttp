// Package ratelimit parses rate limit response headers.
//
// It understands the IETF RateLimit-Policy and RateLimit headers and the
// legacy X-RateLimit-* headers. Generated result and error types for
// operations that declare rate limit headers expose a RateLimitInfo method.
package ratelimit

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Header names used by the zerohttp rate limit middleware.
const (
	HeaderRateLimitPolicy     = "RateLimit-Policy"
	HeaderRateLimit           = "RateLimit"
	HeaderXRateLimitLimit     = "X-RateLimit-Limit"
	HeaderXRateLimitRemaining = "X-RateLimit-Remaining"
	HeaderXRateLimitReset     = "X-RateLimit-Reset"
	HeaderXRateLimitWindow    = "X-RateLimit-Window"
	HeaderRetryAfter          = "Retry-After"
)

// Info describes the rate limit state of a response.
type Info struct {
	// Policy is the policy name from RateLimit or RateLimit-Policy.
	Policy string
	// Limit is the request quota for the window when advertised.
	Limit int
	// Remaining is the quota remaining when advertised.
	Remaining int
	// Window is the quota window when advertised.
	Window time.Duration
	// Reset is the absolute reset time from the legacy headers.
	Reset time.Time
	// RetryAfter is the delay requested by a Retry-After header.
	RetryAfter time.Duration
}

// FromHeader parses rate limit metadata from h. It reports false when no
// recognized rate limit header is present.
func FromHeader(h http.Header) (Info, bool) {
	if h == nil {
		return Info{}, false
	}
	var info Info
	found := false

	if value := h.Get(HeaderRateLimitPolicy); value != "" {
		found = true
		if policy, fields := parseStructured(value); policy != "" {
			info.Policy = policy
			if limit, ok := fields["q"]; ok {
				info.Limit = limit
			}
			if window, ok := fields["w"]; ok {
				if duration, ok := secondsDuration(window); ok && duration > 0 {
					info.Window = duration
				}
			}
		}
	}
	if value := h.Get(HeaderRateLimit); value != "" {
		found = true
		if policy, fields := parseStructured(value); policy != "" {
			if info.Policy == "" {
				info.Policy = policy
			}
			if remaining, ok := fields["a"]; ok {
				info.Remaining = remaining
			}
			if window, ok := fields["w"]; ok && info.Window == 0 {
				if duration, ok := secondsDuration(window); ok {
					info.Window = duration
				}
			}
		}
	}

	if value := h.Get(HeaderXRateLimitLimit); value != "" {
		found = true
		if limit, err := strconv.Atoi(value); err == nil {
			info.Limit = limit
		}
	}
	if value := h.Get(HeaderXRateLimitRemaining); value != "" {
		found = true
		if remaining, err := strconv.Atoi(value); err == nil {
			info.Remaining = remaining
		}
	}
	if value := h.Get(HeaderXRateLimitReset); value != "" {
		found = true
		if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
			info.Reset = time.Unix(seconds, 0)
		}
	}
	if value := h.Get(HeaderXRateLimitWindow); value != "" {
		found = true
		if window, err := time.ParseDuration(value); err == nil {
			info.Window = window
		}
	}
	if value := h.Get(HeaderRetryAfter); value != "" {
		found = true
		info.RetryAfter = parseRetryAfter(value)
	}
	return info, found
}

// parseStructured parses a quoted policy name followed by semicolon-separated
// integer parameters, for example `"default";q=100;w=60`.
func parseStructured(value string) (string, map[string]int) {
	_, rest, ok := strings.Cut(value, `"`)
	if !ok {
		return "", nil
	}
	policy, rest, ok := strings.Cut(rest, `"`)
	if !ok {
		return "", nil
	}
	fields := make(map[string]int)
	for part := range strings.SplitSeq(rest, ";") {
		name, raw, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		number, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil {
			continue
		}
		fields[strings.TrimSpace(name)] = number
	}
	return policy, fields
}

func parseRetryAfter(value string) time.Duration {
	if seconds, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
		duration, _ := secondsDuration(seconds)
		return duration
	}
	if when, err := http.ParseTime(value); err == nil {
		delay := time.Until(when)
		if delay < 0 {
			return 0
		}
		return delay
	}
	return 0
}

// secondsDuration converts a non-negative seconds count to a duration. It
// reports false when the count is negative or would overflow time.Duration.
func secondsDuration(seconds int) (time.Duration, bool) {
	if seconds < 0 || int64(seconds) > math.MaxInt64/int64(time.Second) {
		return 0, false
	}
	return time.Duration(seconds) * time.Second, true
}
