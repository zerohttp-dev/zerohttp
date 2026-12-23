package fixture

import (
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/pagination"
)

type paginationQuery struct {
	pagination.Request
	Filter string `query:"filter"`
}

type paginationBody struct {
	Page    int `json:"page"`
	PerPage int `json:"per_page"`
	Limit   int `json:"limit"`
	Skip    int `json:"skip"`
}

// registerPagination mounts the pagination binding routes. Pagination is a
// helper package rather than middleware, so the routes are always present.
func (s *State) registerPagination(app *zh.Server) {
	app.GET("/tests/pagination/default", s.paginationHandler(pagination.DefaultConfig(), 250))
	app.GET("/tests/pagination/empty", s.paginationHandler(pagination.DefaultConfig(), 0))
	app.GET("/tests/pagination/custom", s.paginationHandler(pagination.Config{PerPage: 10, MaxPerPage: 20}, 95))
	app.GET("/tests/pagination/raw", s.paginationRawHandler(250))
}

func (s *State) paginationHandler(cfg pagination.Config, total int) http.Handler {
	return zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		var query paginationQuery
		if err := zh.BindAndValidate(r, &query); err != nil {
			return err
		}
		params := cfg.Defaults(query.Params())
		limit, skip := cfg.LimitSkip(query.Params())
		cfg.WriteHeaders(w, r.URL, query.Params(), total)
		s.writeJSON(w, http.StatusOK, paginationBody{
			Page:    params.Page,
			PerPage: params.PerPage,
			Limit:   limit,
			Skip:    skip,
		})
		return nil
	})
}

// paginationRawHandler uses the low-level binder directly, the pattern shown
// in the binding documentation. Binding failures must still classify as client
// errors when the handler returns them unchanged.
func (s *State) paginationRawHandler(total int) http.Handler {
	return zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		var query paginationQuery
		if err := zh.Bind.Query(r, &query); err != nil {
			return err
		}
		params := query.Params()
		limit, skip := params.LimitSkip()
		params.WriteHeaders(w, r.URL, total)
		s.writeJSON(w, http.StatusOK, paginationBody{
			Page:    params.Page,
			PerPage: params.PerPage,
			Limit:   limit,
			Skip:    skip,
		})
		return nil
	})
}
