package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"slices"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/log"
)

// storedResponse describes a buffered response that was prepared for storage.
type storedResponse struct {
	record       Record
	stored       bool
	key          string
	vary         []string
	fingerprint  string
	etag         string
	lastModified time.Time
}

// storeBuffered builds a cache record from a buffered response and, when
// persist is true, stores it if the response's directives allow it. HEAD
// responses use persist=false so their validators can be computed without
// storing a record whose body may have been suppressed. The recorder's live
// header map is updated with the Vary fields and fallback Cache-Control that
// must also be sent to the client.
func (m *cacheMiddleware) storeBuffered(r *http.Request, keyBase string, recorder *cacheResponseRecorder, now time.Time, persist bool) storedResponse {
	headers := http.Header(recorder.headers)
	responseVary, varyStar := ParseVary(headers.Values(httpx.HeaderVary))
	if varyStar {
		return storedResponse{}
	}

	vary := UnionFields(m.cfg.Vary)
	if m.respectOrigin {
		vary = UnionFields(m.cfg.Vary, responseVary)
		if hasContentEncoding(headers) {
			// Encoded bodies must never be served to clients that did not
			// negotiate the coding, even when the origin forgot Vary.
			vary = UnionFields(vary, []string{httpx.HeaderAcceptEncoding})
			mergeVaryHeaders(headers, []string{httpx.HeaderAcceptEncoding})
			mergeVaryHeaders(recorder.Header(), []string{httpx.HeaderAcceptEncoding})
		}
	}
	headerVary := vary
	if m.cacheAuthenticated {
		headerVary = UnionFields(headerVary, identityVaryFields)
	}
	mergeVaryHeaders(headers, headerVary)
	mergeVaryHeaders(recorder.Header(), headerVary)

	if m.respectOrigin &&
		headers.Get(httpx.HeaderCacheControl) == "" && headers.Get(httpx.HeaderExpires) == "" {
		headers.Set(httpx.HeaderCacheControl, m.cacheControl)
		recorder.Header().Set(httpx.HeaderCacheControl, m.cacheControl)
	}

	owner, hasOwner := mwutil.ETagOwnerFromContext(r.Context())
	staticTag := ""
	algorithm := ""
	if hasOwner {
		staticTag = owner.StaticValidator()
		algorithm = owner.Algorithm
	}
	encoded := hasContentEncoding(headers)
	encoding := headers.Get(httpx.HeaderContentEncoding)
	if !encoded {
		if info, ok := mwutil.CompressionInfoFromContext(r.Context()); ok &&
			info.Encoding != "" && info.CanEncode != nil && info.CanEncode(headers) {
			encoded = true
			encoding = info.Encoding
		}
	}
	eTag := headers.Get(httpx.HeaderETag)
	if staticTag != "" {
		switch {
		case encoded:
			eTag = mwutil.StaticCodingETag(staticTag, encoding, algorithm)
			headers.Set(httpx.HeaderETag, eTag)
		case eTag == "":
			eTag = staticTag
			if hasOwner && (owner.Weak || owner.ForcedWeak) {
				eTag = weakStaticETag(eTag)
			}
			headers.Set(httpx.HeaderETag, eTag)
		}
	}
	if eTag == "" && zconfig.OrDefault(m.cfg.ETag, true) {
		hash := sha256.Sum256(recorder.Buf.Bytes())
		base := fmt.Sprintf(`"%s"`, hex.EncodeToString(hash[:]))
		if encoded {
			if algorithm == "" {
				algorithm = "fnv"
			}
			eTag = mwutil.StaticCodingETag(base, encoding, algorithm)
		} else {
			eTag = base
		}
		headers.Set(httpx.HeaderETag, eTag)
	}
	lastModified := lastModifiedFrom(headers)
	if lastModified.IsZero() && zconfig.OrDefault(m.cfg.LastModified, true) {
		lastModified = now.UTC().Truncate(time.Second)
		headers.Set(httpx.HeaderLastModified, lastModified.Format(http.TimeFormat))
	}

	record := Record{
		StatusCode:      recorder.Status,
		Headers:         recorder.headers,
		Body:            slices.Clone(recorder.Buf.Bytes()),
		ETag:            eTag,
		StaticValidator: staticTag,
		LastModified:    lastModified,
		StoredAt:        now,
		VaryHeaders:     extractVaryHeaders(r, vary),
	}

	d := ParseCacheControl(headers.Values(httpx.HeaderCacheControl))
	fresh := m.cfg.DefaultTTL
	if m.respectOrigin {
		fresh = d.FreshnessLifetime(headers, m.cfg.DefaultTTL, now)
	}
	ttl := m.cfg.DefaultTTL
	if m.staleTTL > 0 {
		ttl += m.staleTTL
	}
	if m.respectOrigin {
		ttl = d.StorableTTL(fresh, hasValidators(record), m.cfg.DefaultTTL)
	}

	variantKey := ""
	fingerprint := m.variantFingerprint(vary, r)
	stored := false
	if persist && ttl > 0 {
		namespace, writeMeta, err := m.namespaceForStore(r, vary)
		if err != nil {
			log.FromContext(r.Context()).ErrorContext(r.Context(), "Cache namespace generation failed", "error", err, "method", r.Method, "path", r.URL.Path)
		} else {
			variantKey = m.variantKey(keyBase, namespace, vary, r)
			ctx := context.WithoutCancel(r.Context())

			var metaErr error
			if writeMeta {
				metaErr = m.store.Set(ctx, metaCacheKey(keyBase), newMetaRecord(vary, namespace, now), max(ttl, time.Hour))
			}
			varErr := m.store.Set(ctx, variantKey, record, ttl)
			if metaErr != nil {
				log.FromContext(r.Context()).ErrorContext(r.Context(), "Cache meta store set failed", "error", metaErr, "method", r.Method, "path", r.URL.Path)
			}
			if varErr != nil {
				log.FromContext(r.Context()).ErrorContext(r.Context(), "Cache store set failed", "error", varErr, "method", r.Method, "path", r.URL.Path)
			}
			stored = varErr == nil && (!writeMeta || metaErr == nil)

			// An invalidation may have raced with this store. Re-read the shared
			// epoch; if it changed, remove the entries written under the previous
			// token so they cannot be served.
			if stored {
				if state, ok := requestCacheEpoch(r); ok {
					current, epochErr := readEpoch(ctx, m.store, state.base)
					if epochErr != nil {
						log.FromContext(r.Context()).ErrorContext(r.Context(), "Cache epoch recheck failed", "error", epochErr, "method", r.Method, "path", r.URL.Path)
					}
					if epochErr != nil || current != state.token {
						if delErr := m.store.Delete(ctx, variantKey); delErr != nil {
							log.FromContext(r.Context()).ErrorContext(r.Context(), "Cache store delete failed", "error", delErr, "method", r.Method, "path", r.URL.Path)
						}
						if writeMeta {
							if delErr := m.store.Delete(ctx, metaCacheKey(keyBase)); delErr != nil {
								log.FromContext(r.Context()).ErrorContext(r.Context(), "Cache meta store delete failed", "error", delErr, "method", r.Method, "path", r.URL.Path)
							}
						}
						stored = false
					}
				}
			}
		}
	}

	return storedResponse{
		record:       record,
		stored:       stored,
		key:          variantKey,
		vary:         vary,
		fingerprint:  fingerprint,
		etag:         eTag,
		lastModified: lastModified,
	}
}

// namespaceForStore returns the metadata namespace to use for a variant and
// whether the metadata record must be written. A request that read metadata
// with the same Vary fields reuses its namespace. A new or changed Vary set
// rotates the namespace so variants written under the previous metadata
// generation become unreachable.
func (m *cacheMiddleware) namespaceForStore(r *http.Request, vary []string) (string, bool, error) {
	if state, ok := requestCacheMetaState(r); ok && state.namespace != "" && slices.Equal(state.vary, vary) {
		return state.namespace, false, nil
	}
	namespace, err := newCacheNamespace()
	if err != nil {
		return "", false, err
	}
	return namespace, true, nil
}
