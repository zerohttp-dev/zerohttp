package cache

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

const (
	// cacheKeyFormat is the storage layout identifier. Bump it when the key or
	// record layout changes so old entries cannot be read as new records.
	cacheKeyFormat = "zhc:5:"

	metaSuffix    = "|meta"
	variantSuffix = "|vary="
	epochSuffix   = "|epoch"
	epochScope    = "|e="

	// defaultCacheEpoch is the epoch used before any invalidation has written
	// one. Invalidation always writes a random token, so entries stored under
	// the default become unreachable.
	defaultCacheEpoch = "0"

	// metaVaryHeader is an internal field stored in the Vary metadata record.
	metaVaryHeader = "X-Zerohttp-Cache-Vary"

	// metaNamespaceHeader stores the namespace used to build variant keys.
	// Removing the metadata record makes every variant unreachable without
	// enumerating them.
	metaNamespaceHeader = "X-Zerohttp-Cache-Namespace"

	// metaEpochHeader stores the shared invalidation token in an epoch record.
	metaEpochHeader = "X-Zerohttp-Cache-Epoch"
)

// baseCacheKey returns the URL-level key shared by all Vary variants.
//
// The transport scheme is part of the key: a response cached for an HTTP
// request, such as a redirect to HTTPS, must never be replayed to an HTTPS
// client. The scheme comes from the connection, never from r.URL.Scheme,
// because an HTTP client can claim any scheme with an absolute-form request
// target. Components are escaped so the key separators cannot be forged by a
// crafted host, path, or query.
func baseCacheKey(r *http.Request) string {
	method := r.Method
	if method == http.MethodHead {
		method = http.MethodGet
	}
	return baseCacheKeyForParts(transportScheme(r), r.Host, method, r.URL.EscapedPath(), r.URL.RawQuery)
}

// baseCacheKeyForURL returns the URL-level key for an absolute URL supplied to
// the server-side invalidation API. The URL scheme is authoritative there
// because the caller, not the request, supplies the URL.
func baseCacheKeyForURL(u *url.URL) string {
	return baseCacheKeyForParts(strings.ToLower(u.Scheme), u.Host, http.MethodGet, u.EscapedPath(), u.RawQuery)
}

func baseCacheKeyForParts(scheme, host, method, path, rawQuery string) string {
	var b strings.Builder
	b.Grow(len(cacheKeyFormat) + len(scheme) + len(host) + len(path) + len(rawQuery) + 20)
	b.WriteString(cacheKeyFormat)
	b.WriteString(escapeKeyPart(scheme))
	b.WriteByte('|')
	b.WriteString(escapeKeyPart(host))
	b.WriteByte('|')
	b.WriteString(method)
	b.WriteByte('|')
	b.WriteString(escapeKeyPart(path))
	b.WriteByte('|')
	b.WriteString(escapeKeyPart(rawQuery))
	return b.String()
}

// transportScheme returns the scheme of the connection. r.URL.Scheme is
// deliberately ignored: an HTTP client can set it by sending an absolute-form
// request target, which would let the client choose another connection's cache
// namespace.
func transportScheme(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	return "http"
}

// escapeKeyPart percent-escapes the key separators. The transformation is
// injective, so two distinct components never produce the same key.
func escapeKeyPart(s string) string {
	if !strings.ContainsAny(s, "|%") {
		return s
	}
	s = strings.ReplaceAll(s, "%", "%25")
	return strings.ReplaceAll(s, "|", "%7C")
}

// getBaseCacheKey returns the URL-level key used by GET and HEAD requests. It
// is used to invalidate a URL after an unsafe method. The request scheme is
// preserved, so an unsafe request only invalidates entries stored under the
// scheme it was received on.
func getBaseCacheKey(r *http.Request) string {
	clone := *r
	clone.Method = http.MethodGet
	return baseCacheKey(&clone)
}

func metaCacheKey(base string) string {
	return base + metaSuffix
}

// epochCacheKey is the shared invalidation record for a URL-level base key.
// The record holds the token that every metadata and variant key is scoped by.
func epochCacheKey(base string) string {
	return base + epochSuffix
}

// epochScopedBase partitions a base key by the shared invalidation epoch. When
// an invalidation writes a new token, every key written under the previous
// token becomes unreachable without enumerating them.
func epochScopedBase(base, epoch string) string {
	return base + epochScope + epoch
}

// newEpochRecord stores the shared invalidation token.
func newEpochRecord(token string, now time.Time) Record {
	return Record{
		Headers: map[string][]string{
			http.CanonicalHeaderKey(metaEpochHeader): {token},
		},
		StoredAt: now,
	}
}

// recordEpoch returns the invalidation token stored in an epoch record.
func recordEpoch(record Record) (string, bool) {
	values := http.Header(record.Headers).Values(metaEpochHeader)
	if len(values) == 0 || values[0] == "" {
		return "", false
	}
	return values[0], true
}

// variantCacheKey returns the key for a specific set of Vary header values.
// The namespace partitions variants written against different metadata
// generations, so removing the metadata record makes old variants unreachable.
// The field names and values are length-prefixed so a value containing a
// separator cannot collide with another variant.
func variantCacheKey(base, namespace string, vary []string, r *http.Request) string {
	return base + variantSuffix + namespace + "|" + varyHash(vary, r)
}

func varyHash(vary []string, r *http.Request) string {
	h := sha256.New()
	var size [8]byte

	writeString := func(v string) {
		binary.BigEndian.PutUint64(size[:], uint64(len(v)))
		_, _ = h.Write(size[:])
		_, _ = h.Write([]byte(v))
	}

	for _, field := range vary {
		writeString(field)

		// Hash every value of repeated fields; Header.Get would only see the
		// first one and collide different representations.
		values := r.Header.Values(field)
		binary.BigEndian.PutUint64(size[:], uint64(len(values)))
		_, _ = h.Write(size[:])
		for _, value := range values {
			writeString(value)
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// identityVaryFields are the request headers that identify a user when
// authenticated caching is enabled. Responses vary on them so downstream
// caches keep identities apart, and their values are hashed into variant keys.
var identityVaryFields = []string{httpx.HeaderAuthorization, httpx.HeaderCookie}

// identityCacheSuffix partitions the cache by the request credentials. It is
// only used when authenticated caching is enabled. Values are hashed so
// credentials never appear in storage keys.
func identityCacheSuffix(r *http.Request) string {
	h := sha256.New()
	var size [8]byte

	writeString := func(v string) {
		binary.BigEndian.PutUint64(size[:], uint64(len(v)))
		_, _ = h.Write(size[:])
		_, _ = h.Write([]byte(v))
	}

	for _, field := range identityVaryFields {
		writeString(field)
		values := r.Header.Values(field)
		binary.BigEndian.PutUint64(size[:], uint64(len(values)))
		_, _ = h.Write(size[:])
		for _, value := range values {
			writeString(value)
		}
	}

	// A verified client certificate identifies the caller even when the
	// credentials are not carried in a header. Hash the leaf certificate so
	// mTLS principals get separate variants. This cannot be expressed as a
	// Vary field for downstream caches; callers should not put a shared
	// downstream cache in front of certificate-authenticated responses.
	if r.TLS != nil && len(r.TLS.PeerCertificates) > 0 {
		sum := sha256.Sum256(r.TLS.PeerCertificates[0].Raw)
		writeString("tls-peer")
		writeString(hex.EncodeToString(sum[:]))
	}

	return "|id=" + hex.EncodeToString(h.Sum(nil)[:16])
}

// requestCarriesCredentials reports whether a request carries per-user
// credentials that must not be shared with other clients. It checks every
// value of each header, because a split header can have an empty first line
// and a populated later line.
func requestCarriesCredentials(r *http.Request) bool {
	if r.TLS != nil && len(r.TLS.PeerCertificates) > 0 {
		return true
	}
	return len(r.Header.Values(httpx.HeaderAuthorization)) > 0 ||
		len(r.Header.Values(httpx.HeaderCookie)) > 0
}

// requestHasBypassHeader reports whether a request carries any configured
// bypass header. Presence is enough, including an empty value, because the
// header may be split across multiple lines.
func requestHasBypassHeader(r *http.Request, headers []string) bool {
	for _, header := range headers {
		if len(r.Header.Values(header)) > 0 {
			return true
		}
	}
	return false
}

// variantKey returns the storage key for the request's Vary values under the
// given metadata namespace. When authenticated caching is enabled the key also
// includes a hash of the request credentials, so responses are never shared
// across identities.
func (m *cacheMiddleware) variantKey(base, namespace string, vary []string, r *http.Request) string {
	key := variantCacheKey(base, namespace, vary, r)
	if m.cacheAuthenticated {
		key += identityCacheSuffix(r)
	}
	return key
}

// variantFingerprint returns the namespace-independent identity of a variant:
// the Vary values and, when enabled, the request credentials. It is used to
// decide whether a coalesced response may be replayed to a waiter.
func (m *cacheMiddleware) variantFingerprint(vary []string, r *http.Request) string {
	fingerprint := varyHash(vary, r)
	if m.cacheAuthenticated {
		fingerprint += identityCacheSuffix(r)
	}
	return fingerprint
}

// newCacheNamespace returns a random namespace for a metadata record. Removing
// the metadata record invalidates every variant written under its namespace.
func newCacheNamespace() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// newMetaRecord stores the Vary fields used to build variant keys and the
// namespace those variant keys use.
func newMetaRecord(vary []string, namespace string, now time.Time) Record {
	headers := map[string][]string{
		http.CanonicalHeaderKey(metaVaryHeader):      {strings.Join(vary, ", ")},
		http.CanonicalHeaderKey(metaNamespaceHeader): {namespace},
	}
	return Record{
		Headers:  headers,
		StoredAt: now,
	}
}

// metaNamespace returns the namespace recorded in a metadata record.
func metaNamespace(record Record) (string, bool) {
	values := http.Header(record.Headers).Values(metaNamespaceHeader)
	if len(values) == 0 || values[0] == "" {
		return "", false
	}
	return values[0], true
}

// metaVary returns the Vary fields from a metadata record.
func metaVary(record Record) ([]string, bool) {
	values := http.Header(record.Headers).Values(metaVaryHeader)
	if len(values) == 0 {
		return nil, false
	}
	fields, star := ParseVary(values)
	if star {
		return nil, false
	}
	return fields, true
}
