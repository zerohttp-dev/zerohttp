package fixture

import (
	"net/http"
	"time"
)

func (s *State) cacheHit(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	w.Header().Set("Cache-Status", "upstream; hit")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.hitCalls.next()})
}

func (s *State) cacheNoStore(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.noStoreCalls.next()})
}

func (s *State) cacheInvalidMaxAge(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "max-age=invalid")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.invalidCalls.next()})
}

func (s *State) cacheCookie(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    "abc",
		Path:     "/",
		Secure:   true,
		HttpOnly: true,
	})
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.cookieCalls.next()})
}

func (s *State) cacheVary(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	w.Header().Set("Vary", "Accept-Language")
	s.writeJSON(w, http.StatusOK, map[string]any{
		"lang": r.Header.Get("Accept-Language"),
		"call": s.varyCalls.next(),
	})
}

func (s *State) cacheConditional(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	w.Header().Set("ETag", `"v1"`)
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.conditionalCalls.next()})
}

func (s *State) cacheInvalidateGet(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.invalidateCalls.next()})
}

func (s *State) cacheInvalidatePost(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (s *State) cachePrivate(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "private, max-age=60")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.privateCalls.next()})
}

func (s *State) cacheVaryStar(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	w.Header().Set("Vary", "*")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.varyStarCalls.next()})
}

func (s *State) cacheCookieDefault(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    "abc",
		Path:     "/",
		Secure:   true,
		HttpOnly: true,
	})
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.cookieDefaultCalls.next()})
}

func (s *State) cacheHead(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.headCalls.next()})
}

func (s *State) cacheOnlyIfCached(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.onlyIfCachedCalls.next()})
}

func (s *State) cacheRequestBypass(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.requestBypassCalls.next()})
}

func (s *State) cacheInvalidateStatusGet(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.invalidateStatusCalls.next()})
}

func (s *State) cacheInvalidateStatusPost(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Test-Fail") == "1" {
		http.Error(w, "origin failure", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *State) cachePrivateAllowed(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "private, max-age=60")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.privateAllowedCalls.next()})
}

func (s *State) cacheAuth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.authCalls.next()})
}

func (s *State) cacheAuthAllowed(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.authAllowedCalls.next()})
}

func (s *State) cacheModifiedSince(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	w.Header().Set("Last-Modified", "Wed, 21 Oct 2015 07:28:00 GMT")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.modifiedSinceCalls.next()})
}

func (s *State) cacheBypassHeader(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.bypassHeaderCalls.next()})
}

func (s *State) cacheStatus404(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	s.writeJSON(w, http.StatusNotFound, map[string]any{"call": s.status404Calls.next()})
}

func (s *State) cacheMaxBody(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call": s.maxBodyCalls.next(),
		"pad":  "0123456789abcdef",
	})
}

func (s *State) cacheExcluded(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.excludedCalls.next()})
}

func (s *State) cacheVaryMulti(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	w.Header().Set("Vary", "Accept-Language, X-Tenant")
	s.writeJSON(w, http.StatusOK, map[string]any{
		"lang":   r.Header.Get("Accept-Language"),
		"tenant": r.Header.Get("X-Tenant"),
		"call":   s.varyMultiCalls.next(),
	})
}

func (s *State) cacheInvalidateVariantsGet(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	w.Header().Set("Vary", "Accept-Language")
	s.writeJSON(w, http.StatusOK, map[string]any{
		"lang": r.Header.Get("Accept-Language"),
		"call": s.invalidateVariantCalls.next(),
	})
}

func (s *State) cacheInvalidateVariantsPost(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (s *State) cacheNoCacheResponse(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.noCacheResponseCalls.next()})
}

func (s *State) cacheSMaxAgePrecedence(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "max-age=0, s-maxage=60")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.smaxAgePrecedenceCalls.next()})
}

func (s *State) cacheSMaxAgeZero(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "max-age=60, s-maxage=0")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.smaxAgeZeroCalls.next()})
}

func (s *State) cacheExpiresFuture(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Expires", time.Now().Add(time.Hour).UTC().Format(http.TimeFormat))
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.expiresFutureCalls.next()})
}

func (s *State) cacheExpiresPast(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Expires", "Wed, 21 Oct 2015 07:28:00 GMT")
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.expiresPastCalls.next()})
}

// cacheSWR serves a response that is immediately stale but may be served from
// the stale-while-revalidate window while a background refresh runs.
func (s *State) cacheSWR(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=0, stale-while-revalidate=60")
	// A response that is never fresh needs a validator to be stored. Set one
	// explicitly instead of relying on automatic ETag generation, which runs
	// after the storable check.
	w.Header().Set("ETag", `"swr-v1"`)
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.cacheSWRCalls.next()})
}

// cacheSIE stores a successful response, then fails so a stale request can
// fall back to the stored copy.
func (s *State) cacheSIE(w http.ResponseWriter, _ *http.Request) {
	call := s.cacheSIECalls.next()
	if call > 1 {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{
			"status": http.StatusInternalServerError,
			"detail": "origin failure",
		})
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=0, stale-if-error=60")
	w.Header().Set("ETag", `"sie-v1"`)
	s.writeJSON(w, http.StatusOK, map[string]any{"call": call})
}

// cacheWindow has a one-second stale window. A request after the window must
// be revalidated instead of served stale.
func (s *State) cacheWindow(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=0, stale-while-revalidate=1")
	w.Header().Set("ETag", `"window-v1"`)
	s.writeJSON(w, http.StatusOK, map[string]any{"call": s.cacheWindowCalls.next()})
}
