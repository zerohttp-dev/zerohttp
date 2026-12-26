package engine

import (
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"unicode"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

// ResolveServerURL expands server variables with their defaults and resolves a
// relative URL against base.
func ResolveServerURL(server openapi.Server, base string) (string, error) {
	raw := strings.TrimSpace(server.URL)
	if raw == "" {
		return "", errors.New("server URL is empty")
	}

	names := make([]string, 0, len(server.Variables))
	for name := range server.Variables {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		variable := server.Variables[name]
		if variable == nil {
			return "", fmt.Errorf("server variable %q is null", name)
		}
		placeholder := "{" + name + "}"
		if !strings.Contains(raw, placeholder) {
			continue
		}
		value := variable.Default
		if strings.ContainsAny(value, "{}") || strings.ContainsFunc(value, unicode.IsControl) {
			return "", fmt.Errorf("server variable %q has an invalid default", name)
		}
		raw = strings.ReplaceAll(raw, placeholder, value)
	}
	if strings.ContainsAny(raw, "{}") {
		return "", errors.New("server URL has an unresolved variable")
	}
	if strings.ContainsFunc(raw, unicode.IsControl) {
		return "", errors.New("server URL has a control character")
	}

	ref, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("parse server URL: %w", err)
	}
	if ref.User != nil {
		return "", errors.New("server URL must not contain user information")
	}
	if !ref.IsAbs() {
		if base == "" {
			return "", errors.New("relative server URL requires a default server URL")
		}
		baseURL, err := url.Parse(base)
		if err != nil {
			return "", fmt.Errorf("parse default server URL: %w", err)
		}
		ref = baseURL.ResolveReference(ref)
	}
	if (ref.Scheme != "http" && ref.Scheme != "https") || ref.Host == "" {
		return "", errors.New("server URL must be an absolute http or https URL")
	}
	// An empty variable default can leave an empty host label, which parses
	// but can never connect.
	host := strings.TrimSuffix(ref.Hostname(), ".")
	if host == "" || strings.HasPrefix(host, ".") || strings.Contains(host, "..") {
		return "", errors.New("server URL has an empty host name or label")
	}
	ref.Fragment = ""
	return ref.String(), nil
}
