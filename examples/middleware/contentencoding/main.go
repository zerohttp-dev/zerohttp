package main

import (
	"context"
	"log"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/middleware/contentencoding"
)

func main() {
	log.Fatal(newApp().Start(context.Background()))
}

func newApp() *zh.Server {
	app := zh.New()

	// Add content encoding middleware that allows gzip and deflate
	app.Use(contentencoding.New(contentencoding.Config{
		Encodings: []string{httpx.ContentEncodingGzip, httpx.ContentEncodingDeflate},
	}))

	app.POST("/api/data", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.Render.JSON(w, http.StatusOK, map[string]string{
			"message": "Data received with valid encoding",
		})
	}))

	return app
}
