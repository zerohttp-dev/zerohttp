package cache

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

// Invalidate makes every stored Vary variant for u unreachable by deleting the
// URL's metadata record. Variant keys include a namespace stored in that
// record, so they cannot be served again even though they remain in storage
// until their TTL or store eviction removes them.
//
// The URL must be absolute and its host, path, and query must match the
// incoming request. Invalidating a URL that was never cached is a no-op.
func Invalidate(ctx context.Context, store Store, u *url.URL) error {
	if store == nil {
		return errors.New("cache: invalidate requires a store")
	}
	if u == nil || u.Scheme == "" || u.Host == "" {
		return errors.New("cache: invalidate requires an absolute URL")
	}

	target := *u
	if target.Path == "" {
		target.Path = "/"
	}

	r := &http.Request{
		Method: http.MethodGet,
		Host:   target.Host,
		URL:    &target,
	}
	if err := invalidateBase(ctx, store, getBaseCacheKey(r)); err != nil {
		return fmt.Errorf("cache: invalidate %s: %w", target.Redacted(), err)
	}
	return nil
}

// invalidateBase deletes the metadata record for base. Every variant key
// includes the namespace stored in that record, so removing the record makes
// all variants unreachable without enumerating them.
func invalidateBase(ctx context.Context, store Store, base string) error {
	return store.Delete(ctx, metaCacheKey(base))
}
