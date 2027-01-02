package cache

import (
	"container/list"
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// MemoryStoreOptions configures a MemoryStore. Zero limits are unlimited.
type MemoryStoreOptions struct {
	// MaxEntries bounds the number of stored entries.
	MaxEntries int
	// MaxBytes bounds the estimated memory used by stored keys, headers, and
	// bodies.
	MaxBytes int64
	// MaxVariantsPerBaseKey bounds the Vary variants stored for one base key.
	MaxVariantsPerBaseKey int
}

// cacheEntry represents a single cached entry with expiry and LRU tracking.
type cacheEntry struct {
	key        string
	record     Record
	size       int64
	expiry     time.Time
	lruElement *list.Element
}

// MemoryStore is a thread-safe in-memory cache with LRU eviction.
type MemoryStore struct {
	mu          sync.RWMutex
	entries     map[string]*cacheEntry
	lruList     *list.List
	lruIndex    map[string]*list.Element
	maxEntries  int
	maxBytes    int64
	bytes       int64
	maxVariants int
	variants    map[string]int
}

// NewMemoryStore creates a new in-memory cache store.
// If maxEntries is 0, the cache has unlimited capacity (not recommended for production).
func NewMemoryStore(maxEntries int) *MemoryStore {
	return NewMemoryStoreWithOptions(MemoryStoreOptions{MaxEntries: maxEntries})
}

// NewMemoryStoreWithOptions creates a new in-memory cache store with entry,
// byte, and per-base-key variant limits.
func NewMemoryStoreWithOptions(options MemoryStoreOptions) *MemoryStore {
	return &MemoryStore{
		entries:     make(map[string]*cacheEntry),
		lruList:     list.New(),
		lruIndex:    make(map[string]*list.Element),
		maxEntries:  options.MaxEntries,
		maxBytes:    options.MaxBytes,
		maxVariants: options.MaxVariantsPerBaseKey,
		variants:    make(map[string]int),
	}
}

// Get retrieves a cached entry by key.
// Returns the record, true if found and not expired, and nil error.
// Returns false and nil error if not found or expired.
// The context is accepted for interface compatibility but not used by the in-memory store.
func (c *MemoryStore) Get(_ context.Context, key string) (Record, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, exists := c.entries[key]
	if !exists {
		return Record{}, false, nil
	}

	if !entry.expiry.IsZero() && time.Now().After(entry.expiry) {
		c.removeEntry(entry)
		return Record{}, false, nil
	}

	c.lruList.MoveToFront(entry.lruElement)

	return entry.record, true, nil
}

// Set stores a record in the cache with the given TTL.
// Returns nil error on success.
// The context is accepted for interface compatibility but not used by the in-memory store.
func (c *MemoryStore) Set(_ context.Context, key string, record Record, ttl time.Duration) error {
	if ttl < 0 {
		return fmt.Errorf("cache: negative TTL %v", ttl)
	}
	expiry := time.Time{}
	if ttl > 0 {
		expiry = time.Now().Add(ttl)
	}

	size := entrySize(key, record)
	if c.maxBytes > 0 && size > c.maxBytes {
		return fmt.Errorf("cache: entry is %d bytes, exceeding MaxBytes %d", size, c.maxBytes)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if elem, exists := c.lruIndex[key]; exists {
		entry := elem.Value.(*cacheEntry)
		c.bytes += size - entry.size
		entry.record = record
		entry.size = size
		entry.expiry = expiry
		c.lruList.MoveToFront(elem)
		c.enforceLimits()
		return nil
	}

	group, variant := variantGroupKey(key)
	if variant && c.maxVariants > 0 && c.variants[group] >= c.maxVariants {
		if !c.evictOldestVariant(group) {
			return fmt.Errorf("cache: too many variants for %q", group)
		}
	}

	// Make room before inserting the new entry. Epoch markers are protected
	// whenever another entry can be evicted, because losing one can make a
	// rotated generation reachable again.
	for {
		overEntries := c.maxEntries > 0 && len(c.entries) >= c.maxEntries
		overBytes := c.maxBytes > 0 && c.bytes+size > c.maxBytes
		if !overEntries && !overBytes {
			break
		}
		if !c.evictOldest() {
			return fmt.Errorf("cache: no evictable entry for %q", key)
		}
	}

	entry := &cacheEntry{
		key:    key,
		record: record,
		size:   size,
		expiry: expiry,
	}
	elem := c.lruList.PushFront(entry)
	entry.lruElement = elem
	c.lruIndex[key] = elem
	c.entries[key] = entry
	c.bytes += size
	if variant {
		c.variants[group]++
	}
	return nil
}

// enforceLimits evicts entries after an existing entry grows.
func (c *MemoryStore) enforceLimits() {
	for c.maxEntries > 0 && len(c.entries) > c.maxEntries {
		if !c.evictOldest() {
			return
		}
	}
	for c.maxBytes > 0 && c.bytes > c.maxBytes {
		if !c.evictOldest() {
			return
		}
	}
}

// variantGroupKey returns the base key shared by a variant and whether key is
// a variant at all. Metadata and epoch records are not variants.
func variantGroupKey(key string) (string, bool) {
	group, _, ok := strings.Cut(key, variantSuffix)
	if !ok {
		return "", false
	}
	return group, true
}

// entrySize estimates the memory held by a stored entry. It is approximate,
// but it includes the body, headers, and key so a large body cannot hide
// behind a small entry count.
func entrySize(key string, record Record) int64 {
	size := int64(len(key) + len(record.Body) + len(record.ETag) + len(record.StaticValidator) + 64)
	for name, values := range record.Headers {
		size += int64(len(name))
		for _, value := range values {
			size += int64(len(value))
		}
	}
	for name, value := range record.VaryHeaders {
		size += int64(len(name) + len(value))
	}
	return size
}

// removeEntry removes an entry from all internal data structures.
func (c *MemoryStore) removeEntry(entry *cacheEntry) {
	delete(c.entries, entry.key)
	delete(c.lruIndex, entry.key)
	c.lruList.Remove(entry.lruElement)
	c.bytes -= entry.size
	if c.bytes < 0 {
		c.bytes = 0
	}
	if group, ok := variantGroupKey(entry.key); ok {
		if c.variants[group] <= 1 {
			delete(c.variants, group)
		} else {
			c.variants[group]--
		}
	}
}

// evictOldest removes the least recently used entry, preferring an entry that
// is not an epoch marker. If only markers remain it evicts the oldest marker
// so the configured count and byte bounds still hold.
func (c *MemoryStore) evictOldest() bool {
	for elem := c.lruList.Back(); elem != nil; elem = elem.Prev() {
		entry := elem.Value.(*cacheEntry)
		if !strings.HasSuffix(entry.key, epochSuffix) {
			c.removeEntry(entry)
			return true
		}
	}
	if elem := c.lruList.Back(); elem != nil {
		c.removeEntry(elem.Value.(*cacheEntry))
		return true
	}
	return false
}

// evictOldestVariant removes the least recently used variant for group.
func (c *MemoryStore) evictOldestVariant(group string) bool {
	prefix := group + variantSuffix
	for elem := c.lruList.Back(); elem != nil; elem = elem.Prev() {
		entry := elem.Value.(*cacheEntry)
		if strings.HasPrefix(entry.key, prefix) {
			c.removeEntry(entry)
			return true
		}
	}
	return false
}

// Delete removes a cached entry by key.
// Returns nil error on success.
// The context is accepted for interface compatibility but not used by the in-memory store.
func (c *MemoryStore) Delete(_ context.Context, key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if entry, exists := c.entries[key]; exists {
		c.removeEntry(entry)
	}
	return nil
}

// Close releases resources associated with the store.
// For MemoryStore, this is a no-op.
func (c *MemoryStore) Close() error {
	return nil
}

var _ Store = (*MemoryStore)(nil)
