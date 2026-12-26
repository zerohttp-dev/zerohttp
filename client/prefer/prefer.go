// Package prefer builds and parses RFC 7240 Prefer and Preference-Applied
// header values.
package prefer

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Preference names defined by RFC 7240.
type Preference string

const (
	RespondAsync Preference = "respond-async"
	Wait         Preference = "wait"
	Handling     Preference = "handling"
	Return       Preference = "return"
)

// Preference values accepted by the zerohttp prefer middleware.
const (
	HandlingStrict       = "strict"
	HandlingLenient      = "lenient"
	ReturnMinimal        = "minimal"
	ReturnRepresentation = "representation"
)

// Preferences holds Prefer header values.
type Preferences struct {
	RespondAsync bool
	Wait         time.Duration
	HasWait      bool
	Handling     string
	Return       string
}

// Header renders p as a Prefer header value. It returns an error for negative
// waits or unknown handling and return values.
func (p Preferences) Header() (string, error) {
	var parts []string
	if p.RespondAsync {
		parts = append(parts, string(RespondAsync))
	}
	if p.HasWait {
		if p.Wait < 0 {
			return "", fmt.Errorf("prefer: wait must not be negative")
		}
		seconds := int64(p.Wait / time.Second)
		if p.Wait%time.Second != 0 {
			seconds++
		}
		parts = append(parts, string(Wait)+"="+strconv.FormatInt(seconds, 10))
	}
	switch p.Handling {
	case "":
	case HandlingStrict, HandlingLenient:
		parts = append(parts, string(Handling)+"="+p.Handling)
	default:
		return "", fmt.Errorf("prefer: invalid handling %q", p.Handling)
	}
	switch p.Return {
	case "":
	case ReturnMinimal, ReturnRepresentation:
		parts = append(parts, string(Return)+"="+p.Return)
	default:
		return "", fmt.Errorf("prefer: invalid return %q", p.Return)
	}
	return strings.Join(parts, ", "), nil
}

// Parse parses a Prefer or Preference-Applied header value. Unknown and
// invalid preferences are ignored. Parameters after a semicolon and quoted
// values are accepted.
func Parse(header string) Preferences {
	var p Preferences
	for _, item := range splitOutsideQuotes(header, ',') {
		if parts := splitOutsideQuotes(item, ';'); len(parts) > 0 {
			item = parts[0]
		}
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		name, value, hasValue := strings.Cut(item, "=")
		name = strings.ToLower(strings.TrimSpace(name))
		value = strings.TrimSpace(value)
		if hasValue {
			value = unquote(value)
		}
		value = strings.ToLower(value)
		switch Preference(name) {
		case RespondAsync:
			if value == "" {
				p.RespondAsync = true
			}
		case Wait:
			seconds, err := strconv.ParseInt(value, 10, 64)
			if err == nil && seconds >= 0 && seconds <= maxWholeWaitSeconds+1 {
				if seconds > maxWholeWaitSeconds {
					p.Wait = time.Duration(math.MaxInt64)
				} else {
					p.Wait = time.Duration(seconds) * time.Second
				}
				p.HasWait = true
			}
		case Handling:
			if value == HandlingStrict || value == HandlingLenient {
				p.Handling = value
			}
		case Return:
			if value == ReturnMinimal || value == ReturnRepresentation {
				p.Return = value
			}
		}
	}
	return p
}

const maxWholeWaitSeconds = int64(math.MaxInt64 / int64(time.Second))

// splitOutsideQuotes splits value on separator bytes that are not inside a
// quoted string.
func splitOutsideQuotes(value string, separator byte) []string {
	var parts []string
	start := 0
	quoted := false
	escaped := false
	for i := 0; i < len(value); i++ {
		switch c := value[i]; {
		case escaped:
			escaped = false
		case quoted && c == '\\':
			escaped = true
		case c == '"':
			quoted = !quoted
		case c == separator && !quoted:
			parts = append(parts, value[start:i])
			start = i + 1
		}
	}
	return append(parts, value[start:])
}

// unquote removes double quotes and backslash escapes from a quoted value.
func unquote(value string) string {
	if len(value) < 2 || value[0] != '"' || value[len(value)-1] != '"' {
		return value
	}
	if unquoted, err := strconv.Unquote(value); err == nil {
		return unquoted
	}
	return value[1 : len(value)-1]
}
