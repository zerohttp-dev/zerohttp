package fixture

import (
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
)

type bindingPayload struct {
	Name string   `json:"name"`
	Age  int      `json:"age"`
	Tags []string `json:"tags"`
	Meta any      `json:"meta"`
}

// registerBinding mounts the JSON binding routes. Binding is core handler
// behavior rather than middleware, so the routes are always present.
func (s *State) registerBinding(app *zh.Server) {
	app.POST("/tests/binding/json", s.bindingJSON(false))
	app.POST("/tests/binding/ignore", s.bindingJSON(true))
}

func (s *State) bindingJSON(ignoreUnknown bool) http.Handler {
	return zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		var payload bindingPayload
		var opts []zh.BindOption
		if ignoreUnknown {
			opts = append(opts, zh.WithUnknownFields(zh.UnknownFieldsIgnore))
		}
		if err := zh.BindAndValidate(r, &payload, opts...); err != nil {
			return err
		}
		s.writeJSON(w, http.StatusOK, payload)
		return nil
	})
}
