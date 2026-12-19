package cache

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"
)

// Invalidate makes every stored Vary variant for u unreachable by writing a new
// shared invalidation epoch. Variant keys include the epoch, so entries written
// before the call cannot be served again even though they remain in storage
// until their TTL or store eviction removes them.
//
// The URL must be absolute and its scheme, host, path, and query must match the
// incoming request. The URL scheme selects the HTTP or HTTPS entries and must
// match the transport that served the request. Behind a TLS-terminating proxy
// the application sees plaintext requests, so pass an http URL; use https only
// when TLS terminates in this process. A scheme that does not match writes an
// epoch for the other namespace and returns nil without invalidating the entry
// that is being served. Invalidating a URL that was never cached writes an epoch
// record that expires after an hour.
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

	if _, err := rotateEpoch(ctx, store, baseCacheKeyForURL(&target), time.Hour, time.Now()); err != nil {
		return fmt.Errorf("cache: invalidate %s: %w", target.Redacted(), err)
	}
	return nil
}
