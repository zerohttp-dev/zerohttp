package fixture

import (
	"context"
	"sync"
	"time"

	"go.zerohttp.dev/zerohttp/v2/middleware/cache"
	"go.zerohttp.dev/zerohttp/v2/middleware/idempotency"
	"go.zerohttp.dev/zerohttp/v2/middleware/ratelimit"
	"go.zerohttp.dev/zerohttp/v2/storage"
)

// resetStore is a cache store whose contents can be dropped between cases.
type resetStore struct {
	mu      sync.RWMutex
	inner   cache.Store
	options cache.MemoryStoreOptions
}

func newResetStore() *resetStore {
	return newResetStoreWithOptions(cache.MemoryStoreOptions{MaxEntries: cache.DefaultMaxEntries})
}

func newResetStoreWithOptions(options cache.MemoryStoreOptions) *resetStore {
	return &resetStore{
		inner:   cache.NewMemoryStoreWithOptions(options),
		options: options,
	}
}

func (s *resetStore) Get(ctx context.Context, key string) (cache.Record, bool, error) {
	s.mu.RLock()
	inner := s.inner
	s.mu.RUnlock()
	return inner.Get(ctx, key)
}

func (s *resetStore) Set(ctx context.Context, key string, record cache.Record, ttl time.Duration) error {
	s.mu.RLock()
	inner := s.inner
	s.mu.RUnlock()
	return inner.Set(ctx, key, record, ttl)
}

func (s *resetStore) Delete(ctx context.Context, key string) error {
	s.mu.RLock()
	inner := s.inner
	s.mu.RUnlock()
	return inner.Delete(ctx, key)
}

func (s *resetStore) Close() error {
	return nil
}

// Reset replaces the store contents. The cache middleware keeps its reference
// to this wrapper, so replacing the inner store is enough.
func (s *resetStore) Reset() {
	s.mu.Lock()
	s.inner = cache.NewMemoryStoreWithOptions(s.options)
	s.mu.Unlock()
}

// resetIdempotencyStore is an idempotency store whose contents can be dropped
// between cases.
type resetIdempotencyStore struct {
	mu    sync.RWMutex
	inner *idempotency.MemoryStore
}

func newResetIdempotencyStore() *resetIdempotencyStore {
	return &resetIdempotencyStore{inner: idempotency.NewMemoryStore(10000)}
}

func (s *resetIdempotencyStore) Get(ctx context.Context, key string) (idempotency.Record, bool, error) {
	s.mu.RLock()
	inner := s.inner
	s.mu.RUnlock()
	return inner.Get(ctx, key)
}

func (s *resetIdempotencyStore) Set(ctx context.Context, key string, record idempotency.Record, ttl time.Duration) error {
	s.mu.RLock()
	inner := s.inner
	s.mu.RUnlock()
	return inner.Set(ctx, key, record, ttl)
}

func (s *resetIdempotencyStore) Delete(ctx context.Context, key string) error {
	s.mu.RLock()
	inner := s.inner
	s.mu.RUnlock()
	return inner.Delete(ctx, key)
}

func (s *resetIdempotencyStore) Lock(ctx context.Context, key string) (storage.LockToken, bool, error) {
	s.mu.RLock()
	inner := s.inner
	s.mu.RUnlock()
	return inner.Lock(ctx, key)
}

func (s *resetIdempotencyStore) Unlock(ctx context.Context, key string, token storage.LockToken) error {
	s.mu.RLock()
	inner := s.inner
	s.mu.RUnlock()
	return inner.Unlock(ctx, key, token)
}

func (s *resetIdempotencyStore) Close() error {
	return nil
}

// Reset replaces the store contents while the middleware keeps its reference
// to this wrapper.
func (s *resetIdempotencyStore) Reset() {
	s.mu.Lock()
	s.inner = idempotency.NewMemoryStore(10000)
	s.mu.Unlock()
}

// resetRateStore is a rate limit store whose counters can be dropped between
// cases.
type resetRateStore struct {
	mu        sync.RWMutex
	inner     ratelimit.Store
	algorithm ratelimit.Algorithm
	window    time.Duration
	rate      int
}

func newResetRateStore(algorithm ratelimit.Algorithm, window time.Duration, rate int) *resetRateStore {
	return &resetRateStore{
		inner:     ratelimit.NewMemoryStore(algorithm, window, rate, ratelimit.DefaultMaxKeys),
		algorithm: algorithm,
		window:    window,
		rate:      rate,
	}
}

func (s *resetRateStore) CheckAndRecord(ctx context.Context, req ratelimit.CheckRequest) (ratelimit.CheckResult, error) {
	s.mu.RLock()
	inner := s.inner
	s.mu.RUnlock()
	return inner.CheckAndRecord(ctx, req)
}

func (s *resetRateStore) Close() error { return nil }

// Reset replaces the store contents. The middleware keeps its reference to
// this wrapper, so replacing the inner store is enough.
func (s *resetRateStore) Reset() {
	s.mu.Lock()
	s.inner = ratelimit.NewMemoryStore(s.algorithm, s.window, s.rate, ratelimit.DefaultMaxKeys)
	s.mu.Unlock()
}
