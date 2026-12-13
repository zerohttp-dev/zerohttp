package websocket

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"reflect"
	"slices"
)

// Connection represents a WebSocket connection.
// This is a minimal interface that can be implemented by wrapping
// any WebSocket library (e.g., gorilla/websocket, nhooyr/websocket).
// Implementations should honor the context passed to ReadMessage and
// WriteMessage and return promptly when it is canceled.
type Connection interface {
	// ReadMessage reads a message from the connection.
	// It blocks until a message arrives, the context is canceled, or the
	// connection fails.
	ReadMessage(ctx context.Context) (MessageType, []byte, error)

	// WriteMessage writes a message to the connection.
	// It returns when the message is written, the context is canceled, or the
	// connection fails.
	WriteMessage(ctx context.Context, messageType MessageType, data []byte) error

	// SetReadLimit sets the maximum size in bytes of a message read from the
	// peer. ReadMessage rejects a larger message, closes the connection with
	// CloseMessageTooBig, and returns the close error. A zero or negative
	// limit disables the check. Implementations may set a default limit.
	//
	// Set a positive limit before serving untrusted peers so a single frame
	// cannot exhaust memory.
	SetReadLimit(limit int64)

	// Close sends a close frame when the implementation supports it and then
	// closes the connection.
	Close() error

	// RemoteAddr returns the remote network address.
	RemoteAddr() net.Addr
}

// Upgrader handles upgrading HTTP connections to WebSocket.
// Users provide their own implementation using their preferred WebSocket library.
type Upgrader interface {
	// Upgrade upgrades the HTTP connection to WebSocket.
	// The implementation is responsible for the RFC 6455 handshake
	// and returning a Connection.
	Upgrade(w http.ResponseWriter, r *http.Request) (Connection, error)
}

// CloseCode represents a WebSocket close code as defined in RFC 6455.
type CloseCode int

// WebSocket close code constants.
const (
	CloseNormalClosure           CloseCode = 1000
	CloseGoingAway               CloseCode = 1001
	CloseProtocolError           CloseCode = 1002
	CloseUnsupportedData         CloseCode = 1003
	CloseNoStatusReceived        CloseCode = 1005
	CloseAbnormalClosure         CloseCode = 1006
	CloseInvalidFramePayloadData CloseCode = 1007
	ClosePolicyViolation         CloseCode = 1008
	CloseMessageTooBig           CloseCode = 1009
	CloseMandatoryExtension      CloseCode = 1010
	CloseInternalServerErr       CloseCode = 1011
	CloseServiceRestart          CloseCode = 1012
	CloseTryAgainLater           CloseCode = 1013
	CloseBadGateway              CloseCode = 1014
	CloseTLSHandshake            CloseCode = 1015
)

// CloseError represents a WebSocket close error.
type CloseError struct {
	Code   CloseCode
	Reason string
}

// Error implements the error interface.
func (e *CloseError) Error() string {
	if e.Reason != "" {
		return fmt.Sprintf("websocket: close %d %s", e.Code, e.Reason)
	}
	return fmt.Sprintf("websocket: close %d", e.Code)
}

// MessageType represents the type of WebSocket message.
type MessageType int

// WebSocket message type constants as defined in RFC 6455.
const (
	TextMessage   MessageType = 1
	BinaryMessage MessageType = 2
	CloseMessage  MessageType = 8
	PingMessage   MessageType = 9
	PongMessage   MessageType = 10
)

// CloseCodeFromError returns the close code carried by err and reports
// whether err is a WebSocket close error. It recognizes zerohttp's
// [CloseError], errors with a CloseCode() int method, and struct errors with
// an integer Code field, such as gorilla/websocket.CloseError. Wrapped errors
// are unwrapped.
func CloseCodeFromError(err error) (CloseCode, bool) {
	if err == nil {
		return 0, false
	}

	if ce, ok := errors.AsType[*CloseError](err); ok {
		return ce.Code, true
	}

	for e := err; e != nil; e = errors.Unwrap(e) {
		if code, ok := closeCodeFromValue(e); ok {
			return code, true
		}
	}
	return 0, false
}

// closeCodeFromValue extracts a close code from a single error value.
func closeCodeFromValue(err error) (CloseCode, bool) {
	if cc, ok := err.(interface{ CloseCode() int }); ok {
		code := CloseCode(cc.CloseCode())
		if validCloseCode(code) {
			return code, true
		}
		return 0, false
	}

	v := reflect.ValueOf(err)
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return 0, false
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return 0, false
	}

	f := v.FieldByName("Code")
	if !f.IsValid() {
		return 0, false
	}

	var code CloseCode
	switch f.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		code = CloseCode(f.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		u := f.Uint()
		if u > uint64(math.MaxInt) {
			return 0, false
		}
		code = CloseCode(int(u))
	default:
		return 0, false
	}
	if !validCloseCode(code) {
		return 0, false
	}
	return code, true
}

// validCloseCode reports whether code is in the RFC 6455 close code range.
func validCloseCode(code CloseCode) bool {
	return code >= 1000 && code <= 4999
}

// IsCloseError returns true if the error is a WebSocket close error
// with one of the specified codes.
func IsCloseError(err error, codes ...CloseCode) bool {
	code, ok := CloseCodeFromError(err)
	return ok && slices.Contains(codes, code)
}

// IsUnexpectedCloseError returns true if the error is a close error
// with a code not in the expected list.
func IsUnexpectedCloseError(err error, expectedCodes ...CloseCode) bool {
	code, ok := CloseCodeFromError(err)
	return ok && !slices.Contains(expectedCodes, code)
}
