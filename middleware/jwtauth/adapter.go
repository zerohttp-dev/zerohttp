package jwtauth

import (
	"context"
	"fmt"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/storage"
)

// ErrAtomicConsumeNotSupported is returned when a storage backend cannot
// atomically claim a token identifier. It wraps storage.ErrClaimNotSupported.
var ErrAtomicConsumeNotSupported = fmt.Errorf("jwtauth: %w", storage.ErrClaimNotSupported)

// StorageAdapter implements Revoker and Consumer on top of a
// storage.Storage backend. Revocation markers are keyed by claims, so the
// adapter can be embedded directly in a Store implementation.
//
// The backend must implement storage.Claimer. Consume uses Claim, which makes
// single-use consumption atomic across concurrent callers and processes
// without a lock. Revoke and IsRevoked use the ordinary Set and Get
// operations.
//
// The adapter does not close the backend. The caller that created the backend
// owns it and can share it with cache and idempotency.
//
// Example:
//
//	redisStorage := redisstorage.New(redisClient)
//	revocations, err := jwtauth.NewStorageAdapter(redisStorage)
//	if err != nil {
//	    log.Fatal(err)
//	}
//
//	type myStore struct {
//	    *jwtauth.StorageAdapter
//	    // validation and generation fields
//	}
type StorageAdapter struct {
	storage       storage.Storage
	claimer       storage.Claimer
	keyPrefix     string
	keyFunc       func(claims map[string]any) string
	revocationTTL time.Duration
}

// StorageAdapterConfig configures the StorageAdapter.
type StorageAdapterConfig struct {
	// KeyPrefix is prepended to revocation keys.
	// Default: "jwt:revoke:"
	KeyPrefix string

	// KeyFunc derives the revocation key from the token claims. It must
	// return a non-empty key that uniquely identifies the token. When it
	// returns an empty key, Revoke and IsRevoked are no-ops and Consume
	// returns ErrTokenNotConsumable.
	// Default: the jti claim.
	KeyFunc func(claims map[string]any) string

	// RevocationTTL bounds a marker when the token has no usable exp claim.
	// Tokens with an exp claim are revoked for their remaining lifetime, and
	// already-expired tokens are not stored.
	// Default: 7 days.
	RevocationTTL time.Duration
}

// DefaultStorageAdapterConfig returns the default configuration for StorageAdapter.
func DefaultStorageAdapterConfig() StorageAdapterConfig {
	return StorageAdapterConfig{
		KeyPrefix:     "jwt:revoke:",
		KeyFunc:       defaultRevocationKey,
		RevocationTTL: 7 * 24 * time.Hour,
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
func (c StorageAdapterConfig) withDefaults() StorageAdapterConfig {
	d := DefaultStorageAdapterConfig()
	if c.KeyPrefix != "" {
		d.KeyPrefix = c.KeyPrefix
	}
	if c.KeyFunc != nil {
		d.KeyFunc = c.KeyFunc
	}
	if c.RevocationTTL > 0 {
		d.RevocationTTL = c.RevocationTTL
	}
	return d
}

// defaultRevocationKey uses the jti claim, which is unique per token.
func defaultRevocationKey(claims map[string]any) string {
	return GetJTI(claims)
}

// NewStorageAdapter creates a StorageAdapter from a storage.Storage.
//
// The backend must implement storage.Claimer. It returns
// ErrAtomicConsumeNotSupported when it does not, so a store that cannot
// enforce single-use consumption is rejected before the first request.
//
// The adapter does not close the backend. The caller that created the backend
// owns it and can share it with cache and idempotency.
func NewStorageAdapter(s storage.Storage, cfg ...StorageAdapterConfig) (*StorageAdapter, error) {
	if s == nil {
		return nil, storage.ErrNilStorage
	}
	claimer, ok := s.(storage.Claimer)
	if !ok {
		return nil, ErrAtomicConsumeNotSupported
	}

	c := DefaultStorageAdapterConfig()
	if user, ok := zconfig.SingleConfig("jwtauth.NewStorageAdapter", cfg); ok {
		c = user.withDefaults()
	}

	return &StorageAdapter{
		storage:       s,
		claimer:       claimer,
		keyPrefix:     c.KeyPrefix,
		keyFunc:       c.KeyFunc,
		revocationTTL: c.RevocationTTL,
	}, nil
}

// revocationKey returns the storage key for the token, or an empty string when
// the claims do not identify a token.
func (a *StorageAdapter) revocationKey(claims map[string]any) string {
	key := a.keyFunc(claims)
	if key == "" {
		return ""
	}
	return a.keyPrefix + key
}

// revocationTTLFor returns the marker lifetime for the claims. The second
// result is false for already-expired tokens, which do not need a marker.
func (a *StorageAdapter) revocationTTLFor(claims map[string]any) (time.Duration, bool) {
	if exp := expirationFromClaims(claims); !exp.IsZero() {
		ttl := time.Until(exp)
		return ttl, ttl > 0
	}
	return a.revocationTTL, a.revocationTTL > 0
}

// Revoke stores a revocation marker for the token identified by claims.
// Claims without a usable key are ignored. The marker lives for the token's
// remaining lifetime, or RevocationTTL when the token has no exp.
func (a *StorageAdapter) Revoke(ctx context.Context, claims map[string]any) error {
	key := a.revocationKey(claims)
	if key == "" {
		return nil
	}
	ttl, ok := a.revocationTTLFor(claims)
	if !ok {
		return nil
	}
	if err := a.storage.Set(ctx, key, []byte("1"), ttl); err != nil {
		return fmt.Errorf("failed to revoke token: %w", err)
	}
	return nil
}

// IsRevoked reports whether a revocation marker exists for the token.
func (a *StorageAdapter) IsRevoked(ctx context.Context, claims map[string]any) (bool, error) {
	key := a.revocationKey(claims)
	if key == "" {
		return false, nil
	}
	_, found, err := a.storage.Get(ctx, key)
	if err != nil {
		return false, fmt.Errorf("failed to check token revocation: %w", err)
	}
	return found, nil
}

// Consume atomically claims the token identified by claims. It returns true
// only for the caller that created the marker, so concurrent refreshes cannot
// both rotate the same token. Claims without a usable key or exp return
// ErrTokenNotConsumable.
func (a *StorageAdapter) Consume(ctx context.Context, claims map[string]any) (bool, error) {
	key := a.revocationKey(claims)
	exp := expirationFromClaims(claims)
	if key == "" || exp.IsZero() {
		return false, ErrTokenNotConsumable
	}
	ttl := time.Until(exp)
	if ttl <= 0 {
		return false, nil
	}
	claimed, err := a.claimer.Claim(ctx, key, []byte("1"), ttl)
	if err != nil {
		return false, fmt.Errorf("failed to consume token: %w", err)
	}
	return claimed, nil
}

var (
	_ Revoker  = (*StorageAdapter)(nil)
	_ Consumer = (*StorageAdapter)(nil)
)
