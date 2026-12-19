package cache

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestCacheEpochReadAndRotate(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore(10)
	base := "zhc:3:epoch-test"

	token, err := readEpoch(ctx, store, base)
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, defaultCacheEpoch, token)

	oldMeta := metaCacheKey(epochScopedBase(base, token))
	zhtest.AssertNoError(t, store.Set(ctx, oldMeta, newMetaRecord(nil, "ns", time.Now()), time.Hour))

	rotated, err := rotateEpoch(ctx, store, base, time.Hour, time.Now())
	zhtest.AssertNoError(t, err)
	zhtest.AssertNotEqual(t, token, rotated)

	current, err := readEpoch(ctx, store, base)
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, rotated, current)

	// The metadata record written under the previous token is removed.
	_, found, err := store.Get(ctx, oldMeta)
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, found)

	newer, err := rotateEpoch(ctx, store, base, time.Hour, time.Now())
	zhtest.AssertNoError(t, err)
	zhtest.AssertNotEqual(t, rotated, newer)
}

func TestCacheEpochInvalidRecordFailsClosed(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore(10)
	base := "zhc:3:corrupt-epoch"
	zhtest.AssertNoError(t, store.Set(ctx, epochCacheKey(base), Record{
		Headers: map[string][]string{},
	}, time.Hour))

	_, err := readEpoch(ctx, store, base)
	zhtest.AssertError(t, err)

	// Invalidation replaces the corrupt record with a valid token instead of
	// leaving the URL un-invalidatable.
	_, err = rotateEpoch(ctx, store, base, time.Hour, time.Now())
	zhtest.AssertNoError(t, err)
	_, err = readEpoch(ctx, store, base)
	zhtest.AssertNoError(t, err)
}

func TestCache_CrossInstanceInvalidationDiscardsInFlightFill(t *testing.T) {
	store := NewMemoryStore(10)
	var body atomic.Value
	body.Store("old")
	started := make(chan struct{})
	release := make(chan struct{})

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		value := body.Load().(string)
		if value == "old" {
			close(started)
			<-release
		}
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte(value))
	})

	// Two middleware instances share one store, as separate server replicas
	// would.
	fill := New(Config{DefaultTTL: time.Minute, Store: store})(handler)
	invalidate := New(Config{DefaultTTL: time.Minute, Store: store})(handler)

	done := make(chan struct{})
	go func() {
		defer close(done)
		fill.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/cross-instance", nil))
	}()
	<-started

	body.Store("fresh")
	invalidate.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/cross-instance", nil))
	close(release)
	<-done

	// The fill started before the invalidation and must not repopulate the
	// cache under the new epoch.
	rec := httptest.NewRecorder()
	fill.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/cross-instance", nil))
	zhtest.AssertEqual(t, "fresh", rec.Body.String())
	assertCacheStatus(t, rec.Header(), "fwd=miss")
}

func TestCache_PublicInvalidateDiscardsInFlightFill(t *testing.T) {
	store := NewMemoryStore(10)
	var body atomic.Value
	body.Store("old")
	started := make(chan struct{})
	release := make(chan struct{})

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		value := body.Load().(string)
		if value == "old" {
			close(started)
			<-release
		}
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte(value))
	})
	h := New(Config{DefaultTTL: time.Minute, Store: store})(handler)

	req := httptest.NewRequest(http.MethodGet, "/public-invalidate-race", nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(httptest.NewRecorder(), req)
	}()
	<-started

	body.Store("fresh")
	u := &url.URL{Scheme: "http", Host: req.Host, Path: req.URL.Path}
	zhtest.AssertNoError(t, Invalidate(context.Background(), store, u))
	close(release)
	<-done

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/public-invalidate-race", nil))
	zhtest.AssertEqual(t, "fresh", rec.Body.String())
	assertCacheStatus(t, rec.Header(), "fwd=miss")
}

// recordingTTLStore records the TTL of every epoch record write.
type recordingTTLStore struct {
	Store
	mu        sync.Mutex
	epochTTLs []time.Duration
}

func (s *recordingTTLStore) Set(ctx context.Context, key string, record Record, ttl time.Duration) error {
	if strings.HasSuffix(key, epochSuffix) {
		s.mu.Lock()
		s.epochTTLs = append(s.epochTTLs, ttl)
		s.mu.Unlock()
	}
	return s.Store.Set(ctx, key, record, ttl)
}

func (s *recordingTTLStore) epochSets() []time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]time.Duration(nil), s.epochTTLs...)
}

func TestCacheEpochRecordExpires(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore(10)
	base := "zhc:3:epoch-expiry"

	_, err := rotateEpoch(ctx, store, base, 20*time.Millisecond, time.Now())
	zhtest.AssertNoError(t, err)

	time.Sleep(40 * time.Millisecond)

	_, found, err := store.Get(ctx, epochCacheKey(base))
	zhtest.AssertNoError(t, err)
	zhtest.AssertFalse(t, found)

	token, err := readEpoch(ctx, store, base)
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, defaultCacheEpoch, token)
}

func TestCacheEpochWritesBoundedTTL(t *testing.T) {
	store := &recordingTTLStore{Store: NewMemoryStore(10)}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=7200")
		_, _ = w.Write([]byte("ok"))
	})
	h := New(Config{DefaultTTL: time.Minute, Store: store})(handler)

	// An invalidation marker lives for the configured default or an hour.
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/bounded-epoch", nil))

	// A fill must not rewrite the epoch record. Rewriting the token read at
	// request start could restore it after a concurrent invalidation.
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/bounded-epoch", nil))

	ttls := store.epochSets()
	zhtest.AssertEqual(t, 1, len(ttls))
	zhtest.AssertEqual(t, time.Hour, ttls[0])
}

func TestInvalidateEpochTTL(t *testing.T) {
	store := &recordingTTLStore{Store: NewMemoryStore(10)}
	u := &url.URL{Scheme: "http", Host: "example.com", Path: "/ttl"}
	zhtest.AssertNoError(t, Invalidate(context.Background(), store, u))

	ttls := store.epochSets()
	zhtest.AssertEqual(t, 1, len(ttls))
	zhtest.AssertEqual(t, time.Hour, ttls[0])
}
