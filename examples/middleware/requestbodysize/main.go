package main

import (
	"context"
	"io"
	"log"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestbodysize"
)

func main() {
	log.Fatal(newApp().Start(context.Background()))
}

func newApp() *zh.Server {
	// Configure request body size limit via server config
	// This affects the default RequestBodySize middleware
	app := zh.New(zh.Config{
		RequestBodySize: requestbodysize.Config{
			MaxBytes: 100 * 1024, // 100KB limit (default is 1MB)
		},
	})

	// This endpoint reads the body - middleware auto-returns 413 if too large
	app.POST("/api/data", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return err
		}

		return zh.Render.JSON(w, http.StatusOK, map[string]any{
			"message": "Data received successfully",
			"size":    len(body),
		})
	}))

	// This endpoint is also protected by the 100KB limit
	app.POST("/api/webhook", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		_, err := io.ReadAll(r.Body)
		if err != nil {
			return err
		}
		return zh.Render.JSON(w, http.StatusOK, map[string]string{
			"message": "Webhook received",
		})
	}))

	return app
}
