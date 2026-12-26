package tracer

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestTracerConfigWrapper_GetSpanName(t *testing.T) {
	tests := []struct {
		name      string
		formatter func(r *http.Request) string
		method    string
		path      string
		pattern   string
		want      string
	}{
		{
			name:      "default formatter without pattern",
			formatter: nil,
			method:    "GET",
			path:      "/api/users",
			want:      "GET",
		},
		{
			name:      "default formatter with pattern",
			formatter: nil,
			method:    "GET",
			path:      "/api/users/42",
			pattern:   "GET /api/users/{id}",
			want:      "GET /api/users/{id}",
		},
		{
			name: "custom formatter",
			formatter: func(r *http.Request) string {
				return "custom:" + r.Method
			},
			method: "POST",
			path:   "/api/items",
			want:   "custom:POST",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{SpanNameFormatter: tt.formatter}
			wrapper := cfg.Wrap()
			req := httptest.NewRequest(tt.method, tt.path, nil)
			req.Pattern = tt.pattern
			got := wrapper.GetSpanName(req)
			zhtest.AssertEqual(t, tt.want, got)
		})
	}
}

func TestTracerConfigWrapper_GetSpanName_RoutePattern(t *testing.T) {
	cfg := Config{
		RoutePattern: func(r *http.Request) (string, bool) {
			if r.URL.Path == "/users/42" {
				return "/users/{id}", true
			}
			return "", false
		},
	}
	wrapper := cfg.Wrap()

	req := httptest.NewRequest("GET", "/users/42", nil)
	zhtest.AssertEqual(t, "GET /users/{id}", wrapper.GetSpanName(req))

	// Unresolved requests fall back to the method only, never the raw path.
	req = httptest.NewRequest("GET", "/missing/99", nil)
	zhtest.AssertEqual(t, "GET", wrapper.GetSpanName(req))
}

func TestDefaultSpanNameFormatter(t *testing.T) {
	req := httptest.NewRequest("GET", "/test/path", nil)

	req.Pattern = "GET /test/{name}"
	zhtest.AssertEqual(t, "GET /test/{name}", DefaultSpanNameFormatter(req))
}

func TestDefaultTracerConfig(t *testing.T) {
	zhtest.AssertNotNil(t, DefaultConfig().ExcludedPaths)
	zhtest.AssertEqual(t, 0, len(DefaultConfig().ExcludedPaths))
	zhtest.AssertNotNil(t, DefaultConfig().IncludedPaths)
	zhtest.AssertEqual(t, 0, len(DefaultConfig().IncludedPaths))
	zhtest.AssertNil(t, DefaultConfig().SpanNameFormatter)
}

func TestSpanNameCustomMethodTokens(t *testing.T) {
	cases := []struct {
		method  string
		pattern string
		want    string
	}{
		{method: http.MethodOptions, pattern: "M-SEARCH /search", want: "OPTIONS /search"},
		{method: http.MethodPut, pattern: "M-SEARCH /search", want: "PUT /search"},
		{method: http.MethodGet, pattern: "PROPFIND /dav", want: "GET /dav"},
		{method: http.MethodGet, pattern: "X-CUSTOM! /x", want: "GET /x"},
		{method: http.MethodGet, pattern: "get /lower", want: "GET /lower"},
		{method: http.MethodGet, pattern: "BAD(PATTERN /x", want: "GET BAD(PATTERN /x"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, "/", nil)
		req.Pattern = tc.pattern
		if got := DefaultSpanNameFormatter(req); got != tc.want {
			t.Errorf("method=%s pattern=%q: got %q, want %q", tc.method, tc.pattern, got, tc.want)
		}
	}
}
