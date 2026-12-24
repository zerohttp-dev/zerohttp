package fixture

import (
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"go.zerohttp.dev/zerohttp/v2/middleware/prefer"
	"go.zerohttp.dev/zerohttp/v2/middleware/securityheaders"
)

func (s *State) framingEcho(w http.ResponseWriter, r *http.Request) {
	authorization := r.Header.Get("Authorization")
	s.writeJSON(w, http.StatusOK, map[string]any{
		"authorization":     authorization,
		"folded":            strings.Contains(authorization, "X-Ignored"),
		"x_ignored_present": r.Header.Get("X-Ignored") != "",
	})
}

func (s *State) preferEcho(w http.ResponseWriter, r *http.Request) {
	preferences, ok := prefer.FromContext(r.Context())
	prefer.Apply(w, preferences, prefer.RespondAsync, prefer.Wait, prefer.Handling, prefer.Return)
	waitSeconds := 0
	if preferences.HasWait {
		waitSeconds = int(preferences.Wait / time.Second)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"parsed":        ok,
		"respond_async": preferences.RespondAsync,
		"has_wait":      preferences.HasWait,
		"wait_seconds":  waitSeconds,
		"handling":      preferences.Handling,
		"return":        preferences.Return,
		"unknown":       len(preferences.Unknown),
		"invalid":       len(preferences.Invalid),
	})
}

// roundTripFunc adapts a function to http.RoundTripper, so the reverse proxy
// can use an in-process upstream handler.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func (s *State) proxyEcho(w http.ResponseWriter, r *http.Request) {
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
	}
	if r.URL.Path == "/tests/reverseproxy/hop-response" {
		w.Header().Set("Connection", "X-Hop")
		w.Header().Set("X-Hop", "secret")
		w.Header().Set("Set-Cookie", "upstream_session=fake; Path=/")
	}
	query := r.URL.Query()
	xff := r.Header.Get("X-Forwarded-For")
	xfh := r.Header.Get("X-Forwarded-Host")
	s.writeJSON(w, http.StatusOK, map[string]any{
		"method":              r.Method,
		"path":                r.URL.Path,
		"raw_query":           r.URL.RawQuery,
		"host":                r.Host,
		"body":                string(body),
		"content_type":        r.Header.Get("Content-Type"),
		"xff":                 xff,
		"xfh":                 xfh,
		"xfh_loopback":        strings.HasPrefix(xfh, "127.0.0.1:"),
		"xfp":                 r.Header.Get("X-Forwarded-Proto"),
		"forwarded_present":   r.Header.Get("Forwarded") != "",
		"x_forwarded_present": r.Header.Get("X-Forwarded") != "",
		"x_real_ip_present":   r.Header.Get("X-Real-IP") != "",
		"x_internal_present":  r.Header.Get("X-Internal") != "",
		"x_added":             r.Header.Get("X-Added"),
		"x_secret_present":    r.Header.Get("X-Secret") != "",
		"x_hop_present":       r.Header.Get("X-Hop") != "",
		"tenant":              query.Get("tenant"),
		"tenant_count":        len(query["tenant"]),
		"a":                   query.Get("a"),
	})
}

func (s *State) corsEcho(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"handler": "app",
		"method":  r.Method,
		"origin":  r.Header.Get("Origin"),
		"allowed": w.Header().Get("Access-Control-Allow-Origin") != "",
	})
}

func (s *State) nonceEcho(w http.ResponseWriter, r *http.Request) {
	nonce := securityheaders.GetCSPNonce(r)
	csp := w.Header().Get("Content-Security-Policy")
	if csp == "" {
		csp = w.Header().Get("Content-Security-Policy-Report-Only")
	}
	decoded, err := base64.StdEncoding.DecodeString(nonce)
	s.nonceMu.Lock()
	repeated := nonce != "" && nonce == s.lastNonce
	s.lastNonce = nonce
	s.nonceMu.Unlock()
	s.writeJSON(w, http.StatusOK, map[string]any{
		"nonce":     nonce,
		"in_csp":    nonce != "" && strings.Contains(csp, nonce),
		"nonce_ok":  err == nil && len(decoded) == 16,
		"nonce_len": len(nonce),
		"repeated":  repeated,
	})
}

func (s *State) hostEcho(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{"host": r.Host})
}

func (s *State) realIPEcho(w http.ResponseWriter, r *http.Request) {
	ip := r.RemoteAddr
	if host, _, err := net.SplitHostPort(ip); err == nil {
		ip = host
	} else {
		ip = strings.Trim(ip, "[]")
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"real_ip": ip})
}
