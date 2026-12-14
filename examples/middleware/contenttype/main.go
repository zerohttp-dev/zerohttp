package main

import (
	"context"
	"log"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/middleware/contenttype"
)

func main() {
	log.Fatal(newApp().Start(context.Background()))
}

func newApp() *zh.Server {
	app := zh.New()

	// Add content type middleware that only allows JSON
	app.Use(contenttype.New(contenttype.Config{
		ContentTypes: []string{httpx.MIMEApplicationJSON},
	}))

	app.POST("/api/data", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.Render.JSON(w, http.StatusOK, map[string]string{
			"message": "JSON data received",
		})
	}))

	return app
}
