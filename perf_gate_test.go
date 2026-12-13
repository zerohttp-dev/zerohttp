package zerohttp

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
)

// Allocation gates keep per-request introspection and the context-bound data
// plane from regressing into per-call copies, allocations, or reparsing. The
// thresholds are slightly above the measured steady state on Go 1.27 so a
// toolchain difference does not fail the gate, while a new per-call allocation
// still does.
const (
	gateRoutePattern = 4
	gateRouteHandler = 1
	gateRouteChain   = 2
	gateRoutes       = 4
	gateParam        = 1
	gateOriginalPath = 1
	gateBindJSON     = 32
	gateRenderJSON   = 32
	gateServeHTTP    = 2
)

type perfGateUser struct {
	Name string `json:"name"`
}

// perfGateWriter is a response writer that discards the body, so Render
// allocations are measured without httptest recorder bookkeeping.
type perfGateWriter struct {
	header http.Header
}

func (w *perfGateWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *perfGateWriter) Write(p []byte) (int, error) {
	return len(p), nil
}

func (w *perfGateWriter) WriteHeader(int) {}

func TestAllocationGates_RouteIntrospection(t *testing.T) {
	router := NewRouter()
	router.GET("/users/{id}", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return nil
	}))
	for i := range 50 {
		router.GET("/static/"+strings.Repeat("x", i), HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			return nil
		}))
	}

	matched := httptest.NewRequest(http.MethodGet, "/users/42", nil)
	matched.Pattern = "/users/{id}"
	unmatched := httptest.NewRequest(http.MethodGet, "/users/42", nil)

	assertAllocs(t, "RoutePattern matched", gateRoutePattern, func() {
		_, _ = router.RoutePattern(matched)
	})
	assertAllocs(t, "RoutePattern resolve", gateRoutePattern, func() {
		_, _ = router.RoutePattern(unmatched)
	})
	assertAllocs(t, "RoutePatternPath", gateRoutePattern, func() {
		_, _ = router.RoutePatternPath(http.MethodGet, "/users/42")
	})
	assertAllocs(t, "RouteHandler", gateRouteHandler, func() {
		_, _ = router.RouteHandler(http.MethodGet, "/users/{id}")
	})
	assertAllocs(t, "RouteMiddleware", gateRouteChain, func() {
		_ = router.RouteMiddleware(http.MethodGet, "/users/{id}")
	})
	assertAllocs(t, "Routes", gateRoutes, func() {
		_ = router.Routes()
	})
}

func TestAllocationGates_RequestDispatch(t *testing.T) {
	router := NewRouter()
	router.GET("/users/{id}", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return nil
	}))

	req := httptest.NewRequest(http.MethodGet, "/users/42", nil)
	writer := &perfGateWriter{}
	assertAllocs(t, "Router.ServeHTTP", gateServeHTTP, func() {
		writer.header = nil
		router.ServeHTTP(writer, req)
	})
}

func TestAllocationGates_DataPlane(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/users/42", nil)
	req.SetPathValue("id", "42")

	assertAllocs(t, "Param", gateParam, func() {
		_ = Param(req, "id")
	})
	assertAllocs(t, "OriginalPath", gateOriginalPath, func() {
		_ = mwutil.OriginalPath(req)
	})

	body := []byte(`{"name":"alex"}`)
	var dst perfGateUser
	assertAllocs(t, "Bind.JSON", gateBindJSON, func() {
		_ = Bind.JSON(bytes.NewReader(body), &dst)
	})

	writer := &perfGateWriter{}
	assertAllocs(t, "Render.JSON", gateRenderJSON, func() {
		writer.header = nil
		_ = Render.JSON(writer, http.StatusOK, perfGateUser{Name: "alex"})
	})
}

func assertAllocs(t *testing.T, name string, limit int, fn func()) {
	got := testing.AllocsPerRun(1000, fn)
	if got > float64(limit) {
		t.Fatalf("%s allocates %.0f objects per call, gate is %d", name, got, limit)
	}
}
