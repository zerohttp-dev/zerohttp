package mwutil

import (
	"context"
	"sync/atomic"
)

// HeadBodyCapture lets an outer body validator receive the bytes a HEAD
// handler writes through inner middleware without sending them to the client.
// The outer writer enables capture while it can buffer the representation and
// disables it when it commits without generating a body validator.
type HeadBodyCapture struct {
	active atomic.Bool
}

// NewHeadBodyCapture creates per-request HEAD body capture state.
func NewHeadBodyCapture() *HeadBodyCapture {
	return &HeadBodyCapture{}
}

// SetActive enables or disables HEAD body delivery.
func (c *HeadBodyCapture) SetActive(active bool) {
	if c != nil {
		c.active.Store(active)
	}
}

// Active reports whether inner middleware should deliver HEAD body bytes to
// the outer writer for validation.
func (c *HeadBodyCapture) Active() bool {
	return c != nil && c.active.Load()
}

type headBodyCaptureKey struct{}

// WithHeadBodyCapture records the per-request HEAD body capture state.
func WithHeadBodyCapture(ctx context.Context, capture *HeadBodyCapture) context.Context {
	return context.WithValue(ctx, headBodyCaptureKey{}, capture)
}

// HeadBodyCaptureFromContext returns the HEAD body capture state, if any.
func HeadBodyCaptureFromContext(ctx context.Context) *HeadBodyCapture {
	capture, _ := ctx.Value(headBodyCaptureKey{}).(*HeadBodyCapture)
	return capture
}
