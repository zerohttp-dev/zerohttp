package bind

import (
	"io"
	"math"
)

// RequestBody wraps an HTTP request body so the JSON binder can verify that
// the body ends after the decoded value. It records how many bytes have been
// read and reports the declared number of unread bytes through Len.
type RequestBody struct {
	reader io.Reader
	length int64
	read   int64
}

// NewRequestBody wraps reader with its declared Content-Length. A negative
// length means the body size is unknown, as with a chunked request body.
func NewRequestBody(reader io.Reader, contentLength int64) *RequestBody {
	return &RequestBody{reader: reader, length: contentLength}
}

// Read reads from the underlying body and records the bytes consumed.
func (b *RequestBody) Read(p []byte) (int, error) {
	n, err := b.reader.Read(p)
	b.read += int64(n)
	return n, err
}

// Len reports the declared number of unread bytes, clamped to the maximum int.
// It returns -1 when the body length is unknown.
func (b *RequestBody) Len() int {
	if b.length < 0 {
		return -1
	}
	remaining := b.length - b.read
	if remaining <= 0 {
		return 0
	}
	if remaining > math.MaxInt {
		return math.MaxInt
	}
	return int(remaining)
}

// UnknownLength reports whether the body size is unknown. The JSON binder
// reads such a body to EOF to detect trailing data beyond its read-ahead
// buffer.
func (b *RequestBody) UnknownLength() bool {
	return b.length < 0
}
