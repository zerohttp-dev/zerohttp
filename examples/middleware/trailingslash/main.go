package main

import (
	"context"
	"log"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/trailingslash"
)

func main() {
	log.Fatal(newApp().Start(context.Background()))
}

func newApp() *zh.Server {
	app := zh.New()

	users := zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.Render.JSON(w, http.StatusOK, map[string]string{
			"message": "Users endpoint",
			"path":    r.URL.Path,
		})
	})
	strip := trailingslash.New(trailingslash.Config{
		Action: trailingslash.StripAction,
	})
	// Register both spellings so the middleware can strip the slash after the
	// route is selected.
	app.GET("/api/users", users, strip)
	app.GET("/api/users/", users, strip)

	docs := zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.Render.JSON(w, http.StatusOK, map[string]string{
			"message": "Docs endpoint",
			"path":    r.URL.Path,
		})
	})
	appendSlash := trailingslash.New(trailingslash.Config{
		PreferTrailingSlash: true,
		Action:              trailingslash.AppendAction,
	})
	// Register both spellings so the middleware can append the slash after the
	// route is selected.
	app.GET("/docs", docs, appendSlash)
	app.GET("/docs/", docs, appendSlash)

	return app
}
