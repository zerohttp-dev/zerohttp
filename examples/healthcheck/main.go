package main

import (
	"context"
	"log"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/healthcheck"
)

func main() {
	log.Fatal(newApp().Start(context.Background()))
}

func newApp() *zh.Server {
	app := zh.New()

	// Using custom configuration
	cfg := healthcheck.DefaultConfig()
	cfg.LivenessEndpoint = "/health/live"
	cfg.ReadinessEndpoint = "/health/ready"
	cfg.ReadinessHandler = customReadinessHandler
	cfg.StartupEndpoint = "/health/startup"
	healthcheck.New(app, cfg)

	return app
}

func customReadinessHandler(w http.ResponseWriter, _ *http.Request) error {
	if !isReady() {
		return zh.Render.Text(w, http.StatusInternalServerError, "not ready")
	}
	return zh.Render.Text(w, http.StatusOK, "ready")
}

func isReady() bool {
	// Your readiness logic here (DB connection, cache, etc.)
	return true
}
