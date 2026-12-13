package cache

import (
	"context"
	"errors"
	"time"
)

// errInvalidEpochRecord reports a stored epoch record that cannot be decoded.
var errInvalidEpochRecord = errors.New("cache: invalid epoch record")

// readEpoch returns the shared invalidation token for base. It returns the
// default epoch when no invalidation has written one yet. Every metadata and
// variant key is scoped by this token, so writing a new token makes entries
// written under the previous token unreachable without enumerating them.
func readEpoch(ctx context.Context, store Store, base string) (string, error) {
	record, found, err := store.Get(ctx, epochCacheKey(base))
	if err != nil {
		return "", err
	}
	if !found {
		return defaultCacheEpoch, nil
	}
	token, ok := recordEpoch(record)
	if !ok {
		return "", errInvalidEpochRecord
	}
	return token, nil
}

// rotateEpoch writes a new shared invalidation token for base with the given
// TTL and removes the metadata record written under the previous token.
// Entries written under the previous token are unreachable even if they remain
// in storage; deleting the metadata record lets the store reclaim it sooner.
// The TTL bounds markers written for URLs that have nothing cached. It only
// needs to outlive an in-flight fill: when the marker expires, entries under
// it become unreachable and are refetched, which is safe because their
// metadata record was deleted when the marker was written.
func rotateEpoch(ctx context.Context, store Store, base string, ttl time.Duration) (string, error) {
	old, readErr := readEpoch(ctx, store, base)
	token, err := newCacheNamespace()
	if err != nil {
		return "", err
	}
	if err := store.Set(ctx, epochCacheKey(base), newEpochRecord(token), ttl); err != nil {
		return "", err
	}
	// Best effort. An in-flight fill that recreates this metadata record after
	// the delete is discarded by its epoch recheck, and the old keys are
	// unreachable under the new token either way. When the previous token
	// cannot be read (a corrupt record or a transient read error), there is no
	// known metadata record to remove; the new token still invalidates every
	// entry.
	if readErr == nil {
		_ = store.Delete(ctx, metaCacheKey(epochScopedBase(base, old)))
	}
	return token, nil
}
