package fixture

import (
	"net/http"
	"sort"
	"strings"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/basicauth"
	"go.zerohttp.dev/zerohttp/v2/openapi"
)

// Fixed OpenAPI credentials. The values are obvious fakes for loopback tests.
const (
	openapiSpecUser  = "secprobe-spec"
	openapiSpecPass  = "secprobe-spec-password"
	openapiRouteUser = "secprobe-route"
	openapiRoutePass = "secprobe-route-password"
)

const (
	openapiPublicItemPath    = "/tests/openapi/items/{id}"
	openapiProtectedItemPath = "/tests/openapi/protected/items/{id}"
	openapiInternalPath      = "/tests/openapi/internal/secret"
)

type openapiItemRequest struct {
	ID string `path:"id" validate:"required"`
}

type openapiItemResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// registerOpenAPI builds a small OpenAPI document from typed handlers. The
// document is served at explicit public and protected paths; the inferred
// default path is deliberately not mounted. Plain handlers, including the
// internal route and the spec routes themselves, are not documented.
func (s *State) registerOpenAPI(app *zh.Server) {
	if s.groupDisabled("openapi") {
		return
	}

	item := func(_ http.ResponseWriter, _ *http.Request, req *openapiItemRequest) (*openapiItemResponse, error) {
		return &openapiItemResponse{ID: req.ID, Name: "item-" + req.ID}, nil
	}

	app.GET(openapiPublicItemPath, openapi.Handler(
		openapi.Endpoint{OperationID: "getPublicItem", Summary: "Get an item"},
		item,
	))

	routeAuth := basicauth.New(basicauth.Config{
		Realm:       "openapi-route",
		Credentials: map[string]string{openapiRouteUser: openapiRoutePass},
	})
	app.GET(openapiProtectedItemPath, openapi.Handler(
		openapi.Endpoint{OperationID: "getProtectedItem", Summary: "Get a protected item"},
		item,
	), routeAuth)

	// A plain handler is ignored by Collect, so its path must not appear in the
	// document even though it is served by the application.
	app.GET(openapiInternalPath, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.writeJSON(w, http.StatusOK, map[string]any{"secret": "fixture-only"})
	}))

	doc, err := openapi.Collect(app, openapi.Config{
		Info: openapi.Info{
			Title:   "Secprobe OpenAPI",
			Version: "1.0.0",
		},
		Security: []openapi.Security{
			openapi.HTTPBasic("basicAuth", routeAuth),
		},
	})
	if err != nil {
		panic("openapi fixture: " + err.Error())
	}

	specAuth := basicauth.New(basicauth.Config{
		Realm:       "openapi-spec",
		Credentials: map[string]string{openapiSpecUser: openapiSpecPass},
	})
	app.GET("/tests/openapi/public.json", doc.Handler())
	app.GET("/tests/openapi/protected.json", doc.Handler(), specAuth)

	docJSON, err := doc.JSON()
	if err != nil {
		panic("openapi fixture: " + err.Error())
	}
	app.GET("/tests/openapi/summary", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		paths := make([]string, 0, len(doc.Paths))
		for path := range doc.Paths {
			paths = append(paths, path)
		}
		sort.Strings(paths)

		schemes := make([]string, 0, len(doc.Components.SecuritySchemes))
		for name := range doc.Components.SecuritySchemes {
			schemes = append(schemes, name)
		}
		sort.Strings(schemes)

		var publicSecurity, protectedSecurity any
		if item := doc.Paths[openapiPublicItemPath]; item != nil && item.Get != nil {
			publicSecurity = item.Get.Security
		}
		if item := doc.Paths[openapiProtectedItemPath]; item != nil && item.Get != nil {
			protectedSecurity = item.Get.Security
		}

		s.writeJSON(w, http.StatusOK, map[string]any{
			"openapi":            doc.OpenAPI,
			"paths":              paths,
			"security_schemes":   schemes,
			"public_security":    publicSecurity,
			"protected_security": protectedSecurity,
			"contains_internal":  strings.Contains(string(docJSON), openapiInternalPath),
			"contains_secret":    strings.Contains(string(docJSON), openapiRoutePass),
		})
	}))
}
