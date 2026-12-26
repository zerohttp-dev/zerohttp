package securityheaders

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/log"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// New creates a security headers middleware with the provided configuration
// that adds various security-related HTTP headers to responses
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("securityheaders.New", cfg); ok {
		c = user.WithDefaults()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "securityheaders")

	disabled := make(map[string]bool, len(c.DisableHeaders))
	for _, h := range c.DisableHeaders {
		disabled[http.CanonicalHeaderKey(h)] = true
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			set := func(name, value string) {
				if value != "" && !disabled[name] {
					w.Header().Set(name, value)
				}
			}

			csp := c.ContentSecurityPolicy

			// Generate CSP nonce if enabled and placeholder is present
			if c.ContentSecurityPolicyNonceEnabled && strings.Contains(csp, CSPNoncePlaceholder) {
				nonce, err := generateNonce()
				if err != nil {
					// Fail closed: emitting a CSP with a predictable nonce would
					// let an attacker's inline script run, so deny the request.
					log.FromContext(r.Context()).ErrorContext(r.Context(), "Failed to generate CSP nonce", "error", err)
					_ = problem.NewDetail(http.StatusInternalServerError, "Failed to generate security nonce").RenderAuto(w, r)
					return
				}
				csp = strings.ReplaceAll(csp, CSPNoncePlaceholder, nonce)

				// Store nonce in context for handlers to use
				r = r.WithContext(context.WithValue(
					r.Context(), c.ContentSecurityPolicyNonceContextKey, nonce))
			}

			if c.ContentSecurityPolicyReportOnly {
				set(httpx.HeaderContentSecurityPolicyReportOnly, csp)
			} else {
				set(httpx.HeaderContentSecurityPolicy, csp)
			}

			set(httpx.HeaderCrossOriginEmbedderPolicy, c.CrossOriginEmbedderPolicy)
			set(httpx.HeaderCrossOriginOpenerPolicy, c.CrossOriginOpenerPolicy)
			set(httpx.HeaderCrossOriginResourcePolicy, c.CrossOriginResourcePolicy)
			set(httpx.HeaderPermissionsPolicy, c.PermissionsPolicy)
			set(httpx.HeaderReferrerPolicy, c.ReferrerPolicy)
			set(httpx.HeaderServer, c.Server)

			// HSTS (only for HTTPS requests)
			if c.StrictTransportSecurity.MaxAge != 0 &&
				isHTTPS(r, zconfig.OrDefault(c.TrustForwardedProto, false)) {
				hstsValue := fmt.Sprintf("max-age=%d", c.StrictTransportSecurity.MaxAge)
				if c.StrictTransportSecurity.IncludeSubdomains {
					hstsValue += "; includeSubDomains"
				}
				if c.StrictTransportSecurity.PreloadEnabled {
					hstsValue += "; preload"
				}
				set(httpx.HeaderStrictTransportSecurity, hstsValue)
			}

			set(httpx.HeaderXContentTypeOptions, c.XContentTypeOptions)
			set(httpx.HeaderXFrameOptions, c.XFrameOptions)

			next.ServeHTTP(w, r)
		})
	}
}

// isHTTPS reports whether the request is over HTTPS. Forwarded protocol
// headers are honored only when trustForwarded is set, because any client can
// send them when the server is reachable directly.
func isHTTPS(r *http.Request, trustForwarded bool) bool {
	if r.TLS != nil {
		return true
	}
	if !trustForwarded {
		return false
	}
	return strings.EqualFold(r.Header.Get(httpx.HeaderXForwardedProto), "https") ||
		strings.EqualFold(r.Header.Get(httpx.HeaderXForwardedProtocol), "https")
}

// randRead is a test seam for simulating entropy failures.
var randRead = rand.Read

// generateNonce creates a random base64-encoded nonce for CSP.
// It returns an error when the system entropy source fails, so callers can
// fail closed instead of emitting a predictable nonce.
func generateNonce() (string, error) {
	b := make([]byte, 16)
	if _, err := randRead(b); err != nil {
		return "", fmt.Errorf("generate CSP nonce: %w", err)
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

// GetCSPNonce retrieves the CSP nonce from the request context.
// Returns empty string if nonce is not present.
func GetCSPNonce(r *http.Request, key ...Key) string {
	ctxKey := CSPNonceContextKey
	if len(key) > 0 {
		ctxKey = key[0]
	}
	if nonce, ok := r.Context().Value(ctxKey).(string); ok {
		return nonce
	}
	return ""
}
