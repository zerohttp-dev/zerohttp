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
// invalid preferences are ignored.
func Parse(header string) Preferences {
	var p Preferences
	for item := range strings.SplitSeq(header, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		name, value, _ := strings.Cut(item, "=")
		name = strings.ToLower(strings.TrimSpace(name))
		value = strings.ToLower(strings.TrimSpace(value))
		switch Preference(name) {
		case RespondAsync:
			if value == "" {
				p.RespondAsync = true
			}
		case Wait:
			seconds, err := strconv.ParseInt(value, 10, 64)
			if err == nil && seconds >= 0 && seconds <= math.MaxInt64/int64(time.Second) {
				p.Wait = time.Duration(seconds) * time.Second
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
