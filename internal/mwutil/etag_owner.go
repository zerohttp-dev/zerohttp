package mwutil

import (
	"context"
	"crypto/md5" //nolint:gosec // ETag algorithms include MD5
	"encoding/hex"
	"hash/fnv"
	"strconv"
	"sync"
)

// ETagOwnerConfig carries the read-only validator configuration static
// handlers need to decide whether the ETag middleware can generate a validator
// for their response.
type ETagOwnerConfig struct {
	MaxBufferSize    int64
	SkipStatusCodes  map[int]struct{}
	SkipContentTypes map[string]struct{}
	Algorithm        string
	Weak             bool
	ForcedWeak       bool
	Precomputed      bool
}

// ETagOwner is the per-request state shared between an ETag middleware and
// inner handlers. The static handler publishes its identity file validator on
// the shared state instead of a response header that inner middleware could
// cache or expose.
type ETagOwner struct {
	ETagOwnerConfig
	mu              sync.Mutex
	staticValidator string
}

// NewETagOwner creates per-request ETag ownership state from cfg.
func NewETagOwner(cfg ETagOwnerConfig) *ETagOwner {
	return &ETagOwner{ETagOwnerConfig: cfg}
}

// SetStaticValidator records the identity validator for a buffered static
// response.
func (o *ETagOwner) SetStaticValidator(tag string) {
	if o == nil || tag == "" {
		return
	}
	o.mu.Lock()
	o.staticValidator = tag
	o.mu.Unlock()
}

// StaticValidator returns the identity validator recorded by the static
// handler without consuming it.
func (o *ETagOwner) StaticValidator() string {
	if o == nil {
		return ""
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.staticValidator
}

// TakeStaticValidator returns and clears the identity validator recorded by
// the static handler.
func (o *ETagOwner) TakeStaticValidator() string {
	if o == nil {
		return ""
	}
	o.mu.Lock()
	tag := o.staticValidator
	o.staticValidator = ""
	o.mu.Unlock()
	return tag
}

type etagOwnerKey struct{}

// WithETagOwner marks ctx as having an ETag middleware that owns response
// validation for the request.
func WithETagOwner(ctx context.Context, owner *ETagOwner) context.Context {
	return context.WithValue(ctx, etagOwnerKey{}, owner)
}

// ETagOwnerFromContext returns the per-request ETag ownership state.
func ETagOwnerFromContext(ctx context.Context) (*ETagOwner, bool) {
	owner, ok := ctx.Value(etagOwnerKey{}).(*ETagOwner)
	return owner, ok && owner != nil
}

// ETagOwnerConfigFromContext returns the ETag owner configuration and whether
// an ETag middleware owns validation for the request.
func ETagOwnerConfigFromContext(ctx context.Context) (ETagOwnerConfig, bool) {
	owner, ok := ETagOwnerFromContext(ctx)
	if !ok {
		return ETagOwnerConfig{}, false
	}
	return owner.ETagOwnerConfig, true
}

type compressionActiveKey struct{}

// WithCompressionActive marks ctx as passing through compression middleware.
func WithCompressionActive(ctx context.Context) context.Context {
	return context.WithValue(ctx, compressionActiveKey{}, true)
}

// CompressionActive reports whether compression middleware is active in the
// request chain.
func CompressionActive(ctx context.Context) bool {
	active, _ := ctx.Value(compressionActiveKey{}).(bool)
	return active
}

// StaticCodingETag derives the weak validator for a static representation
// from its identity validator and content coding.
func StaticCodingETag(identityTag, encoding, algorithm string) string {
	if algorithm == "md5" {
		h := md5.New() //nolint:gosec // ETag algorithms include MD5
		_, _ = h.Write([]byte(identityTag))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(encoding))
		return `W/"` + hex.EncodeToString(h.Sum(nil)) + `"`
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(identityTag))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(encoding))
	return `W/"` + strconv.FormatUint(h.Sum64(), 16) + `"`
}
