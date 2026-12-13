package zerohttp

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
)

// BenchmarkAltSvcHeaderRead compares the atomic pointer used to read the
// Alt-Svc value with the server lock it replaced.
func BenchmarkAltSvcHeaderRead(b *testing.B) {
	value := `h3=":443"; ma=86400`
	var ptr atomic.Pointer[string]
	ptr.Store(&value)

	var mu sync.RWMutex
	locked := value

	b.Run("AtomicPointer", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if v := ptr.Load(); v != nil {
				_ = *v
			}
		}
	})
	b.Run("RWMutex", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			mu.RLock()
			_ = locked
			mu.RUnlock()
		}
	})
}

// BenchmarkRoutePattern shows that a routed request resolves in constant time
// while a request that ServeMux has not routed scans the mux. The latter runs
// only for unmatched and OPTIONS requests.
func BenchmarkRoutePattern(b *testing.B) {
	handler := HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return nil
	})

	for _, routes := range []int{1, 100, 1000} {
		router := NewRouter()
		router.GET("/users/{id}", handler)
		for i := 0; i < routes; i++ {
			router.GET("/static/"+strconv.Itoa(i), handler)
		}

		routed := httptest.NewRequest(http.MethodGet, "/users/42", nil)
		routed.Pattern = "/users/{id}"
		raw := httptest.NewRequest(http.MethodGet, "/users/42", nil)

		b.Run("Routed_"+strconv.Itoa(routes), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_, _ = router.RoutePattern(routed)
			}
		})
		b.Run("Resolve_"+strconv.Itoa(routes), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_, _ = router.RoutePattern(raw)
			}
		})
	}
}

// BenchmarkRoutes measures route introspection allocations as the table grows.
func BenchmarkRoutes(b *testing.B) {
	handler := HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return nil
	})

	for _, routes := range []int{10, 100, 1000} {
		router := NewRouter()
		for i := 0; i < routes; i++ {
			router.GET("/static/"+strconv.Itoa(i), handler)
		}

		b.Run("Routes_"+strconv.Itoa(routes), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = router.Routes()
			}
		})
	}
}

// BenchmarkOriginalPathFastPath compares the origin-form fast path with the
// url.ParseRequestURI fallback it replaced for the common case.
func BenchmarkOriginalPathFastPath(b *testing.B) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/users?limit=10", nil)
	req.URL.Path = "/users"

	escaped := httptest.NewRequest(http.MethodGet, "/public%2Fusers?limit=10", nil)
	escaped.URL.Path = "/users"

	b.Run("OriginForm", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = mwutil.OriginalPath(req)
		}
	})
	b.Run("Escaped", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = mwutil.OriginalPath(escaped)
		}
	})
	b.Run("ParseRequestURI", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, _ = url.ParseRequestURI("/api/v1/users?limit=10")
		}
	})
}

// BenchmarkConfigRead compares the shared pointer returned by configHolder
// with the full Config copy it replaced.
func BenchmarkConfigRead(b *testing.B) {
	router := NewRouter()
	holder := router.(*defaultRouter).config

	b.Run("Pointer", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = holder.get()
		}
	})
	b.Run("Copy", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			cfg := holder.cfg
			_ = cfg.RequestID.Header
			runtime.KeepAlive(cfg)
		}
	})
}

// BenchmarkHEADResponse compares HEAD with GET. HEAD handlers write a body
// that net/http discards, so the response must not buffer it.
func BenchmarkHEADResponse(b *testing.B) {
	body := make([]byte, 1024)
	router := NewRouter()
	router.GET("/test", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		_, err := w.Write(body)
		return err
	}))

	for _, method := range []string{http.MethodGet, http.MethodHead} {
		req := httptest.NewRequest(method, "/test", nil)
		b.Run(method, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(body)))
			for b.Loop() {
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
			}
		})
	}
}
