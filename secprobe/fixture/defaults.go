package fixture

import (
	"log/slog"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
)

// registerDefaults mounts a sub-application with zerohttp's built-in middleware
// chain enabled. The main fixture disables built-ins so each route can choose
// its own middleware, so this sub-app exercises the secure-by-default behavior
// that applications receive from zh.New.
func (s *State) registerDefaults(app *zh.Server) {
	defaults := zh.New(zh.Config{
		DisableBuiltinMiddlewares: s.groupDisabled("defaults"),
		Logger:                    slog.New(&requestLogHandler{sink: s.logSink}),
	})
	defaults.GET("/tests/defaults/echo", http.HandlerFunc(s.ok))
	defaults.GET("/tests/defaults/panic", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("defaults panic value")
	}))

	// Mount the sub-app for the methods cases use. The inner router still
	// performs 404 and 405 handling and its built-ins wrap those responses.
	handler := defaults.Handler()
	app.GET("/tests/defaults/{rest...}", handler)
	app.POST("/tests/defaults/{rest...}", handler)
}
