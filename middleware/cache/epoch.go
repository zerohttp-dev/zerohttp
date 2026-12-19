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
func rotateEpoch(ctx context.Context, store Store, base string, ttl time.Duration, now time.Time) (string, error) {
	old, readErr := readEpoch(ctx, store, base)
	token, err := newCacheNamespace()
	if err != nil {
		return "", err
	}
	if err := store.Set(ctx, epochCacheKey(base), newEpochRecord(token, now), ttl); err != nil {
		return "", err
	}

	// Remove the metadata record for the previous token. Also always remove
	// the metadata record for the default epoch: that is the token readers
	// fall back to when the epoch record expires or is evicted, so leaving it
	// behind would let pre-invalidation entries become reachable again. A
	// delete failure is returned instead of ignored.
	epochs := []string{defaultCacheEpoch}
	if readErr == nil && old != defaultCacheEpoch {
		epochs = append(epochs, old)
	}
	var deleteErrs []error
	for _, epoch := range epochs {
		if err := store.Delete(ctx, metaCacheKey(epochScopedBase(base, epoch))); err != nil {
			deleteErrs = append(deleteErrs, err)
		}
	}
	if len(deleteErrs) > 0 {
		return token, errors.Join(deleteErrs...)
	}
	return token, nil
}
