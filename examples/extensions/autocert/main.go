package main

import (
	"context"
	"log"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
	zautocert "go.zerohttp.dev/zerohttp/v2/extensions/autocert"
	"golang.org/x/crypto/acme/autocert"
)

var hosts = []string{
	"example.com",     // Your domain
	"www.example.com", // Additional domains
}

// The x/crypto manager satisfies the zerohttp interface without an adapter.
var _ zautocert.Manager = (*autocert.Manager)(nil)

func main() {
	log.Fatal(newApp().Start(context.Background()))
}

func newApp() *zh.Server {
	// Create autocert manager for automatic Let's Encrypt certificates.
	// This requires the golang.org/x/crypto/acme/autocert package.
	manager := &autocert.Manager{
		Cache:      autocert.DirCache("/var/cache/certs"), // Certificate cache directory
		Prompt:     autocert.AcceptTOS,                    // Accept Let's Encrypt TOS
		HostPolicy: autocert.HostWhitelist(hosts...),      // Allowed hosts
	}

	app := zh.New(
		zh.Config{
			HTTP: zh.HTTPConfig{Addr: ":80"}, // HTTP port for ACME challenges
			TLS: zh.TLSConfig{
				Addr: ":443", // HTTPS port
				// The x/crypto manager does not report its hostnames, so list
				// them here. The HTTP to HTTPS redirect rejects any other Host
				// instead of redirecting to an attacker-controlled host.
				RedirectHosts: hosts,
			},
			Extensions: zh.ExtensionsConfig{
				AutocertManager: manager, // Enable auto TLS
			},
		},
	)

	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.Render.JSON(w, 200, zh.M{
			"message": "Hello, Auto TLS World!",
			"tls":     r.TLS != nil,
			"host":    r.Host,
		})
	}))

	// Start handles both HTTP (for ACME challenges + redirects) and HTTPS
	return app
}
