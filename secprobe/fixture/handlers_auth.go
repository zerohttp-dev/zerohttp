package fixture

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.zerohttp.dev/zerohttp/v2/middleware/apikeyauth"
	"go.zerohttp.dev/zerohttp/v2/middleware/basicauth"
	"go.zerohttp.dev/zerohttp/v2/middleware/csrf"
	"go.zerohttp.dev/zerohttp/v2/middleware/hmacauth"
	"go.zerohttp.dev/zerohttp/v2/middleware/jwtauth"
)

// signFixtureHS256 signs a raw JOSE header and payload with the fixture JWT
// secret. Tests use it to mint tokens that a conforming validator must reject.
func signFixtureHS256(headerJSON, payloadJSON string) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(headerJSON))
	body := base64.RawURLEncoding.EncodeToString([]byte(payloadJSON))
	mac := hmac.New(sha256.New, []byte(jwtSecret))
	mac.Write([]byte(header + "." + body))
	return header + "." + body + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// jwtCritToken mints a correctly signed HS256 token whose header carries an
// unsupported crit extension. A conforming validator must reject it.
func (s *State) jwtCritToken(w http.ResponseWriter, _ *http.Request) {
	token := signFixtureHS256(
		`{"alg":"HS256","typ":"JWT","crit":["exp"]}`,
		`{"iss":"secprobe","aud":"secprobe-tests","sub":"alice","exp":4102444800}`,
	)
	s.writeJSON(w, http.StatusOK, map[string]any{"token": token})
}

// jwtDuplicateExpTokens mints tokens with a duplicated exp claim. RFC 7519
// permits a parser to use the lexically last duplicate, so the pair reports
// which value wins deterministically.
func (s *State) jwtDuplicateExpTokens(w http.ResponseWriter, _ *http.Request) {
	const (
		header = `{"alg":"HS256","typ":"JWT"}`
		prefix = `{"iss":"secprobe","aud":"secprobe-tests","sub":"alice",`
	)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"last_valid":   signFixtureHS256(header, prefix+`"exp":1,"exp":4102444800}`),
		"last_expired": signFixtureHS256(header, prefix+`"exp":4102444800,"exp":1}`),
	})
}

// jwtDuplicateAudienceTokens mints tokens with a duplicated aud claim. The
// lexically last value decides whether the audience is accepted.
func (s *State) jwtDuplicateAudienceTokens(w http.ResponseWriter, _ *http.Request) {
	const (
		header = `{"alg":"HS256","typ":"JWT"}`
		suffix = `,"sub":"alice","exp":4102444800}`
	)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"last_valid":   signFixtureHS256(header, `{"iss":"secprobe","aud":"evil","aud":"secprobe-tests"`+suffix),
		"last_invalid": signFixtureHS256(header, `{"iss":"secprobe","aud":"secprobe-tests","aud":"evil"`+suffix),
	})
}

func (s *State) mtlsEcho(w http.ResponseWriter, r *http.Request) {
	payload := map[string]any{"ok": true, "cert": false}
	if r.TLS != nil && len(r.TLS.PeerCertificates) > 0 {
		payload["cert"] = true
		payload["subject"] = r.TLS.PeerCertificates[0].Subject.CommonName
	}
	s.writeJSON(w, http.StatusOK, payload)
}

func (s *State) idemEcho(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call":   s.idemCalls.next(),
		"method": r.Method,
		"body":   string(body),
	})
}

// idemConcurrent fires identical idempotent requests in parallel and reports
// how many succeeded and how many distinct responses came back.
func (s *State) idemConcurrent(w http.ResponseWriter, r *http.Request) {
	const requests = 4
	type outcome struct {
		status int
		body   string
	}
	results := make(chan outcome, requests)
	var wg sync.WaitGroup
	for range requests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status, _, body := s.selfPost(r, "/tests/idempotency/one", "concurrent-key", "{}")
			results <- outcome{status: status, body: body}
		}()
	}
	wg.Wait()
	close(results)

	ok := 0
	bodies := make(map[string]bool)
	for result := range results {
		if result.status == http.StatusOK {
			ok++
		}
		bodies[result.body] = true
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok_statuses": ok,
		"distinct":    len(bodies),
	})
}

func (s *State) selfPost(r *http.Request, path, key, body string) (int, string, string) {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, "http://"+r.Host+path, strings.NewReader(body))
	if err != nil {
		return 0, "", err.Error()
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err.Error()
	}
	defer resp.Body.Close()
	responseBody, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header.Get("Retry-After"), string(responseBody)
}

func (s *State) idemSetCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    "abc",
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
	w.Header().Set("X-Handler-Marker", "kept")
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call": s.idemCalls.next(),
		"body": string(body),
	})
}

func (s *State) idemFail(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Test-Fail") == "1" {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"call":  s.idemCalls.next(),
			"error": "origin failure",
		})
		return
	}
	s.idemEcho(w, r)
}

func (s *State) idemCreated(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Location", "/tests/idempotency/created/1")
	s.writeJSON(w, http.StatusCreated, map[string]any{
		"call": s.idemCalls.next(),
		"body": string(body),
	})
}

func (s *State) idemGateway(w http.ResponseWriter, _ *http.Request) {
	s.writeJSON(w, http.StatusGatewayTimeout, map[string]any{
		"call":  s.idemCalls.next(),
		"error": "gateway timeout",
	})
}

func (s *State) jwtEcho(w http.ResponseWriter, r *http.Request) {
	claims := jwtauth.GetClaims(r)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"sub": claims.Subject(),
		"iss": claims.Issuer(),
	})
}

func (s *State) jwtLogin(w http.ResponseWriter, _ *http.Request) {
	jwtauth.SetCookie(w, jwtValidToken, s.jwtTokenConfig)
	jwtauth.SetRefreshCookie(w, jwtRefreshToken, s.jwtTokenConfig)
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "logged_in": true})
}

func (s *State) csrfEcho(w http.ResponseWriter, r *http.Request) {
	token := csrf.Get(r)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call":      s.csrfCalls.next(),
		"ok":        true,
		"token_set": token != "",
	})
}

func (s *State) signedEcho(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call":  s.signedURLCalls.next(),
		"ok":    true,
		"query": r.URL.RawQuery,
	})
}

func (s *State) basicAuthEcho(w http.ResponseWriter, r *http.Request) {
	user, ok := basicauth.GetIdentity(r)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call": s.basicAuthCalls.next(),
		"ok":   true,
		"user": user,
		"auth": ok,
	})
}

func (s *State) apiKeyEcho(w http.ResponseWriter, r *http.Request) {
	identity, ok := apikeyauth.GetIdentity(r)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call":   s.apiKeyCalls.next(),
		"ok":     true,
		"id":     identity.KeyID,
		"scopes": identity.Scopes,
		"auth":   ok,
	})
}

func (s *State) hmacEcho(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call":  s.hmacCalls.next(),
		"ok":    true,
		"key":   hmacauth.GetAccessKeyID(r),
		"query": r.URL.RawQuery,
	})
}
