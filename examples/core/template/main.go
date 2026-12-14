package main

import (
	"context"
	"embed"
	"html/template"
	"log"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
)

//go:embed templates/*.html
var templatesFS embed.FS

func main() {
	log.Fatal(newApp().Start(context.Background()))
}

func newApp() *zh.Server {
	tmpl := template.Must(template.ParseFS(templatesFS, "templates/*.html"))

	app := zh.New()

	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		data := zh.M{"Title": "Home", "Message": "Hello, World!"}
		return zh.Render.Template(w, 200, tmpl, "index.html", data)
	}))

	app.NotFound(zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		data := zh.M{"Title": "404", "Message": "Page Not Found"}
		return zh.Render.Template(w, 404, tmpl, "404.html", data)
	}))

	return app
}
