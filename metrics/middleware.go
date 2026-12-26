package metrics

import (
	"context"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	zlog "go.zerohttp.dev/zerohttp/v2/log"
)

// UnmatchedPathLabel is the path label used when a request does not match a
// registered route, including 404 responses. A single label keeps arbitrary
// request paths from creating unbounded metric cardinality.
const UnmatchedPathLabel = "unmatched"

// MethodOtherLabel is the method label used for request methods outside the
// standard set. net/http accepts arbitrary method tokens, so collapsing unknown
// methods into one label keeps them from creating unbounded cardinality.
const MethodOtherLabel = "other"

// Names of the built-in HTTP metrics recorded by Middleware.
const (
	HTTPRequestsTotalName    = "http_requests_total"
	HTTPRequestDurationName  = "http_request_duration_seconds"
	HTTPRequestSizeName      = "http_request_size_bytes"
	HTTPResponseSizeName     = "http_response_size_bytes"
	HTTPRequestsInFlightName = "http_requests_in_flight"
)

// BuiltinHTTPMetricNames returns the names of the built-in HTTP metrics
// recorded by Middleware. It returns a new slice on each call, so callers may
// modify it. Pass the result to an OpenTelemetry registry adapter's Ignore
// list to suppress the built-in metrics when the standard OpenTelemetry
// observer records HTTP metrics instead.
func BuiltinHTTPMetricNames() []string {
	return []string{
		HTTPRequestsTotalName,
		HTTPRequestDurationName,
		HTTPRequestSizeName,
		HTTPResponseSizeName,
		HTTPRequestsInFlightName,
	}
}

// methodLabel normalizes the request method to a standard method or
// MethodOtherLabel.
func methodLabel(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodConnect,
		http.MethodOptions, http.MethodTrace:
		return method
	default:
		return MethodOtherLabel
	}
}

// responseWriter wraps http.ResponseWriter to capture status and size.
// It embeds rwutil.ResponseWriter so optional interfaces (Hijacker, Pusher,
// ReaderFrom, and Unwrap) remain available to handlers and libraries such as
// WebSocket upgraders.
type responseWriter struct {
	*rwutil.ResponseWriter
	statusCode int
	size       int64
}

func (w *responseWriter) WriteHeader(code int) {
	// Informational responses (Early Hints) do not commit the final response,
	// so they must not become the status label.
	if rwutil.IsInformational(code) {
		w.ResponseWriter.WriteHeader(code)
		return
	}
	if w.Committed() {
		return
	}
	w.statusCode = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *responseWriter) Write(b []byte) (int, error) {
	if w.statusCode == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(b)
	w.size += int64(n)
	return n, err
}

// ReadFrom forwards to the underlying writer while tracking the response size.
func (w *responseWriter) ReadFrom(r io.Reader) (int64, error) {
	if w.statusCode == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.ReadFrom(r)
	w.size += n
	return n, err
}

// Flush implements http.Flusher to support streaming responses like SSE.
// A flush commits an implicit 200 response when no status has been recorded.
func (w *responseWriter) Flush() {
	w.ResponseWriter.Flush()
	if w.statusCode == 0 && w.Committed() {
		w.statusCode = http.StatusOK
	}
}

var (
	_ http.ResponseWriter                       = (*responseWriter)(nil)
	_ http.Flusher                              = (*responseWriter)(nil)
	_ http.Hijacker                             = (*responseWriter)(nil)
	_ http.Pusher                               = (*responseWriter)(nil)
	_ io.ReaderFrom                             = (*responseWriter)(nil)
	_ interface{ Unwrap() http.ResponseWriter } = (*responseWriter)(nil)
)

// labelSet holds pre-allocated label slices to avoid allocations per request.
type labelSet struct {
	inFlight  []string
	request   []string
	requestSz []string
}

// Middleware collects HTTP request metrics.
type Middleware struct {
	reg          Registry
	observer     RequestObserver
	lifecycle    RequestLifecycleObserver
	Requests     Counter
	RequestDur   Histogram
	RequestSize  Histogram
	ResponseSize Histogram
	InFlight     Gauge

	DurationBuckets []float64
	SizeBuckets     []float64
	includedPaths   []string
	excludedPaths   []string
	PathLabelFunc   func(string) string
	RoutePattern    func(r *http.Request) (string, bool)
	CustomLabels    func(r *http.Request) map[string]string
	customLabelKeys []string
	initOnce        sync.Once
}

// NewMiddleware creates a new metrics middleware.
// Uses default config if none provided, or merges user config with defaults.
//
// The middleware is active when Config.Registry or Config.Observer is non-nil.
// Config.Enabled is applied by Server; direct callers control activation by
// setting Registry or Observer.
func NewMiddleware(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("metrics.NewMiddleware", cfg); ok {
		c = user.WithDefaults()
	}

	reg := c.Registry
	if isNilInterface(reg) {
		reg = nil
	}
	observer := c.Observer
	if isNilObserver(observer) {
		observer = nil
	}
	if reg == nil && observer == nil {
		return func(next http.Handler) http.Handler {
			return next
		}
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "metrics")

	mm := &Middleware{
		reg:             reg,
		observer:        observer,
		DurationBuckets: c.DurationBuckets,
		SizeBuckets:     c.SizeBuckets,
		includedPaths:   c.IncludedPaths,
		excludedPaths:   c.ExcludedPaths,
		PathLabelFunc:   c.PathLabelFunc,
		RoutePattern:    c.RoutePattern,
		CustomLabels:    c.CustomLabels,
	}
	if lifecycle, ok := observer.(RequestLifecycleObserver); ok {
		mm.lifecycle = lifecycle
	}

	// Only initialize metrics immediately if CustomLabels is not set.
	// If CustomLabels is set, initialize on first request when the label keys
	// are known.
	if reg != nil && c.CustomLabels == nil {
		mm.initOnce.Do(func() {
			mm.initMetrics(reg, nil)
		})
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			if reg != nil {
				ctx = WithRegistry(ctx, reg)
			}

			// Let the router report the pattern ServeMux matched. The request
			// copies that middleware create with WithContext do not share the
			// Pattern field, so the state is carried by the context instead.
			patternState, ctx, addedPattern := mwutil.RoutePatternStateFor(ctx)
			if observer != nil {
				ctx = mwutil.WithPanicState(ctx, &mwutil.PanicState{})
			}
			if addedPattern || reg != nil || observer != nil {
				r = r.WithContext(ctx)
			}

			requestPath := mwutil.OriginalPath(r)
			if !mwutil.ShouldProcessRequest(r, mm.includedPaths, mm.excludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			requestSnapshot := r.Clone(r.Context())

			var customLabels map[string]string
			var customLabelValues []string
			if mm.CustomLabels != nil {
				customLabels = mm.CustomLabels(r)
				if reg != nil {
					mm.ensureInitialized(reg, customLabels)
					customLabelValues = mm.getCustomLabelValues(customLabels)
				}
			}

			var labels labelSet
			if reg != nil {
				path := mm.pathLabel(r, requestPath)
				method := methodLabel(r.Method)
				labels = mm.buildLabels(method, path, customLabelValues)
				GaugeInc(ctx, mm.InFlight.WithLabelValues(labels.inFlight...))
				defer GaugeDec(ctx, mm.InFlight.WithLabelValues(labels.inFlight...))
			}

			// Wrap writer to capture status and size
			wrapped := &responseWriter{
				ResponseWriter: rwutil.NewResponseWriter(w),
				statusCode:     0,
			}

			start := time.Now()
			var session RequestSession

			// Record metrics and notify the observer in defer to ensure they are
			// captured even on panic. Any panic that escapes inner middleware is
			// recorded as 500 unless a response was already committed, in which
			// case the committed status is preserved, then re-panicked so the
			// recover middleware or net/http can handle it. Panics absorbed by
			// recover are reported through the shared PanicState.
			defer func() {
				rvr := recover()
				ctx := r.Context()

				// Prefer the original panic recorded by recover; fall back to a
				// panic that escaped it.
				panicked := rvr != nil
				panicValue := rvr
				if observer != nil {
					if state := mwutil.PanicStateFromContext(ctx); state != nil {
						if v, ok := state.Value(); ok {
							panicked = true
							panicValue = v
						}
					}
				}

				if rvr != nil && wrapped.statusCode == 0 && !wrapped.Committed() {
					wrapped.statusCode = http.StatusInternalServerError
				}

				duration := time.Since(start)
				status := wrapped.statusCode
				if status == 0 {
					status = http.StatusOK
				}

				// ServeMux sets r.Pattern while handling the request. Prefer the
				// authoritative pattern for the final labels; the in-flight
				// gauge keeps the label it was incremented with.
				patternLabel := mm.safeRequestPathLabel(ctx, r, patternState)
				routePattern := patternLabel
				if routePattern == UnmatchedPathLabel {
					routePattern = ""
				}

				if reg != nil {
					safeRecordMetrics(ctx, func() {
						if patternLabel != "" {
							labels.request[2] = patternLabel
							labels.requestSz[1] = patternLabel
						}
						labels.request[1] = strconv.Itoa(status)

						CounterInc(ctx, mm.Requests.WithLabelValues(labels.request...))
						HistogramObserve(ctx, mm.RequestDur.WithLabelValues(labels.request...), duration.Seconds())

						if r.ContentLength > 0 {
							HistogramObserve(ctx, mm.RequestSize.WithLabelValues(labels.requestSz...), float64(r.ContentLength))
						}
						if wrapped.size > 0 {
							HistogramObserve(ctx, mm.ResponseSize.WithLabelValues(labels.request...), float64(wrapped.size))
						}
					})
				}

				if observer != nil {
					obs := RequestObservation{
						Request:      requestSnapshot,
						RoutePattern: routePattern,
						StatusCode:   status,
						StartTime:    start,
						Duration:     duration,
						RequestSize:  requestSnapshot.ContentLength,
						ResponseSize: wrapped.size,
						Panicked:     panicked,
						PanicValue:   panicValue,
						CustomLabels: customLabels,
					}
					if session != nil {
						safeSessionEnd(ctx, session, obs)
					} else {
						safeObserve(ctx, observer, obs)
					}
				}

				if rvr != nil {
					panic(rvr)
				}
			}()

			if mm.lifecycle != nil {
				session = safeStartRequest(ctx, mm.lifecycle, requestSnapshot)
				if isNilInterface(session) {
					session = nil
				}
			}
			next.ServeHTTP(wrapped, r)
		})
	}
}

// safeStartRequest isolates observer panics during request start.
func safeStartRequest(ctx context.Context, observer RequestLifecycleObserver, r *http.Request) (session RequestSession) {
	defer func() {
		if rvr := recover(); rvr != nil {
			zlog.FromContext(ctx).ErrorContext(ctx, "metrics observer panicked", "stage", "start", "panic", rvr)
			session = nil
		}
	}()
	return observer.StartRequest(ctx, r)
}

// safeRequestPathLabel resolves the final path label and isolates panics from
// user supplied RoutePattern callbacks.
func (mm *Middleware) safeRequestPathLabel(ctx context.Context, r *http.Request, state *mwutil.RoutePatternState) (label string) {
	defer func() {
		if rvr := recover(); rvr != nil {
			zlog.FromContext(ctx).ErrorContext(ctx, "metrics middleware panicked", "stage", "route_pattern", "panic", rvr)
			label = ""
		}
	}()
	return mm.requestPathLabel(r, state)
}

// safeRecordMetrics isolates registry panics during completion so observer
// callbacks still run and any handler panic is preserved.
func safeRecordMetrics(ctx context.Context, fn func()) {
	defer func() {
		if rvr := recover(); rvr != nil {
			zlog.FromContext(ctx).ErrorContext(ctx, "metrics middleware panicked", "stage", "record", "panic", rvr)
		}
	}()
	fn()
}

// safeObserve isolates observer panics during request completion.
func safeObserve(ctx context.Context, observer RequestObserver, obs RequestObservation) {
	defer func() {
		if rvr := recover(); rvr != nil {
			zlog.FromContext(ctx).ErrorContext(ctx, "metrics observer panicked", "stage", "observe", "panic", rvr)
		}
	}()
	observer.ObserveRequest(ctx, obs)
}

// safeSessionEnd isolates observer panics during session completion.
func safeSessionEnd(ctx context.Context, session RequestSession, obs RequestObservation) {
	defer func() {
		if rvr := recover(); rvr != nil {
			zlog.FromContext(ctx).ErrorContext(ctx, "metrics observer panicked", "stage", "end", "panic", rvr)
		}
	}()
	session.End(ctx, obs)
}

// pathLabel resolves the path label before dispatch. ServeMux has not set
// r.Pattern yet, so registered routes are resolved through RoutePattern. HEAD
// requests fall back to their GET route because ServeMux routes implicit HEAD
// to the GET handler. Unmatched requests use UnmatchedPathLabel instead of the
// raw path.
func (mm *Middleware) pathLabel(r *http.Request, requestPath string) string {
	if pattern := patternPathLabel(r.Pattern); pattern != "" {
		return pattern
	}
	if mm.RoutePattern == nil {
		return mm.PathLabelFunc(requestPath)
	}
	if pattern, ok := mm.RoutePattern(r); ok {
		return pattern
	}
	if r.Method == http.MethodHead {
		headReq := *r
		headReq.Method = http.MethodGet
		if pattern, ok := mm.RoutePattern(&headReq); ok {
			return pattern
		}
	}
	return UnmatchedPathLabel
}

// requestPathLabel resolves the final path label after dispatch. Prefer the
// pattern the router matched, then the RoutePattern resolver so a ServeMux
// pattern (including subtree and static patterns) maps to the registered
// route pattern.
func (mm *Middleware) requestPathLabel(r *http.Request, state *mwutil.RoutePatternState) string {
	patternReq := r
	if state != nil {
		if matched := state.Pattern(); matched != "" {
			reqCopy := *r
			reqCopy.Pattern = matched
			patternReq = &reqCopy
		}
	}
	if mm.RoutePattern != nil {
		if pattern, ok := mm.RoutePattern(patternReq); ok {
			return pattern
		}
	}
	return patternPathLabel(patternReq.Pattern)
}

// patternPathLabel converts a ServeMux pattern to a path label. Patterns
// registered with a method are "METHOD /path"; the router's catch-all is the
// bare "/" pattern, which handles unmatched, auto-OPTIONS, and 405 responses.
func patternPathLabel(pattern string) string {
	if pattern == "" {
		return ""
	}
	if _, path, ok := strings.Cut(pattern, " "); ok {
		// The router registers the root route as "METHOD /{$}".
		if path == "/{$}" {
			return "/"
		}
		return path
	}
	if pattern == "/" {
		return UnmatchedPathLabel
	}
	return pattern
}

// buildLabels creates label slices with pre-allocated capacity.
func (mm *Middleware) buildLabels(method, path string, customValues []string) labelSet {
	numCustom := len(customValues)

	// inFlight: method, path + custom
	inFlight := make([]string, 0, 2+numCustom)
	inFlight = append(inFlight, method, path)
	inFlight = append(inFlight, customValues...)

	// request: method, status, path + custom
	// status is placeholder, will be set after request
	request := make([]string, 0, 3+numCustom)
	request = append(request, method, "", path)
	request = append(request, customValues...)

	// requestSz: method, path + custom
	requestSz := make([]string, 0, 2+numCustom)
	requestSz = append(requestSz, method, path)
	requestSz = append(requestSz, customValues...)

	return labelSet{
		inFlight:  inFlight,
		request:   request,
		requestSz: requestSz,
	}
}

// initMetrics initializes metrics with the given custom label keys.
func (mm *Middleware) initMetrics(reg Registry, customLabelKeys []string) {
	mm.customLabelKeys = customLabelKeys

	// Standard labels
	requestLabels := []string{"method", "status", "path"}
	sizeLabels := []string{"method", "path"}
	inFlightLabels := []string{"method", "path"}

	// Add custom labels if provided
	if len(customLabelKeys) > 0 {
		requestLabels = append(requestLabels, customLabelKeys...)
		sizeLabels = append(sizeLabels, customLabelKeys...)
		inFlightLabels = append(inFlightLabels, customLabelKeys...)
	}

	mm.Requests = reg.Counter(HTTPRequestsTotalName, requestLabels...)
	mm.RequestDur = reg.Histogram(HTTPRequestDurationName, mm.DurationBuckets, requestLabels...)
	mm.RequestSize = reg.Histogram(HTTPRequestSizeName, mm.SizeBuckets, sizeLabels...)
	mm.ResponseSize = reg.Histogram(HTTPResponseSizeName, mm.SizeBuckets, requestLabels...)
	mm.InFlight = reg.Gauge(HTTPRequestsInFlightName, inFlightLabels...)
}

// ensureInitialized ensures metrics are initialized with custom label keys.
// sync.Once provides the happens-before edge that makes the metrics fields and
// customLabelKeys visible to every request goroutine.
func (mm *Middleware) ensureInitialized(reg Registry, customLabels map[string]string) {
	mm.initOnce.Do(func() {
		// Extract and sort custom label keys for consistent ordering
		keys := make([]string, 0, len(customLabels))
		for k := range customLabels {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		mm.initMetrics(reg, keys)
	})
}

// getCustomLabelValues returns custom label values in the same order as the keys.
func (mm *Middleware) getCustomLabelValues(customLabels map[string]string) []string {
	values := make([]string, len(mm.customLabelKeys))
	for i, key := range mm.customLabelKeys {
		if v, ok := customLabels[key]; ok {
			values[i] = v
		} else {
			values[i] = ""
		}
	}
	return values
}
