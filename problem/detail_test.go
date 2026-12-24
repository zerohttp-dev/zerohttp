package problem

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestNewDetail(t *testing.T) {
	detail := NewDetail(http.StatusNotFound, "Not found")

	zhtest.AssertEmpty(t, detail.Type)
	zhtest.AssertEqual(t, "Not Found", detail.Title)
	zhtest.AssertEqual(t, http.StatusNotFound, detail.Status)
	zhtest.AssertEqual(t, "Not found", detail.Detail)
	zhtest.AssertNotNil(t, detail.Extensions)
}

func TestDetail_Set(t *testing.T) {
	detail := NewDetail(400, "Bad request")

	result := detail.With("field", "email").With("code", "INVALID")

	zhtest.AssertEqual(t, detail, result)
	zhtest.AssertEqual(t, 2, len(detail.Extensions))
	zhtest.AssertEqual(t, "email", detail.Extensions["field"])
}

func TestDetail_MarshalJSON(t *testing.T) {
	tests := []struct {
		name     string
		detail   *Detail
		expected map[string]any
	}{
		{
			"all fields",
			&Detail{
				Type: "https://example.com/error", Title: "Error", Status: http.StatusBadRequest,
				Detail: "Bad request", Instance: "/test",
				Extensions: map[string]any{"code": "ERR001"},
			},
			map[string]any{
				"type": "https://example.com/error", "title": "Error", "status": float64(http.StatusBadRequest),
				"detail": "Bad request", "instance": "/test", "code": "ERR001",
			},
		},
		{
			"required only",
			&Detail{Title: "Error", Status: http.StatusInternalServerError},
			map[string]any{"title": "Error", "status": float64(http.StatusInternalServerError)},
		},
		{
			"with extensions",
			&Detail{
				Title: "Bad Request", Status: http.StatusBadRequest,
				Extensions: map[string]any{"errors": []string{"field required"}},
			},
			map[string]any{
				"title": "Bad Request", "status": float64(http.StatusBadRequest),
				"errors": []string{"field required"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := tt.detail.MarshalJSON()
			zhtest.AssertNoError(t, err)

			var result map[string]any
			zhtest.AssertNoError(t, json.Unmarshal(data, &result))

			for key, expected := range tt.expected {
				actual, exists := result[key]
				zhtest.AssertTrue(t, exists)
				zhtest.AssertTrue(t, equalValues(actual, expected))
			}
		})
	}
}

func TestDetail_Decode(t *testing.T) {
	input := `{
		"type": "https://example.com/error",
		"title": "Bad Request",
		"status": 400,
		"detail": "invalid request",
		"instance": "/users/42",
		"code": "ERR001",
		"count": 3,
		"nested": {"field": "email"},
		"nilValue": null
	}`

	var detail Detail
	if err := detail.Decode([]byte(input)); err != nil {
		t.Fatalf("Decode() error = %v", err)
	}

	zhtest.AssertEqual(t, "https://example.com/error", detail.Type)
	zhtest.AssertEqual(t, "Bad Request", detail.Title)
	zhtest.AssertEqual(t, http.StatusBadRequest, detail.Status)
	zhtest.AssertEqual(t, "invalid request", detail.Detail)
	zhtest.AssertEqual(t, "/users/42", detail.Instance)

	zhtest.AssertEqual(t, "ERR001", detail.Extensions["code"])
	zhtest.AssertEqual(t, float64(3), detail.Extensions["count"])
	zhtest.AssertEqual(t, map[string]any{"field": "email"}, detail.Extensions["nested"])
	value, exists := detail.Extensions["nilValue"]
	zhtest.AssertTrue(t, exists)
	zhtest.AssertNil(t, value)

	for _, key := range []string{"type", "title", "status", "detail", "instance"} {
		if _, exists := detail.Extensions[key]; exists {
			t.Fatalf("reserved member %q was stored as an extension", key)
		}
	}
}

func TestDetail_Decode_RoundTrip(t *testing.T) {
	original := &Detail{
		Type:   "https://example.com/error",
		Title:  "Conflict",
		Status: http.StatusConflict,
		Detail: "already exists",
		Extensions: map[string]any{
			"code":   "ERR409",
			"fields": []any{"name", "email"},
		},
	}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}

	var decoded Detail
	if err := decoded.Decode(data); err != nil {
		t.Fatalf("Decode() error = %v", err)
	}

	zhtest.AssertEqual(t, original.Type, decoded.Type)
	zhtest.AssertEqual(t, original.Title, decoded.Title)
	zhtest.AssertEqual(t, original.Status, decoded.Status)
	zhtest.AssertEqual(t, original.Detail, decoded.Detail)
	zhtest.AssertEqual(t, "ERR409", decoded.Extensions["code"])
	zhtest.AssertEqual(t, []any{"name", "email"}, decoded.Extensions["fields"])
}

func TestDetail_Decode_Empty(t *testing.T) {
	for _, input := range []string{`{}`, `null`} {
		var detail Detail
		if err := detail.Decode([]byte(input)); err != nil {
			t.Fatalf("Decode(%s) error = %v", input, err)
		}
		zhtest.AssertEmpty(t, detail.Title)
		zhtest.AssertEqual(t, 0, detail.Status)
		zhtest.AssertLen(t, detail.Extensions, 0)
	}
}

func TestDetail_Decode_Errors(t *testing.T) {
	for _, input := range []string{`[]`, `"text"`, `{"status":"bad"}`} {
		var detail Detail
		if err := detail.Decode([]byte(input)); err == nil {
			t.Fatalf("Decode(%s) expected an error", input)
		}
	}

	var nilDetail *Detail
	if err := nilDetail.Decode([]byte(`{}`)); err == nil {
		t.Fatal("Decode() on a nil receiver expected an error")
	}
}

func TestDetail_EmbeddingPreservesOuterFields(t *testing.T) {
	type APIError struct {
		Detail
		TraceID string `json:"traceId"`
	}
	type APIErrorPtr struct {
		*Detail
		TraceID string `json:"traceId"`
	}
	input := []byte(`{"title":"Conflict","status":409,"traceId":"abc"}`)

	t.Run("value", func(t *testing.T) {
		var got APIError
		if err := json.Unmarshal(input, &got); err != nil {
			t.Fatalf("Unmarshal() error = %v", err)
		}
		zhtest.AssertEqual(t, "Conflict", got.Title)
		zhtest.AssertEqual(t, http.StatusConflict, got.Status)
		zhtest.AssertEqual(t, "abc", got.TraceID)
		zhtest.AssertLen(t, got.Extensions, 0)
	})

	t.Run("pointer", func(t *testing.T) {
		var got APIErrorPtr
		if err := json.Unmarshal(input, &got); err != nil {
			t.Fatalf("Unmarshal() error = %v", err)
		}
		if got.Detail == nil {
			t.Fatal("embedded Detail was not allocated")
		}
		zhtest.AssertEqual(t, "Conflict", got.Title)
		zhtest.AssertEqual(t, http.StatusConflict, got.Status)
		zhtest.AssertEqual(t, "abc", got.TraceID)
		zhtest.AssertLen(t, got.Extensions, 0)
	})
}

func TestNewValidationDetail(t *testing.T) {
	errs := []ValidationError{
		{Detail: "required", Pointer: "#/name"},
		{Detail: "invalid", Field: "email"},
	}

	detail := NewValidationDetail("Validation failed", errs)

	zhtest.AssertEqual(t, http.StatusUnprocessableEntity, detail.Status)
	zhtest.AssertEqual(t, "Unprocessable Entity", detail.Title)

	errorsExt, exists := detail.Extensions["errors"]
	zhtest.AssertTrue(t, exists)

	validationErrors, ok := errorsExt.([]ValidationError)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, 2, len(validationErrors))
	zhtest.AssertEqual(t, "required", validationErrors[0].Detail)
}

func TestNewValidationDetail_Custom(t *testing.T) {
	type CustomError struct {
		Code string `json:"code"`
		Msg  string `json:"msg"`
	}

	errs := []CustomError{
		{Code: "ERR001", Msg: "Invalid input"},
	}

	detail := NewValidationDetail("Custom validation", errs)

	errorsExt := detail.Extensions["errors"].([]CustomError)
	zhtest.AssertEqual(t, 1, len(errorsExt))
	zhtest.AssertEqual(t, "ERR001", errorsExt[0].Code)
}

func TestDetail_Set_ExtensionsInitialization(t *testing.T) {
	p := &Detail{
		Title:  "Test Error",
		Status: http.StatusBadRequest,
	}

	zhtest.AssertNil(t, p.Extensions)

	result := p.With("key", "value")

	zhtest.AssertNotNil(t, p.Extensions)
	val, ok := p.Extensions["key"]
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, "value", val)
	zhtest.AssertEqual(t, p, result)

	p.Set("another", 123)
	p.Set("third", true)

	zhtest.AssertEqual(t, 3, len(p.Extensions))
	zhtest.AssertEqual(t, 123, p.Extensions["another"])
	zhtest.AssertEqual(t, true, p.Extensions["third"])
}

func TestDetail_Render(t *testing.T) {
	detail := NewDetail(http.StatusNotFound, "Not found")
	detail.Instance = "/users/123"
	detail.Set("timestamp", "2023-01-01T00:00:00Z")

	w := httptest.NewRecorder()

	err := detail.Render(w)
	zhtest.AssertNoError(t, err)

	zhtest.AssertWith(t, w).
		Status(http.StatusNotFound).
		Header(httpx.HeaderContentType, "application/problem+json").
		JSONPathEqual("title", "Not Found").
		JSONPathEqual("status", float64(http.StatusNotFound)).
		JSONPathEqual("detail", "Not found").
		JSONPathEqual("instance", "/users/123").
		JSONPathEqual("timestamp", "2023-01-01T00:00:00Z")
}

func TestDetail_Render_WithExtensions(t *testing.T) {
	detail := NewDetail(http.StatusUnprocessableEntity, "Validation failed")
	detail.Set("errors", []string{"name is required", "email is invalid"})
	detail.Set("code", "VALIDATION_ERROR")

	w := httptest.NewRecorder()

	err := detail.Render(w)
	zhtest.AssertNoError(t, err)

	zhtest.AssertWith(t, w).
		Status(http.StatusUnprocessableEntity).
		Header(httpx.HeaderContentType, "application/problem+json").
		JSONPathEqual("code", "VALIDATION_ERROR")

	var result map[string]any
	zhtest.AssertNoError(t, json.Unmarshal(w.Body.Bytes(), &result))

	errors, exists := result["errors"]
	zhtest.AssertTrue(t, exists)
	errorList, ok := errors.([]any)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, 2, len(errorList))
}

func TestDetail_RenderAuto(t *testing.T) {
	tests := []struct {
		name         string
		acceptHeader string
		wantJSON     bool
	}{
		{"accepts JSON", "application/json", true},
		{"accepts problem+json", "application/problem+json", true},
		{"accepts wildcard", "*/*", true},
		{"accepts HTML only", "text/html", false},
		{"empty accept header", "", true},
		{"accepts JSON with quality", "application/json;q=0.9", true},
		{"accepts HTML with wildcard", "text/html,*/*;q=0.8", false},
		{"accepts browser header", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			detail := NewDetail(http.StatusBadRequest, "Invalid request")
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.acceptHeader != "" {
				r.Header.Set(httpx.HeaderAccept, tt.acceptHeader)
			}

			err := detail.RenderAuto(w, r)
			zhtest.AssertNoError(t, err)

			if tt.wantJSON {
				zhtest.AssertWith(t, w).
					Status(http.StatusBadRequest).
					Header(httpx.HeaderContentType, "application/problem+json").
					JSONPathEqual("title", "Bad Request").
					JSONPathEqual("detail", "Invalid request")
			} else {
				zhtest.AssertWith(t, w).
					Status(http.StatusBadRequest).
					Header(httpx.HeaderContentType, "text/plain; charset=utf-8").
					BodyContains("Invalid request")
			}
		})
	}
}

func TestDetail_RenderAuto_FallbackToTitle(t *testing.T) {
	detail := &Detail{Title: "Custom Error Title", Status: http.StatusInternalServerError}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set(httpx.HeaderAccept, httpx.MIMETextPlain)

	err := detail.RenderAuto(w, r)
	zhtest.AssertNoError(t, err)

	zhtest.AssertWith(t, w).
		Status(http.StatusInternalServerError).
		Header(httpx.HeaderContentType, "text/plain; charset=utf-8").
		BodyContains("Custom Error Title")
}

func TestAcceptsJSON(t *testing.T) {
	tests := []struct {
		name   string
		header string
		want   bool
	}{
		{"empty header", "", true},
		{"application/json", "application/json", true},
		{"application/problem+json", "application/problem+json", true},
		{"text/html", "text/html", false},
		{"text/plain", "text/plain", false},
		{"*/*", "*/*", true},
		{"wildcard after json", "application/json, text/plain", true},
		{"json after wildcard", "text/plain, application/json", true},
		{"json with quality", "application/json;q=0.9", true},
		{"problem+json with quality", "application/problem+json;q=0.8", true},
		{"html only", "text/html,application/xhtml+xml,application/xml;q=0.9", false},
		{"html with wildcard", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8", false},
		{"browser accept header", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8", false},
		{"json higher priority than html", "application/json;q=0.9,text/html;q=0.8", true},
		{"html higher priority than json", "text/html;q=0.9,application/json;q=0.8", false},
		{"json explicit q=0 refusal", "application/json;q=0, */*", false},
		{"json q=0 with html", "application/json;q=0, text/html", false},
		{"json q=0 with wildcard and html", "application/json;q=0, text/html, */*;q=0.5", false},
		{"empty entry in accept", "application/json,,text/html", true},
		{"invalid quality value", "application/json;q=invalid, */*", true},
		{"quality out of range high", "application/json;q=1.5", true},
		{"quality out of range low", "application/json;q=-0.5", true},
		{"quality exactly 0", "application/json;q=0, text/html", false},
		{"quality exactly 1", "application/json;q=1", true},
		{"vendor json type", "application/vnd.api.v1+json", true},
		{"vendor json with quality", "application/vnd.api.v1+json;q=0.9", true},
		{"vendor json vs html", "text/html;q=0.9,application/vnd.api.v1+json;q=0.8", false},
		{"uppercase json", "APPLICATION/JSON", true},
		{"mixed case vendor json", "Application/Vnd.Api.V1+Json", true},
		{"application wildcard", "application/*", true},
		{"application wildcard with quality", "application/*;q=0.7", true},
		{"application wildcard refusal", "application/*;q=0", false},
		{"application wildcard refusal with full wildcard", "application/*;q=0, */*", false},
		{"application wildcard vs html", "application/*;q=0.5, text/html;q=0.9", false},
		{"application suffix wildcard", "application/*+json", true},
		{"application suffix wildcard refusal", "application/*+json;q=0", false},
		{"problem json refusal with wildcard", "application/problem+json;q=0, */*", false},
		{"explicit json beats lower wildcard", "application/json;q=0.5, */*;q=0.4", true},
		{"wildcard html preference", "application/json;q=0.5, */*;q=0.9", false},
		{"malformed only defaults to json", "not a media type", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.header != "" {
				req.Header.Set(httpx.HeaderAccept, tt.header)
			}
			zhtest.AssertEqual(t, tt.want, AcceptsJSON(req))
		})
	}
}

func TestDetail_Error(t *testing.T) {
	t.Run("detail", func(t *testing.T) {
		d := NewDetail(http.StatusNotFound, "not found")
		zhtest.AssertEqual(t, "not found", d.Error())
	})

	t.Run("title", func(t *testing.T) {
		d := NewDetail(http.StatusNotFound, "")
		zhtest.AssertEqual(t, "Not Found", d.Error())
	})

	t.Run("status text", func(t *testing.T) {
		d := &Detail{Status: http.StatusInternalServerError}
		zhtest.AssertEqual(t, "Internal Server Error", d.Error())
	})

	t.Run("fallback", func(t *testing.T) {
		d := &Detail{}
		zhtest.AssertEqual(t, "problem detail", d.Error())
	})

	t.Run("nil", func(t *testing.T) {
		var d *Detail
		zhtest.AssertEqual(t, "problem detail", d.Error())
	})
}

func TestDetail_ProblemDetail(t *testing.T) {
	d := NewDetail(http.StatusBadRequest, "bad")
	zhtest.AssertEqual(t, d, d.ProblemDetail())

	var nilDetail *Detail
	zhtest.AssertNil(t, nilDetail.ProblemDetail())
}

func equalValues(a, b any) bool {
	if slice, ok := b.([]string); ok {
		aSlice, ok := a.([]any)
		if !ok || len(aSlice) != len(slice) {
			return false
		}
		for i, v := range slice {
			if aSlice[i] != v {
				return false
			}
		}
		return true
	}
	return a == b
}

func TestDetail_Set_ReservedMembers(t *testing.T) {
	detail := NewDetail(http.StatusBadRequest, "bad request")

	for _, key := range []string{"type", "title", "status", "detail", "instance"} {
		detail.Set(key, "override")
	}

	zhtest.AssertLen(t, detail.Extensions, 0)
	zhtest.AssertEqual(t, "Bad Request", detail.Title)
	zhtest.AssertEqual(t, http.StatusBadRequest, detail.Status)
	zhtest.AssertEqual(t, "bad request", detail.Detail)
	zhtest.AssertEmpty(t, detail.Type)
	zhtest.AssertEmpty(t, detail.Instance)
}

func TestDetail_MarshalJSON_ReservedMembers(t *testing.T) {
	detail := &Detail{
		Type:     "https://example.com/error",
		Title:    "Error",
		Status:   http.StatusBadRequest,
		Detail:   "bad request",
		Instance: "/users/1",
		Extensions: map[string]any{
			"type":     "override",
			"title":    "override",
			"status":   http.StatusTeapot,
			"detail":   "override",
			"instance": "override",
			"code":     "ERR001",
		},
	}

	data, err := detail.MarshalJSON()
	zhtest.AssertNoError(t, err)

	var result map[string]any
	zhtest.AssertNoError(t, json.Unmarshal(data, &result))

	zhtest.AssertEqual(t, "https://example.com/error", result["type"])
	zhtest.AssertEqual(t, "Error", result["title"])
	zhtest.AssertEqual(t, float64(http.StatusBadRequest), result["status"])
	zhtest.AssertEqual(t, "bad request", result["detail"])
	zhtest.AssertEqual(t, "/users/1", result["instance"])
	zhtest.AssertEqual(t, "ERR001", result["code"])
}

func TestDetail_Render_InvalidStatus(t *testing.T) {
	for _, code := range []int{0, 99, 600, 1000} {
		w := httptest.NewRecorder()
		detail := &Detail{Title: "Invalid", Status: code}

		zhtest.AssertError(t, detail.Render(w))

		zhtest.AssertEqual(t, http.StatusOK, w.Code)
		zhtest.AssertEmpty(t, w.Body.String())
		zhtest.AssertEmpty(t, w.Header().Get(httpx.HeaderContentType))
	}
}

func TestDetail_Render_StatusWithoutBody(t *testing.T) {
	for _, code := range []int{http.StatusNoContent, http.StatusResetContent, http.StatusNotModified} {
		w := httptest.NewRecorder()
		detail := NewDetail(code, "detail")

		zhtest.AssertNoError(t, detail.Render(w))

		zhtest.AssertEqual(t, code, w.Code)
		zhtest.AssertEmpty(t, w.Body.String())
		zhtest.AssertEmpty(t, w.Header().Get(httpx.HeaderContentType))
	}
}

func TestDetail_Render_RejectsInformationalStatus(t *testing.T) {
	for _, code := range []int{100, http.StatusEarlyHints, 199} {
		w := httptest.NewRecorder()
		detail := NewDetail(code, "informational")

		zhtest.AssertError(t, detail.Render(w))

		// Nothing was written, so the recorder keeps its default status and
		// no problem body or content type was committed.
		zhtest.AssertEqual(t, http.StatusOK, w.Code)
		zhtest.AssertEmpty(t, w.Body.String())
		zhtest.AssertEmpty(t, w.Header().Get(httpx.HeaderContentType))
	}
}

func TestDetail_RenderAuto_RejectsInformationalStatus(t *testing.T) {
	for _, accept := range []string{httpx.MIMEApplicationJSON, httpx.MIMETextHTML} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set(httpx.HeaderAccept, accept)
		detail := NewDetail(http.StatusEarlyHints, "informational")

		zhtest.AssertError(t, detail.RenderAuto(w, r))
		zhtest.AssertEmpty(t, w.Body.String())
		zhtest.AssertEmpty(t, w.Header().Get(httpx.HeaderContentType))
	}
}

func TestDetail_RenderAuto_InvalidStatus(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set(httpx.HeaderAccept, httpx.MIMETextHTML)

	detail := &Detail{Title: "Invalid", Status: 0}
	zhtest.AssertError(t, detail.RenderAuto(w, r))

	zhtest.AssertEqual(t, http.StatusOK, w.Code)
	zhtest.AssertEmpty(t, w.Body.String())
	zhtest.AssertEmpty(t, w.Header().Get(httpx.HeaderContentType))
}

func TestDetail_RenderAuto_StatusWithoutBody(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set(httpx.HeaderAccept, httpx.MIMETextHTML)

	detail := NewDetail(http.StatusNoContent, "detail")
	zhtest.AssertNoError(t, detail.RenderAuto(w, r))

	zhtest.AssertEqual(t, http.StatusNoContent, w.Code)
	zhtest.AssertEmpty(t, w.Body.String())
	zhtest.AssertEmpty(t, w.Header().Get(httpx.HeaderContentType))
}

func TestAcceptsJSON_MultipleHeaderValues(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Add(httpx.HeaderAccept, "text/html;q=0.9")
	req.Header.Add(httpx.HeaderAccept, "application/json;q=0.8")

	zhtest.AssertEqual(t, false, AcceptsJSON(req))

	req.Header.Set(httpx.HeaderAccept, "text/html;q=0.5")
	req.Header.Add(httpx.HeaderAccept, "application/json;q=0.8")

	zhtest.AssertEqual(t, true, AcceptsJSON(req))
}
