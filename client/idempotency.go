package client

import "uuid"

// NewIdempotencyKey returns a random RFC 9562 version 4 UUID suitable for the
// Idempotency-Key request header.
func NewIdempotencyKey() string {
	return uuid.NewV4().String()
}
