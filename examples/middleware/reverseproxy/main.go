package main

import (
	"context"
	"log"
	"net/http"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/reverseproxy"
)

func main() {
	app, cleanup := newApp(
		"http://localhost:8081",
		[]string{"http://localhost:8081", "http://localhost:8082"},
	)
	defer cleanup()
	log.Fatal(app.Start(context.Background()))
}

func newApp(apiTarget string, lbTargets []string) (*zh.Server, func()) {
	app := zh.New()

	// Simple API proxy with path stripping
	apiProxy := reverseproxy.NewProxy(reverseproxy.Config{
		Target:      apiTarget,
		StripPrefix: "/api",
	})
	app.RegisterShutdownHook("reverseproxy-api", func(context.Context) error {
		return apiProxy.Close()
	})
	app.Group(func(api zh.Router) {
		api.Use(apiProxy.Handler)
		api.GET("/api/{path...}", nil)
	})

	// Load balancer with health checks
	backends := make([]reverseproxy.Backend, 0, len(lbTargets))
	for _, target := range lbTargets {
		backends = append(backends, reverseproxy.Backend{
			Target:  target,
			Weight:  1,
			Healthy: new(true),
		})
	}
	lbProxy := reverseproxy.NewProxy(reverseproxy.Config{
		Targets:             backends,
		LoadBalancer:        reverseproxy.RoundRobin,
		HealthCheckInterval: 10 * time.Second,
		HealthCheckPath:     "/health",
	})
	app.RegisterShutdownHook("reverseproxy-lb", func(context.Context) error {
		return lbProxy.Close()
	})
	app.Group(func(lb zh.Router) {
		lb.Use(lbProxy.Handler)
		lb.GET("/lb/{path...}", nil)
	})

	// Direct response (not proxied)
	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.Render.JSON(w, http.StatusOK, zh.M{"message": "Hello from zerohttp!"})
	}))

	cleanup := func() {
		_ = apiProxy.Close()
		_ = lbProxy.Close()
	}
	return app, cleanup
}
