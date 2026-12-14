package main

import (
	"context"
	"log"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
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
				// RedirectHTTP defaults to true for security.
				// Set RedirectHTTP: new(false) to disable automatic HTTP to HTTPS redirect.
			},
		},
	)

	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.Render.JSON(w, 200, zh.M{
			"message": "Hello, World!",
			"tls":     r.TLS != nil,
		})
	}))

	return app
}
