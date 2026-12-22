package fixture

import (
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
)

type cookieView struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func cookieMultiSetter(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: "first", Value: "1", Path: "/", Secure: true, HttpOnly: true})
	http.SetCookie(w, &http.Cookie{Name: "second", Value: "2", Path: "/", Secure: true, HttpOnly: true})
	w.WriteHeader(http.StatusNoContent)
}

type cookieEchoResponse struct {
	First       string       `json:"first"`
	Found       bool         `json:"found"`
	All         []cookieView `json:"all"`
	HeaderCount int          `json:"header_count"`
	Headers     []string     `json:"headers"`
}

// registerCookies mounts request-parsing and response-serialization probes.
// The group is absent when disabled for the negative control.
func (s *State) registerCookies(app *zh.Server) {
	if s.groupDisabled("cookies") {
		return
	}

	app.GET("/tests/cookies/echo", http.HandlerFunc(s.cookiesEcho))
	app.GET("/tests/cookies/set-multiple", http.HandlerFunc(cookieMultiSetter))
	app.GET("/tests/cookies/set-comma", cookieSetter(&http.Cookie{
		Name:     "probe",
		Value:    "a,b",
		Path:     "/",
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}))
	app.GET("/tests/cookies/set-injection", cookieSetter(&http.Cookie{
		Name:     "probe",
		Value:    "x; Path=/evil; HttpOnly",
		Path:     "/",
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}))
	app.GET("/tests/cookies/set-newline", cookieSetter(&http.Cookie{
		Name:     "probe",
		Value:    "line\r\nbreak",
		Path:     "/",
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}))
	app.GET("/tests/cookies/set-invalid-name", cookieSetter(&http.Cookie{
		Name:     "bad name",
		Value:    "evil",
		Path:     "/",
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}))
	app.GET("/tests/cookies/set-invalid-domain", cookieSetter(&http.Cookie{
		Name:     "probe",
		Value:    "ok",
		Path:     "/",
		Domain:   "evil.example\r\nX-Injected: 1",
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}))
	app.GET("/tests/cookies/set-host-prefix", cookieSetter(&http.Cookie{
		Name:     "__Host-session",
		Value:    "v",
		Path:     "/",
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}))
	app.GET("/tests/cookies/set-secure-prefix", cookieSetter(&http.Cookie{
		Name:     "__Secure-session",
		Value:    "v",
		Path:     "/tests/cookies",
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}))
	app.GET("/tests/cookies/set-scoped", cookieSetter(&http.Cookie{
		Name:     "probe",
		Value:    "v",
		Path:     "/tests/cookies",
		Domain:   "example.com",
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}))
	app.GET("/tests/cookies/set-samesite-none", cookieSetter(&http.Cookie{ //nolint:gosec // SameSite=None is the behavior under test; Secure is set as browsers require.
		Name:     "probe",
		Value:    "v",
		Path:     "/",
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteNoneMode,
	}))
	app.GET("/tests/cookies/delete", cookieSetter(&http.Cookie{
		Name:     "session",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	}))
}

// cookiesEcho reports the cookies net/http parsed from every Cookie header
// line. The first value is what http.Request.Cookie returns, which is the
// binding point for session cookies.
func (s *State) cookiesEcho(w http.ResponseWriter, r *http.Request) {
	response := cookieEchoResponse{
		All:     make([]cookieView, 0),
		Headers: r.Header.Values("Cookie"),
	}
	if len(response.Headers) == 0 {
		response.Headers = []string{}
	}
	response.HeaderCount = len(response.Headers)

	if cookie, err := r.Cookie("session"); err == nil {
		response.First = cookie.Value
		response.Found = true
	}
	for _, cookie := range r.Cookies() {
		response.All = append(response.All, cookieView{Name: cookie.Name, Value: cookie.Value})
	}

	s.writeJSON(w, http.StatusOK, response)
}

func cookieSetter(cookie *http.Cookie) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.SetCookie(w, cookie)
		w.WriteHeader(http.StatusNoContent)
	})
}
