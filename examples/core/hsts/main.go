package main

import (
	"context"
	"log"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/securityheaders"
)

func main() {
	log.Fatal(newApp().Start(context.Background()))
}

func newApp() *zh.Server {
	app := zh.New(
		zh.Config{
			HTTP: zh.HTTPConfig{Addr: "localhost:8080"},
			TLS: zh.TLSConfig{
				Addr:     "localhost:8443",
				CertFile: "cert.pem",
				KeyFile:  "key.pem",
			},
			// Enable HSTS with custom configuration
			SecurityHeaders: securityheaders.Config{
				StrictTransportSecurity: securityheaders.StrictTransportSecurity{
					MaxAge:            31536000, // 1 year in seconds
					IncludeSubdomains: true,     // Apply to subdomains too
					PreloadEnabled:    false,    // Set to true only if submitting to hstspreload.org
				},
			},
		},
	)

	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.Render.JSON(w, http.StatusOK, zh.M{
			"message": "HSTS enabled!",
			"tls":     r.TLS != nil,
		})
	}))

	return app
}
