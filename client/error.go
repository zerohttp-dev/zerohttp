package client

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"
)

// Error is returned for non-2xx responses. Problem is always non-nil: when the
// response does not contain a valid Problem Details document, Problem falls
// back to the HTTP status text and the response body.
type Error struct {
	StatusCode int
	Header     http.Header
	Problem    *Problem
	Body       []byte
	Request    *http.Request
}

// ErrorDecoder decodes a non-2xx response into a typed error. Generated
// clients implement it to expose documented error bodies and statuses;
// applications rarely implement it directly.
type ErrorDecoder interface {
	error
	DecodeError(base *Error) error
}

// Error implements error.
func (e *Error) Error() string {
	if e == nil {
		return "client: HTTP error"
	}
	if e.Problem != nil {
		if e.Problem.Detail != "" {
			return e.Problem.Detail
		}
		if e.Problem.Title != "" {
			return e.Problem.Title
		}
	}
	if text := http.StatusText(e.StatusCode); text != "" {
		return fmt.Sprintf("%s (%d)", text, e.StatusCode)
	}

	return fmt.Sprintf("client: HTTP status %d", e.StatusCode)
}

// IsStatus reports whether the response status is code.
func (e *Error) IsStatus(code int) bool {
	return e != nil && e.StatusCode == code
}

// FieldErrors returns validation errors grouped by field. It returns nil when
// the Problem Details document has no errors member.
func (e *Error) FieldErrors() map[string][]string {
	if e == nil || e.Problem == nil {
		return nil
	}

	return e.Problem.FieldErrors()
}

// Problem is an RFC 9457 Problem Details document as returned by zerohttp.
//
// Extension members are preserved in Extensions. Validation errors are decoded
// into Errors from either the zerohttp array form or a map of field names to
// messages.
type Problem struct {
	Type       string
	Title      string
	Status     int
	Detail     string
	Instance   string
	Errors     []FieldError
	Extensions map[string]any
}

// FieldError is one validation failure from a Problem Details errors member.
type FieldError struct {
	Detail  string `json:"detail"`
	Pointer string `json:"pointer,omitempty"`
	Field   string `json:"field,omitempty"`
}

// UnmarshalJSON decodes a Problem Details document, preserving extension
// members and accepting both supported shapes of the errors member.
func (p *Problem) UnmarshalJSON(data []byte) error {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(data, &members); err != nil {
		return err
	}

	var decoded Problem
	for name, raw := range members {
		switch name {
		case "type":
			if err := json.Unmarshal(raw, &decoded.Type); err != nil {
				return fmt.Errorf("problem type: %w", err)
			}
		case "title":
			if err := json.Unmarshal(raw, &decoded.Title); err != nil {
				return fmt.Errorf("problem title: %w", err)
			}
		case "status":
			if err := json.Unmarshal(raw, &decoded.Status); err != nil {
				return fmt.Errorf("problem status: %w", err)
			}
		case "detail":
			if err := json.Unmarshal(raw, &decoded.Detail); err != nil {
				return fmt.Errorf("problem detail: %w", err)
			}
		case "instance":
			if err := json.Unmarshal(raw, &decoded.Instance); err != nil {
				return fmt.Errorf("problem instance: %w", err)
			}
		case "errors":
			if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
				continue
			}
			decoded.Errors = decodeFieldErrors(raw)
			if decoded.Errors == nil {
				if decoded.Extensions == nil {
					decoded.Extensions = make(map[string]any)
				}
				var value any
				if err := json.Unmarshal(raw, &value); err != nil {
					return fmt.Errorf("problem errors: %w", err)
				}
				decoded.Extensions[name] = value
			}
		default:
			if decoded.Extensions == nil {
				decoded.Extensions = make(map[string]any)
			}
			var value any
			if err := json.Unmarshal(raw, &value); err != nil {
				return fmt.Errorf("problem extension %q: %w", name, err)
			}
			decoded.Extensions[name] = value
		}
	}

	*p = decoded

	return nil
}

// MarshalJSON encodes the Problem Details document, including extensions and
// validation errors.
func (p Problem) MarshalJSON() ([]byte, error) {
	members := make(map[string]any, len(p.Extensions)+6)
	for name, value := range p.Extensions {
		switch name {
		case "type", "title", "status", "detail", "instance", "errors":
			// Reserved members are written from the typed fields.
		default:
			members[name] = value
		}
	}
	if p.Type != "" {
		members["type"] = p.Type
	}
	if p.Title != "" {
		members["title"] = p.Title
	}
	if p.Status != 0 {
		members["status"] = p.Status
	}
	if p.Detail != "" {
		members["detail"] = p.Detail
	}
	if p.Instance != "" {
		members["instance"] = p.Instance
	}
	if len(p.Errors) > 0 {
		members["errors"] = p.Errors
	} else if value, ok := p.Extensions["errors"]; ok {
		members["errors"] = value
	}

	return json.Marshal(members)
}

// FieldErrors returns validation errors grouped by field, falling back to the
// JSON pointer or an empty field name when no field is present.
func (p *Problem) FieldErrors() map[string][]string {
	if p == nil || len(p.Errors) == 0 {
		return nil
	}
	grouped := make(map[string][]string)
	for _, fieldErr := range p.Errors {
		key := fieldErr.Field
		if key == "" {
			key = fieldErr.Pointer
		}
		grouped[key] = append(grouped[key], fieldErr.Detail)
	}

	return grouped
}

func decodeFieldErrors(raw json.RawMessage) []FieldError {
	var list []FieldError
	if err := json.Unmarshal(raw, &list); err == nil {
		return list
	}

	var grouped map[string][]string
	if err := json.Unmarshal(raw, &grouped); err != nil {
		return nil
	}
	keys := make([]string, 0, len(grouped))
	for key := range grouped {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	list = make([]FieldError, 0, len(grouped))
	for _, key := range keys {
		for _, detail := range grouped[key] {
			list = append(list, FieldError{Field: key, Detail: detail})
		}
	}

	return list
}

// DecodeError is returned when a successful response cannot be decoded.
type DecodeError struct {
	StatusCode  int
	ContentType string
	Body        []byte
	Err         error
}

// Error implements error.
func (e *DecodeError) Error() string {
	if e == nil {
		return "client: response decode error"
	}
	if e.Err != nil {
		return fmt.Sprintf("client: decode response: %v", e.Err)
	}

	return "client: decode response"
}

// Unwrap returns the underlying decoding error.
func (e *DecodeError) Unwrap() error {
	if e == nil {
		return nil
	}

	return e.Err
}

func decodeProblem(status int, contentType string, body []byte) *Problem {
	fallback := &Problem{Title: http.StatusText(status), Status: status}
	if status == 0 {
		fallback.Status = http.StatusInternalServerError
	}
	if fallback.Title == "" {
		fallback.Title = "Request failed"
	}
	if len(body) == 0 {
		return fallback
	}
	if !isJSONContentType(contentType) {
		fallback.Detail = truncateBody(body)
		return fallback
	}

	var decoded Problem
	if err := json.Unmarshal(body, &decoded); err != nil {
		fallback.Detail = truncateBody(body)
		return fallback
	}
	if decoded.Status == 0 {
		decoded.Status = status
	}
	if decoded.Title == "" {
		decoded.Title = fallback.Title
	}

	return &decoded
}

func isJSONContentType(contentType string) bool {
	if contentType == "" {
		return true
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		mediaType = contentType
	}
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))

	return mediaType == "application/json" ||
		mediaType == "application/problem+json" ||
		strings.HasSuffix(mediaType, "+json")
}

func truncateBody(body []byte) string {
	const maxDetail = 512
	text := strings.TrimSpace(string(body))
	if len(text) <= maxDetail {
		return text
	}
	text = text[:maxDetail]
	for len(text) > 0 && !utf8.ValidString(text) {
		text = text[:len(text)-1]
	}

	return text + "..."
}

func isUnauthorizedProblem(err error) bool {
	var apiErr *Error
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusUnauthorized
}
