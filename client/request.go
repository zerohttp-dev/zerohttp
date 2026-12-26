package client

import (
	"context"
	"encoding"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"
)

// Request describes an HTTP request for [Client.Do].
//
// Path is the request path relative to the client base URL. It is treated as
// a raw URL path, so path parameters must be escaped with [PathParam].
// BaseURL overrides the client base URL for this request when non-empty.
// Security lists alternative requirements for this operation; nil uses the
// client's global authentication and an empty list means no authentication.
// Query, RawQuery, Header, and Cookies carry operation parameters supplied by
// the caller. RawQuery is appended without re-encoding, for parameters that
// allow reserved characters. JSON, when non-nil, is marshaled as the request
// body; Body is used as-is when JSON is nil, and BodyReader streams the body
// when both are nil.
type Request struct {
	Method      string
	Path        string
	BaseURL     string
	Query       url.Values
	RawQuery    string
	Security    [][]SecurityScheme
	Header      http.Header
	Cookies     []*http.Cookie
	JSON        any
	Body        []byte
	BodyReader  io.Reader
	ContentType string
	Accept      string
	// AllowNotModified treats a 304 Not Modified response as a successful
	// response for conditional requests. Generated clients set it when the
	// operation documents a 304 response.
	AllowNotModified bool
	// ErrorDecoder, when set, decodes a non-2xx response into a typed error.
	// Generated clients set it; applications rarely need to.
	ErrorDecoder ErrorDecoder
}

// RequestEditor may modify an outgoing HTTP request after the client has
// applied its own headers, authentication, and cookies. Editors run in the
// order they were configured and may return an error to abort the request.
type RequestEditor func(context.Context, *http.Request) error

// ResponseEditor may inspect a response after it has been read. The response
// body is a fresh reader over the received bytes; consuming it does not affect
// decoding. Editors run in the order they were configured and may return an
// error to abort the operation.
type ResponseEditor func(context.Context, *http.Response) error

// PathParam renders v as one escaped URL path segment. Dot-only values are
// percent-encoded so URL normalization cannot consume them.
func PathParam(v any) string {
	value := Value(v)
	switch value {
	case ".", "..":
		return strings.ReplaceAll(value, ".", "%2E")
	}
	return url.PathEscape(value)
}

// Value renders v for use in a path, query, header, or cookie parameter.
//
// Strings are returned unchanged, [time.Time] uses RFC 3339 with nanoseconds,
// byte slices use standard base64, and types implementing
// [encoding.TextMarshaler] use their text form. Other types implementing
// [fmt.Stringer] use String. A non-nil pointer to any other type is
// dereferenced; a nil value renders as an empty string.
func Value(v any) string {
	if v == nil {
		return ""
	}

	value := reflect.ValueOf(v)
	if value.Kind() == reflect.Pointer && value.IsNil() {
		return ""
	}

	switch typed := v.(type) {
	case string:
		return typed
	case []byte:
		return base64.StdEncoding.EncodeToString(typed)
	case time.Time:
		return typed.Format(time.RFC3339Nano)
	case encoding.TextMarshaler:
		if text, err := typed.MarshalText(); err == nil {
			return string(text)
		}
	case fmt.Stringer:
		return typed.String()
	}

	if value.Kind() == reflect.Pointer {
		return Value(value.Elem().Interface())
	}

	// Generated clients use defined types for component schemas. Handle the
	// underlying byte slice and time.Time shapes so those types keep the same
	// encoding as their built-in counterparts.
	if value.Kind() == reflect.Slice && value.Type().Elem().Kind() == reflect.Uint8 {
		return base64.StdEncoding.EncodeToString(value.Bytes())
	}
	timeType := reflect.TypeFor[time.Time]()
	if value.Type().ConvertibleTo(timeType) {
		return value.Convert(timeType).Interface().(time.Time).Format(time.RFC3339Nano)
	}

	return fmt.Sprint(v)
}

// JoinValues renders each value with [Value] and joins the results with
// commas. It is used for array parameters serialized in the simple style.
func JoinValues[S ~[]E, E any](values S) string {
	if len(values) == 0 {
		return ""
	}
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = Value(value)
	}

	return strings.Join(parts, ",")
}
