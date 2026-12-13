package versioning

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/apikeyauth"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

// TestMiddleware_IncludedPathsMatchRoutedPath guards against a bypass where a
// version prefix made an included protected route look unincluded before the
// version rewrite, so inclusion-scoped middleware skipped authentication.
func TestMiddleware_IncludedPathsMatchRoutedPath(t *testing.T) {
	v := New(Config{
		Current:  "v2",
		Versions: []Version{{Name: "v2"}},
	})

	app := zerohttp.New()
	app.Pre(v.Middleware())
	app.Use(apikeyauth.New(apikeyauth.Config{
		Keys:          []apikeyauth.Key{{ID: "test", Secret: "test-secret"}},
		IncludedPaths: []string{"/public/"},
	}))

	v2 := v.Group(app, "v2")
	v2.GET("/public/data", zerohttp.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	newRequest := func(target, key string) *http.Request {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		if key != "" {
			req.Header.Set("X-API-Key", key)
		}
		return req
	}

	t.Run("included path requires auth", func(t *testing.T) {
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, newRequest("/public/data", ""))
		zhtest.AssertEqual(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("version prefix does not skip auth", func(t *testing.T) {
		for _, target := range []string{"/v2/public/data", "/V2/public/data", "/2/public/data"} {
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, newRequest(target, ""))
			zhtest.AssertEqual(t, http.StatusUnauthorized, rec.Code)
		}
	})

	t.Run("valid key still reaches handler", func(t *testing.T) {
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, newRequest("/v2/public/data", "test-secret"))
		zhtest.AssertEqual(t, http.StatusNoContent, rec.Code)
	})
}
