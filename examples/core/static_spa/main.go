package main

import (
	"context"
	"embed"
	"log"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
)

//go:embed dist
var spaFiles embed.FS

func main() {
	log.Fatal(newApp().Start(context.Background()))
}

func newApp() *zh.Server {
	app := zh.New()

	// API routes (must be registered before Static)
	app.GET("/api/health", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.Render.JSON(w, 200, zh.M{"status": "healthy"})
	}))

	// Static handler - serves files from embedded dist folder.
	// Existing files under /assets/ are served. Missing paths under /api/ or
	// /assets/ return 404 instead of falling back to index.html, so unknown
	// API routes and missing assets are not masked.
	app.StaticFS(spaFiles, "dist", zh.StaticConfig{
		Fallback:    true,
		APIPrefixes: []string{"/api/", "/assets/"},
	})

	// Or for development with a custom API prefix:
	// app.StaticDir("./dist", zh.StaticConfig{Fallback: true, APIPrefixes: []string{"/api/v1/"}})

	return app
}
