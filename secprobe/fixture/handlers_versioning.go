package fixture

import (
	"net/http"

	"go.zerohttp.dev/zerohttp/v2/versioning"
)

// versionEcho identifies the version that handled the request and exposes the
// path the client requested. OriginalPath is set by the middleware when the
// version was negotiated from a header or media type.
func (s *State) versionEcho(version string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"version":       version,
			"path":          r.URL.Path,
			"original_path": versioning.OriginalPath(r),
			"query":         r.URL.RawQuery,
			"api_version":   r.Header.Get("API-Version"),
		})
	})
}

// versionRedirect emits a Location pointing into a version-prefixed internal
// path. The middleware rewrites it back to the public path for header and
// media type negotiation.
func (s *State) versionRedirect(location string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", location)
		w.WriteHeader(http.StatusFound)
	})
}

// versionNoContent carries a JSON content type but no body, so the media type
// rewrite must leave it alone.
func (s *State) versionNoContent(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNoContent)
}

// versionJSONCharset checks that negotiation preserves media type parameters
// such as charset.
func (s *State) versionJSONCharset(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"version":"v2"}`))
}

// versionExcluded is served without negotiation. A successful response proves
// the path bypassed the middleware.
func (s *State) versionExcluded(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"excluded": true,
		"path":     r.URL.Path,
	})
}
