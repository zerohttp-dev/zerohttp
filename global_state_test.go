package zerohttp

import (
	"html/template"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

// recordingBinder delegates to the wrapped Binder and records JSON calls.
type recordingBinder struct {
	Binder
	jsonCalled bool
}

func (b *recordingBinder) JSON(r io.Reader, dst any, opts ...BindOption) error {
	b.jsonCalled = true
	return b.Binder.JSON(r, dst, opts...)
}

// recordingRenderer delegates to the wrapped Renderer and records calls.
type recordingRenderer struct {
	Renderer
	jsonCalled     bool
	templateCalled bool
}

func (r *recordingRenderer) JSON(w http.ResponseWriter, statusCode int, data any) error {
	r.jsonCalled = true
	return r.Renderer.JSON(w, statusCode, data)
}

func (r *recordingRenderer) Template(w http.ResponseWriter, statusCode int, tmpl *template.Template, name string, data any) error {
	r.templateCalled = true
	return r.Renderer.Template(w, statusCode, tmpl, name, data)
}

func TestPackageDefaultsAreLive(t *testing.T) {
	t.Run("BindAndValidate uses the current Bind", func(t *testing.T) {
		original := Bind
		defer func() { Bind = original }()

		binder := &recordingBinder{Binder: original}
		Bind = binder

		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"x"}`))
		req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		var dst struct {
			Name string `json:"name"`
		}

		zhtest.AssertNoError(t, BindAndValidate(req, &dst))
		zhtest.AssertTrue(t, binder.jsonCalled)
	})

	t.Run("RenderAndValidate uses the current Render", func(t *testing.T) {
		original := Render
		defer func() { Render = original }()

		renderer := &recordingRenderer{Renderer: original}
		Render = renderer

		w := httptest.NewRecorder()
		zhtest.AssertNoError(t, RenderAndValidate(w, http.StatusOK, struct{ Name string }{Name: "x"}))
		zhtest.AssertTrue(t, renderer.jsonCalled)
	})

	t.Run("ValidatorForRequest uses the current Validate", func(t *testing.T) {
		original := Validate
		defer func() { Validate = original }()

		v := &mockValidator{}
		Validate = v

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		zhtest.AssertEqual(t, v, ValidatorForRequest(req))
	})
}
