package runner

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// templateVariablePattern matches {{name}} placeholders in request fields.
var templateVariablePattern = regexp.MustCompile(`\{\{([A-Za-z_][A-Za-z0-9_]*)\}\}`)

// substituteVariables replaces {{name}} with a captured value. The reserved
// placeholder {{authority}} is left for the raw transport, which substitutes
// the target host and port after case variables.
func substituteVariables(value string, vars map[string]string) (string, error) {
	if value == "" || !strings.Contains(value, "{{") {
		return value, nil
	}
	var firstErr error
	result := templateVariablePattern.ReplaceAllStringFunc(value, func(match string) string {
		name := match[2 : len(match)-2]
		if name == "authority" {
			return match
		}
		resolved, ok := vars[name]
		if !ok {
			if firstErr == nil {
				firstErr = fmt.Errorf("unknown template variable %q", name)
			}
			return match
		}
		return resolved
	})
	if firstErr != nil {
		return "", firstErr
	}
	return result, nil
}

// resolveRequest returns a copy of request with case variables substituted.
func resolveRequest(request Request, vars map[string]string) (Request, error) {
	resolved := request
	var err error
	if resolved.Path, err = substituteVariables(request.Path, vars); err != nil {
		return Request{}, fmt.Errorf("path: %w", err)
	}
	if resolved.Host, err = substituteVariables(request.Host, vars); err != nil {
		return Request{}, fmt.Errorf("host: %w", err)
	}
	if resolved.Body, err = substituteVariables(request.Body, vars); err != nil {
		return Request{}, fmt.Errorf("body: %w", err)
	}
	if resolved.Raw, err = substituteVariables(request.Raw, vars); err != nil {
		return Request{}, fmt.Errorf("raw: %w", err)
	}
	if len(request.Headers) > 0 {
		resolved.Headers = make(map[string]string, len(request.Headers))
		for name, value := range request.Headers {
			substituted, err := substituteVariables(value, vars)
			if err != nil {
				return Request{}, fmt.Errorf("header %s: %w", name, err)
			}
			resolved.Headers[name] = substituted
		}
	}
	return resolved, nil
}

// applyCaptures stores values extracted from resp in vars. Captures for one
// step are applied in name order so errors are deterministic.
func applyCaptures(captures map[string]Capture, resp *response, vars map[string]string) error {
	if len(captures) == 0 {
		return nil
	}
	names := make([]string, 0, len(captures))
	for name := range captures {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		value, err := extractCapture(captures[name], resp)
		if err != nil {
			return fmt.Errorf("capture %q: %w", name, err)
		}
		vars[name] = value
	}
	return nil
}

// extractCapture pulls one value from a response. Empty values are treated as
// missing so a flow fails loudly when a token or identifier is absent.
func extractCapture(capture Capture, resp *response) (string, error) {
	switch {
	case capture.Header != "":
		value := resp.Header.Get(capture.Header)
		if value == "" {
			return "", fmt.Errorf("header %q is absent or empty", capture.Header)
		}
		return value, nil
	case capture.Cookie != "":
		for _, cookie := range responseCookies(resp) {
			if cookie.Name != capture.Cookie {
				continue
			}
			if cookie.Value == "" {
				return "", fmt.Errorf("cookie %q has an empty value", capture.Cookie)
			}
			return cookie.Value, nil
		}
		return "", fmt.Errorf("cookie %q is absent from Set-Cookie", capture.Cookie)
	case capture.JSON != "":
		var root any
		if err := json.Unmarshal(resp.Body, &root); err != nil {
			return "", fmt.Errorf("body is not JSON: %w", err)
		}
		value, ok := jsonPathValue(root, capture.JSON)
		if !ok {
			return "", fmt.Errorf("JSON path %q is absent", capture.JSON)
		}
		text, ok := captureString(value)
		if !ok {
			return "", fmt.Errorf("JSON path %q is not a scalar", capture.JSON)
		}
		if text == "" {
			return "", fmt.Errorf("JSON path %q is empty", capture.JSON)
		}
		return text, nil
	case capture.Regex != "":
		expression, err := regexp.Compile(capture.Regex)
		if err != nil {
			return "", fmt.Errorf("invalid regex: %w", err)
		}
		match := expression.FindStringSubmatch(string(resp.Body))
		if match == nil {
			return "", fmt.Errorf("regex %q did not match", capture.Regex)
		}
		value := match[0]
		if len(match) > 1 {
			value = match[1]
		}
		if value == "" {
			return "", fmt.Errorf("regex %q matched an empty value", capture.Regex)
		}
		return value, nil
	default:
		return "", fmt.Errorf("no capture source")
	}
}

// jsonPathValue walks dot-separated object keys and numeric array indices.
func jsonPathValue(root any, path string) (any, bool) {
	current := root
	for _, segment := range strings.Split(path, ".") {
		switch node := current.(type) {
		case map[string]any:
			value, ok := node[segment]
			if !ok {
				return nil, false
			}
			current = value
		case []any:
			index, err := strconv.Atoi(segment)
			if err != nil || index < 0 || index >= len(node) {
				return nil, false
			}
			current = node[index]
		default:
			return nil, false
		}
	}
	return current, true
}

// captureString formats scalar JSON values for use in a request field.
func captureString(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(typed), true
	default:
		return "", false
	}
}

// cookieJar is a deliberately small, name-keyed jar for loopback fixtures. It
// ignores Domain, Path, and Secure so a Secure double-submit cookie issued by
// a fixture served over plain HTTP is still sent back on later steps. It exists
// only while one case with cookies: true is running.
type cookieJar struct {
	values map[string]string
}

func newCookieJar() *cookieJar {
	return &cookieJar{values: make(map[string]string)}
}

// addTo merges jar cookies into a request Cookie header. Cookies already named
// in an explicit Cookie header win over jar values.
func (j *cookieJar) addTo(request *Request) {
	if j == nil || len(j.values) == 0 {
		return
	}
	if request.Headers == nil {
		request.Headers = make(map[string]string)
	}
	key, existing := findHeader(request.Headers, "Cookie")
	present := cookieNames(existing)
	names := make([]string, 0, len(j.values))
	for name := range j.values {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, name := range names {
		if present[name] {
			continue
		}
		parts = append(parts, name+"="+j.values[name])
	}
	if len(parts) == 0 {
		return
	}
	joiner := ""
	if existing != "" {
		joiner = "; "
	}
	if key == "" {
		key = "Cookie"
	}
	request.Headers[key] = existing + joiner + strings.Join(parts, "; ")
}

// store records Set-Cookie values after a response. A negative Max-Age deletes
// the named cookie, matching browser jars.
func (j *cookieJar) store(resp *response) {
	if j == nil {
		return
	}
	for _, cookie := range responseCookies(resp) {
		if cookie.Name == "" {
			continue
		}
		if cookie.MaxAge < 0 {
			delete(j.values, cookie.Name)
			continue
		}
		j.values[cookie.Name] = cookie.Value
	}
}

func responseCookies(resp *response) []*http.Cookie {
	return (&http.Response{Header: resp.Header}).Cookies()
}

// findHeader returns the stored key for a case-insensitive header name and its
// value.
func findHeader(headers map[string]string, name string) (string, string) {
	for key, value := range headers {
		if strings.EqualFold(key, name) {
			return key, value
		}
	}
	return "", ""
}

// cookieNames lists the names present in a Cookie header value.
func cookieNames(header string) map[string]bool {
	names := make(map[string]bool)
	for _, part := range strings.Split(header, ";") {
		name, _, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && name != "" {
			names[name] = true
		}
	}
	return names
}
