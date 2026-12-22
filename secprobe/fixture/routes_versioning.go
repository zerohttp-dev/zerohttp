package fixture

import (
	"net/http"
	"strings"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/cors"
	"go.zerohttp.dev/zerohttp/v2/versioning"
)

// Versioning fixture. v1 is deprecated, v2 is current, and v3 is retired.
// The public paths are unversioned; the middleware rewrites them to a version
// group before routing.
const (
	versioningMediaType       = "application/vnd.secprobe.{version}+json"
	versioningDeprecationLink = "https://example.com/migrate-to-v2"
)

func (s *State) registerVersioning(app *zh.Server) {
	v := versioning.New(versioning.Config{
		Current:   "v2",
		MediaType: versioningMediaType,
		ExcludedPaths: []string{
			"/tests/versioning/excluded",
			"/tests/versioning/prefix/",
			"/tests/versioning/metrics*",
		},
		Versions: []versioning.Version{
			{
				Name: "v1",
				Deprecation: versioning.Deprecation{
					Since:  time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC),
					Sunset: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC),
					Link:   versioningDeprecationLink,
				},
				Successor: "/v2/tests/versioning/users",
			},
			{Name: "v2"},
			{Name: "v3", Retired: true, Successor: "/v2/tests/versioning/users"},
		},
	})

	if !s.groupDisabled("versioning") {
		negotiate := v.Middleware()
		app.Pre(func(next http.Handler) http.Handler {
			versioned := negotiate(next)
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if isVersioningPath(r.URL.Path) {
					versioned.ServeHTTP(w, r)
					return
				}
				next.ServeHTTP(w, r)
			})
		})
	}

	v1 := v.Group(app, "v1")
	v1.GET("/tests/versioning/users", s.versionEcho("v1"))

	v2 := v.Group(app, "v2")
	v2.GET("/tests/versioning/users", s.versionEcho("v2"))
	v2.GET("/tests/versioning/prefix-other", s.versionEcho("v2"))
	v2.GET("/tests/versioning/redirect", s.versionRedirect("/v2/tests/versioning/target"))
	v2.GET("/tests/versioning/redirect-scheme-relative", s.versionRedirect("/v2//evil.example/x"))
	v2.GET("/tests/versioning/no-content", http.HandlerFunc(s.versionNoContent))
	v2.GET("/tests/versioning/json-charset", http.HandlerFunc(s.versionJSONCharset))
	v2.GET("/tests/versioning/composition-cors", s.versionEcho("v2"), s.middleware("cors", cors.New(cors.Config{
		AllowedOrigins: []string{"https://app.example"},
	})))

	v3 := v.Group(app, "v3")
	v3.GET("/tests/versioning/users", s.versionEcho("v3"))

	// Endpoints that bypass negotiation through ExcludedPaths. They are
	// registered directly so a response proves the middleware did not rewrite
	// the path.
	app.GET("/tests/versioning/excluded", http.HandlerFunc(s.versionExcluded))
	app.GET("/tests/versioning/prefix", http.HandlerFunc(s.versionExcluded))
	app.GET("/tests/versioning/prefix/item", http.HandlerFunc(s.versionExcluded))
	app.GET("/tests/versioning/metrics", http.HandlerFunc(s.versionExcluded))
	app.GET("/tests/versioning/metrics-admin", http.HandlerFunc(s.versionExcluded))
}

// isVersioningPath reports whether path belongs to the versioning namespace.
// The middleware rewrites every unversioned path, so installing it globally in
// the fixture would rewrite the other groups' routes. This scopes it to
// /tests/versioning and to routes carrying a version segment before that
// namespace, for example /v1/tests/versioning/users or /V1/tests/versioning/users.
func isVersioningPath(path string) bool {
	if path == "/tests/versioning" || strings.HasPrefix(path, "/tests/versioning/") {
		return true
	}
	_, rest, ok := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	if !ok {
		return false
	}
	return rest == "tests/versioning" || strings.HasPrefix(rest, "tests/versioning/")
}
