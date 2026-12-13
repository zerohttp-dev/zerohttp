package jwtauth

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/storage"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

// mockStorage is a thread-safe in-memory storage implementation for testing.
type mockStorage struct {
	mu       sync.Mutex
	data     map[string]mockEntry
	closed   bool
	getErr   error
	setErr   error
	claimErr error
}

type mockEntry struct {
	value []byte
	ttl   time.Duration
}

func newMockStorage() *mockStorage {
	return &mockStorage{data: make(map[string]mockEntry)}
}

func (m *mockStorage) Get(_ context.Context, key string) ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.getErr != nil {
		return nil, false, m.getErr
	}
	entry, ok := m.data[key]
	return entry.value, ok, nil
}

func (m *mockStorage) Set(_ context.Context, key string, val []byte, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.setErr != nil {
		return m.setErr
	}
	m.data[key] = mockEntry{value: val, ttl: ttl}
	return nil
}

func (m *mockStorage) Claim(_ context.Context, key string, val []byte, ttl time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.claimErr != nil {
		return false, m.claimErr
	}
	if _, ok := m.data[key]; ok {
		return false, nil
	}
	m.data[key] = mockEntry{value: val, ttl: ttl}
	return true, nil
}

func (m *mockStorage) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

func (m *mockStorage) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	return nil
}

func (m *mockStorage) entry(key string) (mockEntry, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.data[key]
	return entry, ok
}

var (
	_ storage.Storage = (*mockStorage)(nil)
	_ storage.Claimer = (*mockStorage)(nil)
)

func claimsWithExp(jti string, exp time.Time) map[string]any {
	return map[string]any{
		"jti": jti,
		"exp": float64(exp.Unix()),
	}
}

func TestNewStorageAdapter(t *testing.T) {
	mock := newMockStorage()

	t.Run("default config", func(t *testing.T) {
		adapter, err := NewStorageAdapter(mock)
		zhtest.AssertNoError(t, err)
		zhtest.AssertEqual(t, "jwt:revoke:", adapter.keyPrefix)
		zhtest.AssertEqual(t, 7*24*time.Hour, adapter.revocationTTL)
	})

	t.Run("custom prefix", func(t *testing.T) {
		adapter, err := NewStorageAdapter(mock, StorageAdapterConfig{KeyPrefix: "custom:"})
		zhtest.AssertNoError(t, err)
		zhtest.AssertEqual(t, "custom:", adapter.keyPrefix)
	})

	t.Run("empty prefix uses default", func(t *testing.T) {
		adapter, err := NewStorageAdapter(mock, StorageAdapterConfig{KeyPrefix: ""})
		zhtest.AssertNoError(t, err)
		zhtest.AssertEqual(t, "jwt:revoke:", adapter.keyPrefix)
	})

	t.Run("nil storage", func(t *testing.T) {
		_, err := NewStorageAdapter(nil)
		zhtest.AssertErrorIs(t, err, storage.ErrNilStorage)
	})

	t.Run("storage without claimer", func(t *testing.T) {
		// Embedding the Storage interface promotes only Get, Set, Delete, and
		// Close, so the dynamic value's Claim method is hidden.
		plain := struct{ storage.Storage }{Storage: newMockStorage()}

		_, err := NewStorageAdapter(plain)
		zhtest.AssertErrorIs(t, err, ErrAtomicConsumeNotSupported)
		zhtest.AssertErrorIs(t, err, storage.ErrClaimNotSupported)
	})

	t.Run("custom key func", func(t *testing.T) {
		adapter, err := NewStorageAdapter(mock, StorageAdapterConfig{
			KeyPrefix: "test:",
			KeyFunc: func(claims map[string]any) string {
				sub, _ := claims["sub"].(string)
				return sub
			},
		})
		zhtest.AssertNoError(t, err)

		claims := map[string]any{
			"sub": "user123",
			"exp": float64(time.Now().Add(time.Hour).Unix()),
		}
		zhtest.AssertNoError(t, adapter.Revoke(context.Background(), claims))

		entry, ok := mock.entry("test:user123")
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, "1", string(entry.value))
	})
}

func TestStorageAdapter_Revoke(t *testing.T) {
	mock := newMockStorage()
	adapter, err := NewStorageAdapter(mock, StorageAdapterConfig{KeyPrefix: "test:"})
	zhtest.AssertNoError(t, err)
	ctx := context.Background()

	t.Run("revoke token", func(t *testing.T) {
		exp := time.Now().Add(time.Hour)
		zhtest.AssertNoError(t, adapter.Revoke(ctx, claimsWithExp("token-123", exp)))

		entry, ok := mock.entry("test:token-123")
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, "1", string(entry.value))
		zhtest.AssertTrue(t, entry.ttl > 59*time.Minute)
		zhtest.AssertTrue(t, entry.ttl <= time.Hour)
	})

	t.Run("missing exp uses revocation TTL", func(t *testing.T) {
		adapter, err := NewStorageAdapter(mock, StorageAdapterConfig{
			KeyPrefix:     "test:",
			RevocationTTL: 30 * time.Minute,
		})
		zhtest.AssertNoError(t, err)

		zhtest.AssertNoError(t, adapter.Revoke(ctx, map[string]any{"jti": "no-exp"}))

		entry, ok := mock.entry("test:no-exp")
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, 30*time.Minute, entry.ttl)
	})

	t.Run("empty jti is ignored", func(t *testing.T) {
		zhtest.AssertNoError(t, adapter.Revoke(ctx, map[string]any{
			"exp": float64(time.Now().Add(time.Hour).Unix()),
		}))

		_, ok := mock.entry("test:")
		zhtest.AssertFalse(t, ok)
	})

	t.Run("expired token is not stored", func(t *testing.T) {
		zhtest.AssertNoError(t, adapter.Revoke(ctx, claimsWithExp(
			"expired",
			time.Now().Add(-time.Minute),
		)))

		_, ok := mock.entry("test:expired")
		zhtest.AssertFalse(t, ok)
	})

	t.Run("storage error", func(t *testing.T) {
		failing := newMockStorage()
		failing.setErr = errors.New("write unavailable")
		adapter, err := NewStorageAdapter(failing, StorageAdapterConfig{KeyPrefix: "test:"})
		zhtest.AssertNoError(t, err)

		err = adapter.Revoke(ctx, claimsWithExp("token-123", time.Now().Add(time.Hour)))
		zhtest.AssertErrorContains(t, err, "failed to revoke token")
	})
}

func TestStorageAdapter_IsRevoked(t *testing.T) {
	mock := newMockStorage()
	adapter, err := NewStorageAdapter(mock, StorageAdapterConfig{KeyPrefix: "test:"})
	zhtest.AssertNoError(t, err)
	ctx := context.Background()

	t.Run("token is revoked", func(t *testing.T) {
		zhtest.AssertNoError(t, mock.Set(ctx, "test:revoked-token", []byte("1"), time.Hour))

		revoked, err := adapter.IsRevoked(ctx, map[string]any{"jti": "revoked-token"})
		zhtest.AssertNoError(t, err)
		zhtest.AssertTrue(t, revoked)
	})

	t.Run("token is not revoked", func(t *testing.T) {
		revoked, err := adapter.IsRevoked(ctx, map[string]any{"jti": "valid-token"})
		zhtest.AssertNoError(t, err)
		zhtest.AssertFalse(t, revoked)
	})

	t.Run("empty jti is not revoked", func(t *testing.T) {
		revoked, err := adapter.IsRevoked(ctx, map[string]any{})
		zhtest.AssertNoError(t, err)
		zhtest.AssertFalse(t, revoked)
	})

	t.Run("storage error", func(t *testing.T) {
		failing := newMockStorage()
		failing.getErr = errors.New("read unavailable")
		adapter, err := NewStorageAdapter(failing, StorageAdapterConfig{KeyPrefix: "test:"})
		zhtest.AssertNoError(t, err)

		revoked, err := adapter.IsRevoked(ctx, map[string]any{"jti": "token-123"})
		zhtest.AssertFalse(t, revoked)
		zhtest.AssertErrorContains(t, err, "failed to check token revocation")
	})
}

func TestStorageAdapter_Consume(t *testing.T) {
	mock := newMockStorage()
	adapter, err := NewStorageAdapter(mock, StorageAdapterConfig{KeyPrefix: "test:"})
	zhtest.AssertNoError(t, err)
	ctx := context.Background()

	t.Run("first consume wins", func(t *testing.T) {
		exp := time.Now().Add(time.Minute)
		claims := claimsWithExp("token-123", exp)

		consumed, err := adapter.Consume(ctx, claims)
		zhtest.AssertNoError(t, err)
		zhtest.AssertTrue(t, consumed)

		entry, ok := mock.entry("test:token-123")
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, "1", string(entry.value))
		zhtest.AssertTrue(t, entry.ttl > 50*time.Second)
		zhtest.AssertTrue(t, entry.ttl <= time.Minute)

		consumed, err = adapter.Consume(ctx, claims)
		zhtest.AssertNoError(t, err)
		zhtest.AssertFalse(t, consumed)

		revoked, err := adapter.IsRevoked(ctx, claims)
		zhtest.AssertNoError(t, err)
		zhtest.AssertTrue(t, revoked)
	})

	t.Run("revoked token is not consumable", func(t *testing.T) {
		claims := claimsWithExp("revoked-token", time.Now().Add(time.Minute))
		zhtest.AssertNoError(t, adapter.Revoke(ctx, claims))

		consumed, err := adapter.Consume(ctx, claims)
		zhtest.AssertNoError(t, err)
		zhtest.AssertFalse(t, consumed)
	})

	t.Run("missing jti", func(t *testing.T) {
		consumed, err := adapter.Consume(ctx, map[string]any{
			"exp": float64(time.Now().Add(time.Minute).Unix()),
		})
		zhtest.AssertFalse(t, consumed)
		zhtest.AssertErrorIs(t, err, ErrTokenNotConsumable)
	})

	t.Run("missing exp", func(t *testing.T) {
		consumed, err := adapter.Consume(ctx, map[string]any{"jti": "token-456"})
		zhtest.AssertFalse(t, consumed)
		zhtest.AssertErrorIs(t, err, ErrTokenNotConsumable)
	})

	t.Run("expired token", func(t *testing.T) {
		consumed, err := adapter.Consume(ctx, claimsWithExp(
			"expired",
			time.Now().Add(-time.Minute),
		))
		zhtest.AssertNoError(t, err)
		zhtest.AssertFalse(t, consumed)
	})

	t.Run("claim error", func(t *testing.T) {
		failing := newMockStorage()
		failing.claimErr = errors.New("claim unavailable")
		adapter, err := NewStorageAdapter(failing, StorageAdapterConfig{KeyPrefix: "test:"})
		zhtest.AssertNoError(t, err)

		consumed, err := adapter.Consume(ctx, claimsWithExp("token-123", time.Now().Add(time.Minute)))
		zhtest.AssertFalse(t, consumed)
		zhtest.AssertErrorContains(t, err, "failed to consume token")
	})
}

func TestStorageAdapter_ConsumeConcurrent(t *testing.T) {
	adapter, err := NewStorageAdapter(newMockStorage(), StorageAdapterConfig{KeyPrefix: "test:"})
	zhtest.AssertNoError(t, err)
	claims := claimsWithExp("token-123", time.Now().Add(time.Minute))

	const callers = 32
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make(chan bool, callers)
	for range callers {
		wg.Go(func() {
			<-start
			consumed, err := adapter.Consume(context.Background(), claims)
			if err != nil {
				t.Errorf("Consume: %v", err)
			}
			results <- consumed
		})
	}
	close(start)
	wg.Wait()
	close(results)

	winners := 0
	for consumed := range results {
		if consumed {
			winners++
		}
	}
	zhtest.AssertEqual(t, 1, winners)
}

func TestStorageAdapter_Integration(t *testing.T) {
	mock := newMockStorage()
	adapter, err := NewStorageAdapter(mock)
	zhtest.AssertNoError(t, err)
	ctx := context.Background()

	claims := claimsWithExp("refresh-token-1", time.Now().Add(time.Hour))
	zhtest.AssertNoError(t, adapter.Revoke(ctx, claims))

	revoked, err := adapter.IsRevoked(ctx, claims)
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, revoked)

	revoked, err = adapter.IsRevoked(ctx, claimsWithExp("refresh-token-2", time.Now().Add(time.Hour)))
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, revoked)
}
