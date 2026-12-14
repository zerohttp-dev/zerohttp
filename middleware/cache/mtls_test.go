package cache

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func mtlsRequest(name string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/me", nil)
	if name != "" {
		req.TLS = &tls.ConnectionState{
			PeerCertificates: []*x509.Certificate{{Raw: []byte(name)}},
		}
	}
	return req
}

func TestCache_MTLSRequestsBypassSharedCache(t *testing.T) {
	var calls atomic.Int32

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		if r.TLS != nil && len(r.TLS.PeerCertificates) > 0 {
			_, _ = w.Write(r.TLS.PeerCertificates[0].Raw)
			return
		}
		_, _ = w.Write([]byte("anonymous"))
	})

	h := New(Config{DefaultTTL: time.Minute})(handler)

	do := func(name string) string {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, mtlsRequest(name))
		return rec.Body.String()
	}

	zhtest.AssertEqual(t, "alice", do("alice"))
	zhtest.AssertEqual(t, "bob", do("bob"))
	zhtest.AssertEqual(t, "anonymous", do(""))
	zhtest.AssertEqual(t, int32(3), calls.Load())

	// The anonymous response was stored, but the certificate requests were
	// never stored or served from the shared cache.
	zhtest.AssertEqual(t, "anonymous", do(""))
	zhtest.AssertEqual(t, int32(3), calls.Load())
}

func TestCache_MTLSIdentitiesArePartitioned(t *testing.T) {
	var calls atomic.Int32

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		if r.TLS != nil && len(r.TLS.PeerCertificates) > 0 {
			_, _ = w.Write(r.TLS.PeerCertificates[0].Raw)
			return
		}
		_, _ = w.Write([]byte("anonymous"))
	})

	h := New(Config{
		DefaultTTL:         time.Minute,
		CacheAuthenticated: new(true),
	})(handler)

	do := func(name string) string {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, mtlsRequest(name))
		return rec.Body.String()
	}

	zhtest.AssertEqual(t, "alice", do("alice"))
	zhtest.AssertEqual(t, "alice", do("alice"))
	zhtest.AssertEqual(t, int32(1), calls.Load())

	zhtest.AssertEqual(t, "bob", do("bob"))
	zhtest.AssertEqual(t, "bob", do("bob"))
	zhtest.AssertEqual(t, int32(2), calls.Load())

	zhtest.AssertEqual(t, "anonymous", do(""))
	zhtest.AssertEqual(t, "anonymous", do(""))
	zhtest.AssertEqual(t, int32(3), calls.Load())
}

func TestCache_SplitCredentialHeaderBypasses(t *testing.T) {
	var calls atomic.Int32

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		_, _ = w.Write([]byte("private"))
	})

	h := New(Config{
		DefaultTTL:           time.Minute,
		BypassRequestHeaders: []string{httpx.HeaderXAPIKey},
	})(handler)

	do := func() {
		req := httptest.NewRequest(http.MethodGet, "/private", nil)
		req.Header.Add(httpx.HeaderCookie, "")
		req.Header.Add(httpx.HeaderCookie, "session=mallory")
		req.Header.Add(httpx.HeaderXAPIKey, "")
		req.Header.Add(httpx.HeaderXAPIKey, "secret")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		zhtest.AssertEqual(t, http.StatusOK, rec.Code)
		zhtest.AssertEqual(t, "private", rec.Body.String())
	}

	do()
	do()
	zhtest.AssertEqual(t, int32(2), calls.Load())
}
