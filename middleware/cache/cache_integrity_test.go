package cache

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

// epochReadErrorStore fails one epoch lookup during invalidation.
type epochReadErrorStore struct {
	Store
	failEpochGet atomic.Bool
}

func (s *epochReadErrorStore) Get(ctx context.Context, key string) (Record, bool, error) {
	if s.failEpochGet.Load() && strings.HasSuffix(key, epochSuffix) {
		s.failEpochGet.Store(false)
		return Record{}, false, errors.New("epoch read failed")
	}
	return s.Store.Get(ctx, key)
}

// deleteErrorStore fails every delete.
type deleteErrorStore struct {
	Store
}

func (s *deleteErrorStore) Delete(context.Context, string) error {
	return errors.New("delete failed")
}

func TestCacheInvalidateWithEpochReadErrorDoesNotResurrect(t *testing.T) {
	backing := NewMemoryStore(100)
	store := &epochReadErrorStore{Store: backing}

	var body atomic.Value
	body.Store("v1")
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=3600")
		_, _ = w.Write([]byte(body.Load().(string)))
	})

	h := New(Config{DefaultTTL: time.Hour, Store: store})(handler)

	first := httptest.NewRecorder()
	h.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/item", nil))
	zhtest.AssertEqual(t, "v1", first.Body.String())

	body.Store("v2")
	store.failEpochGet.Store(true)
	u := &url.URL{Scheme: "http", Host: "example.com", Path: "/item"}
	zhtest.AssertNoError(t, Invalidate(context.Background(), store, u))

	// Simulate the new epoch marker expiring or being evicted. The metadata
	// for the default epoch was deleted by Invalidate, so the old variant must
	// not become reachable through the default fallback.
	base := getBaseCacheKey(httptest.NewRequest(http.MethodGet, "/item", nil))
	zhtest.AssertNoError(t, backing.Delete(context.Background(), epochCacheKey(base)))

	second := httptest.NewRecorder()
	h.ServeHTTP(second, httptest.NewRequest(http.MethodGet, "/item", nil))
	zhtest.AssertEqual(t, "v2", second.Body.String())
	assertCacheStatus(t, second.Header(), "fwd=miss")
}

func TestRotateEpochReturnsDeleteError(t *testing.T) {
	store := &deleteErrorStore{Store: NewMemoryStore(10)}
	token, err := rotateEpoch(context.Background(), store, "base", time.Hour, time.Now())
	if err == nil {
		t.Fatal("rotateEpoch ignored the metadata delete failure")
	}
	if token == "" {
		t.Fatal("rotateEpoch returned no token despite writing a new epoch")
	}
}

func TestMemoryStoreProtectsEpochRecordsFromEviction(t *testing.T) {
	store := NewMemoryStore(2)
	ctx := context.Background()
	epochKey := "base" + epochSuffix

	zhtest.AssertNoError(t, store.Set(ctx, epochKey, newEpochRecord("token", time.Now()), time.Hour))
	zhtest.AssertNoError(t, store.Set(ctx, "base|vary=1", Record{Body: []byte("one")}, time.Hour))
	zhtest.AssertNoError(t, store.Set(ctx, "base|vary=2", Record{Body: []byte("two")}, time.Hour))

	if _, found, _ := store.Get(ctx, epochKey); !found {
		t.Fatal("epoch marker was evicted before a variant")
	}
	if _, found, _ := store.Get(ctx, "base|vary=1"); found {
		t.Fatal("oldest variant was not evicted")
	}
}

func TestMemoryStoreHashesStoredVaryCredentials(t *testing.T) {
	store := NewMemoryStore(10)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte("private"))
	})
	h := New(Config{
		DefaultTTL:         time.Minute,
		Store:              store,
		CacheAuthenticated: new(true),
		Vary:               []string{httpx.HeaderCookie},
	})(handler)

	req := httptest.NewRequest(http.MethodGet, "/account", nil)
	req.Header.Set(httpx.HeaderCookie, "session=SUPER-SECRET-SESSION-VALUE")
	h.ServeHTTP(httptest.NewRecorder(), req)

	store.mu.Lock()
	defer store.mu.Unlock()
	found := false
	for key, entry := range store.entries {
		if !strings.Contains(key, variantSuffix) {
			continue
		}
		found = true
		value := entry.record.VaryHeaders[httpx.HeaderCookie]
		if value == "" {
			t.Fatal("VaryHeaders did not record the Cookie dimension")
		}
		if strings.Contains(value, "SUPER-SECRET") {
			t.Fatalf("stored VaryHeaders contains the raw cookie: %q", value)
		}
	}
	if !found {
		t.Fatal("no variant record was stored")
	}
}

func TestMemoryStoreMaxBytesEvictsAndRejectsOversize(t *testing.T) {
	store := NewMemoryStoreWithOptions(MemoryStoreOptions{MaxBytes: 300})
	ctx := context.Background()

	zhtest.AssertNoError(t, store.Set(ctx, "a", Record{Body: []byte(strings.Repeat("a", 200))}, time.Hour))
	zhtest.AssertNoError(t, store.Set(ctx, "b", Record{Body: []byte(strings.Repeat("b", 200))}, time.Hour))

	if _, found, _ := store.Get(ctx, "a"); found {
		t.Fatal("old entry was not evicted to satisfy MaxBytes")
	}
	if _, found, _ := store.Get(ctx, "b"); !found {
		t.Fatal("new entry was not stored")
	}

	err := store.Set(ctx, "huge", Record{Body: []byte(strings.Repeat("x", 400))}, time.Hour)
	if err == nil {
		t.Fatal("oversize entry was accepted")
	}
}

func TestMemoryStoreCapsVariantsPerBaseKey(t *testing.T) {
	store := NewMemoryStoreWithOptions(MemoryStoreOptions{MaxVariantsPerBaseKey: 2})
	ctx := context.Background()

	for _, key := range []string{"base|vary=1", "base|vary=2", "base|vary=3"} {
		zhtest.AssertNoError(t, store.Set(ctx, key, Record{Body: []byte(key)}, time.Hour))
	}

	count := 0
	store.mu.Lock()
	for key := range store.entries {
		if strings.HasPrefix(key, "base"+variantSuffix) {
			count++
		}
	}
	store.mu.Unlock()
	zhtest.AssertEqual(t, 2, count)
	if _, found, _ := store.Get(ctx, "base|vary=1"); found {
		t.Fatal("oldest variant was not evicted")
	}
}

func TestCacheLimitsDefaultsAndValidation(t *testing.T) {
	cfg := DefaultConfig()
	zhtest.AssertEqual(t, int64(DefaultMaxBytes), *cfg.MaxBytes)
	zhtest.AssertEqual(t, DefaultMaxVariantsPerKey, *cfg.MaxVariantsPerKey)

	zhtest.AssertPanic(t, func() { New(Config{MaxBytes: new(int64(-1))}) })
	zhtest.AssertPanic(t, func() { New(Config{MaxVariantsPerKey: new(-1)}) })
}

func TestCacheDuplicateCookieLinesBypassCache(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		values := r.Header.Values(httpx.HeaderCookie)
		session := ""
		if len(values) > 0 {
			session = values[len(values)-1]
		}
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte("session:" + session))
	})
	h := New(Config{DefaultTTL: time.Minute})(handler)

	// An empty first Cookie line must not hide the populated second line.
	req := httptest.NewRequest(http.MethodGet, "/page", nil)
	req.Header.Add(httpx.HeaderCookie, "")
	req.Header.Add(httpx.HeaderCookie, "session=ATTACKER")
	first := httptest.NewRecorder()
	h.ServeHTTP(first, req)
	assertCacheStatus(t, first.Header(), "fwd=bypass")

	second := httptest.NewRecorder()
	h.ServeHTTP(second, httptest.NewRequest(http.MethodGet, "/page", nil))
	zhtest.AssertEqual(t, "session:", second.Body.String())
	zhtest.AssertFalse(t, strings.Contains(second.Body.String(), "ATTACKER"))
	zhtest.AssertEqual(t, int32(2), calls.Load())
}
