package fixture

import (
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/metrics"
)

// metricsLane is one isolated metrics registry and its instrumented handler.
// Cases use a separate lane so scrapes are deterministic: the runner resets
// the fixture before every case, which drops all lanes.
type metricsLane struct {
	registry metrics.Registry
	handler  http.Handler
}

// registerMetrics mounts the metrics probe surface. The group is absent when
// disabled for the negative control.
func (s *State) registerMetrics(app *zh.Server) {
	if s.groupDisabled("metrics") {
		return
	}

	s.routePattern = app.RoutePattern
	app.Pre(s.metricsProbe)
	app.GET("/tests/metrics/probe/{lane}/ok", http.HandlerFunc(s.ok))
	app.GET("/tests/metrics/probe/{lane}/view/{id}", http.HandlerFunc(s.ok))
	app.GET("/tests/metrics/probe/{lane}/status/{code}", http.HandlerFunc(s.metricsStatus))
	app.POST("/tests/metrics/probe/{lane}/echo", http.HandlerFunc(s.metricsEcho))
	app.GET("/tests/metrics/scrape/{lane}", http.HandlerFunc(s.metricsScrape))
	app.GET("/tests/metrics/labels/{lane}", http.HandlerFunc(s.metricsLabels))
}

// metricsProbe instruments requests under the probe prefix, including requests
// that match no route. Other fixture paths are untouched.
func (s *State) metricsProbe(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lane, ok := metricsLaneName(r.URL.Path)
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		s.metricsLaneHandler(lane, next).ServeHTTP(w, r)
	})
}

func metricsLaneName(path string) (string, bool) {
	rest, ok := strings.CutPrefix(path, "/tests/metrics/probe/")
	if !ok {
		return "", false
	}
	lane, _, _ := strings.Cut(rest, "/")
	if lane == "" {
		return "", false
	}
	return lane, true
}

func (s *State) metricsLaneHandler(lane string, next http.Handler) http.Handler {
	s.metricsMu.Lock()
	defer s.metricsMu.Unlock()

	if existing := s.metricsLanes[lane]; existing != nil {
		return existing.handler
	}

	registry := metrics.NewRegistry()
	middleware := metrics.NewMiddleware(metrics.Config{
		Registry:      registry,
		RoutePattern:  s.routePattern,
		ExcludedPaths: []string{"/tests/metrics/scrape"},
	})
	entry := &metricsLane{registry: registry, handler: middleware(next)}
	if s.metricsLanes == nil {
		s.metricsLanes = make(map[string]*metricsLane)
	}
	s.metricsLanes[lane] = entry
	return entry.handler
}

func (s *State) metricsLaneRegistry(lane string) metrics.Registry {
	s.metricsMu.Lock()
	defer s.metricsMu.Unlock()

	if entry := s.metricsLanes[lane]; entry != nil {
		return entry.registry
	}
	return nil
}

func (s *State) metricsStatus(w http.ResponseWriter, r *http.Request) {
	code, err := strconv.Atoi(r.PathValue("code"))
	if err != nil || code < 400 || code > 599 {
		code = http.StatusNotFound
	}
	w.WriteHeader(code)
}

func (s *State) metricsEcho(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
	s.ok(w, r)
}

func (s *State) metricsScrape(w http.ResponseWriter, r *http.Request) {
	registry := s.metricsLaneRegistry(r.PathValue("lane"))
	if registry == nil {
		registry = metrics.NewRegistry()
	}
	metrics.Handler(registry).ServeHTTP(w, r)
}

// metricsLabels exposes the request label values for a lane so cases can
// assert exact cardinality instead of scraping counts.
func (s *State) metricsLabels(w http.ResponseWriter, r *http.Request) {
	paths := map[string]bool{}
	methods := map[string]bool{}
	if registry := s.metricsLaneRegistry(r.PathValue("lane")); registry != nil {
		for _, family := range registry.Gather() {
			if family.Name != "http_requests_total" {
				continue
			}
			for _, metric := range family.Metrics {
				paths[metric.Labels["path"]] = true
				methods[metric.Labels["method"]] = true
			}
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"paths":   sortedKeys(paths),
		"methods": sortedKeys(methods),
	})
}

func sortedKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
