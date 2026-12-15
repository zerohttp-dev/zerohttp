package main

import (
	"context"
	"log"
	"math/rand"
	"net/http"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/timeout"
)

func main() {
	log.Fatal(newApp(2 * time.Second).Start(context.Background()))
}

func newApp(duration time.Duration) *zh.Server {
	app := zh.New()

	app.Use(timeout.New(timeout.Config{
		Duration: duration,
		Message:  "Request timeout",
	}))

	app.GET("/fast", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.Render.JSON(w, http.StatusOK, map[string]string{
			"message": "Fast response",
		})
	}))

	app.GET("/slow", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		ctx := r.Context()
		processTime := time.Duration(rand.Intn(4)+1) * time.Second

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(processTime):
			return zh.Render.JSON(w, http.StatusOK, map[string]string{
				"message": "Slow response completed",
			})
		}
	}))

	return app
}
