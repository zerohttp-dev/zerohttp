package metrics

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
)

func TestResponseWriterReadFrom(t *testing.T) {
	reg := NewRegistry()
	cfg := Config{
		DurationBuckets: []float64{0.001},
		SizeBuckets:     []float64{100},
		PathLabelFunc:   func(p string) string { return p },
	}
	wrapped := newTestMiddleware(reg, cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rf, ok := w.(io.ReaderFrom)
		if !ok {
			t.Fatal("response writer does not implement io.ReaderFrom")
		}
		n, err := rf.ReadFrom(strings.NewReader("hello"))
		if err != nil || n != 5 {
			t.Fatalf("first ReadFrom = %d, %v", n, err)
		}
		n, err = rf.ReadFrom(strings.NewReader("world"))
		if err != nil || n != 5 {
			t.Fatalf("second ReadFrom = %d, %v", n, err)
		}
	}))
	rec := httptest.NewRecorder()
	wrapped.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rf", nil))
	if rec.Body.String() != "helloworld" {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

func TestMiddlewareRoutePatternCoverage(t *testing.T) {
	t.Run("preset request pattern", func(t *testing.T) {
		reg := NewRegistry()
		cfg := Config{
			DurationBuckets: []float64{0.001},
			SizeBuckets:     []float64{100},
			PathLabelFunc:   func(p string) string { return p },
		}
		wrapped := newTestMiddleware(reg, cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		req := httptest.NewRequest(http.MethodGet, "/preset/42", nil)
		req.Pattern = "GET /preset/{id}"
		wrapped.ServeHTTP(httptest.NewRecorder(), req)
		if !requestPathLabels(reg)["/preset/{id}"] {
			t.Fatalf("preset pattern not used: %v", requestPathLabels(reg))
		}
	})

	t.Run("state patterns and bare catch-all", func(t *testing.T) {
		reg := NewRegistry()
		cfg := Config{
			DurationBuckets: []float64{0.001},
			SizeBuckets:     []float64{100},
			PathLabelFunc:   func(p string) string { return p },
		}
		wrapped := newTestMiddleware(reg, cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))

		state := &mwutil.RoutePatternState{}
		state.Set("GET /users/{id}")
		req := httptest.NewRequest(http.MethodGet, "/users/42", nil)
		req = req.WithContext(mwutil.WithRoutePatternState(req.Context(), state))
		wrapped.ServeHTTP(httptest.NewRecorder(), req)

		catchAll := &mwutil.RoutePatternState{}
		catchAll.Set("/")
		req = httptest.NewRequest(http.MethodGet, "/missing", nil)
		req = req.WithContext(mwutil.WithRoutePatternState(req.Context(), catchAll))
		wrapped.ServeHTTP(httptest.NewRecorder(), req)

		paths := requestPathLabels(reg)
		if !paths["/users/{id}"] || !paths[UnmatchedPathLabel] {
			t.Fatalf("state pattern labels = %v", paths)
		}
	})

	t.Run("patternPathLabel", func(t *testing.T) {
		cases := map[string]string{
			"":                "",
			"GET /{$}":        "/",
			"GET /users/{id}": "/users/{id}",
			"/":               UnmatchedPathLabel,
			"/static/":        "/static/",
		}
		for pattern, want := range cases {
			if got := patternPathLabel(pattern); got != want {
				t.Errorf("patternPathLabel(%q) = %q, want %q", pattern, got, want)
			}
		}
	})
}

func TestMiddlewareCustomLabelMissingValue(t *testing.T) {
	reg := NewRegistry()
	calls := 0
	cfg := Config{
		DurationBuckets: []float64{0.001},
		SizeBuckets:     []float64{100},
		PathLabelFunc:   func(p string) string { return p },
		CustomLabels: func(r *http.Request) map[string]string {
			calls++
			if calls == 1 {
				return map[string]string{"tenant": "acme", "region": "us"}
			}
			return map[string]string{"tenant": "only"}
		},
	}
	wrapped := newTestMiddleware(reg, cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	wrapped.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/first", nil))
	wrapped.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/second", nil))

	var sawEmptyRegion bool
	for _, f := range reg.Gather() {
		if f.Name != "http_requests_total" {
			continue
		}
		for _, m := range f.Metrics {
			if m.Labels["tenant"] == "only" {
				if m.Labels["region"] != "" {
					t.Fatalf("missing custom label = %q", m.Labels["region"])
				}
				sawEmptyRegion = true
			}
		}
	}
	if !sawEmptyRegion {
		t.Fatal("second request labels not found")
	}
}

func TestWriteFamiliesUnlabelledHistogramAndNil(t *testing.T) {
	rec := httptest.NewRecorder()
	writeFamilies(rec, []MetricFamily{
		{
			Name: "h",
			Type: HistogramType,
			Metrics: []Metric{{
				Histogram: &HistogramValue{
					Buckets: map[float64]uint64{1: 2},
					Count:   3,
					Sum:     4,
				},
			}},
		},
		{
			Name:    "nilhist",
			Type:    HistogramType,
			Metrics: []Metric{{}},
		},
	})
	body := rec.Body.String()
	for _, want := range []string{
		`h_bucket{le="1"} 2`,
		`h_bucket{le="+Inf"} 3`,
		"h_sum 4",
		"h_count 3",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "nilhist_sum") {
		t.Fatalf("nil histogram should be skipped: %s", body)
	}
}

func TestBuiltinHTTPMetricNames(t *testing.T) {
	want := []string{
		HTTPRequestsTotalName,
		HTTPRequestDurationName,
		HTTPRequestSizeName,
		HTTPResponseSizeName,
		HTTPRequestsInFlightName,
	}
	if got := BuiltinHTTPMetricNames(); !slices.Equal(got, want) {
		t.Fatalf("BuiltinHTTPMetricNames() = %v, want %v", got, want)
	}
	got := BuiltinHTTPMetricNames()
	got[0] = "changed"
	if BuiltinHTTPMetricNames()[0] != HTTPRequestsTotalName {
		t.Fatal("BuiltinHTTPMetricNames returned shared slice")
	}
	if HTTPRequestsTotalName != "http_requests_total" ||
		HTTPRequestDurationName != "http_request_duration_seconds" ||
		HTTPRequestSizeName != "http_request_size_bytes" ||
		HTTPResponseSizeName != "http_response_size_bytes" ||
		HTTPRequestsInFlightName != "http_requests_in_flight" {
		t.Fatal("built-in metric name constants changed")
	}
}
