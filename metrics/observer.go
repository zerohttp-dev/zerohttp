package metrics

import (
	"context"
	"net/http"
	"time"
)

// RequestObserver receives completed HTTP request observations from the
// metrics middleware. It lets an external metrics backend, such as
// OpenTelemetry, record HTTP metrics without going through the
// Prometheus-compatible Registry.
//
// Implementations must be safe for concurrent use. ObserveRequest is called
// once after the request completes when no lifecycle session was returned,
// including for requests whose handler panicked. obs and obs.Request are valid
// only for the duration of the call.
type RequestObserver interface {
	ObserveRequest(ctx context.Context, obs RequestObservation)
}

// RequestLifecycleObserver is an optional interface implemented by observers
// that track requests in flight.
type RequestLifecycleObserver interface {
	// StartRequest is called once before dispatch, after path filters and
	// custom label setup, with a snapshot of the request. A non-nil session
	// replaces ObserveRequest for this request. Returning nil falls back to
	// ObserveRequest.
	StartRequest(ctx context.Context, req *http.Request) RequestSession
}

// RequestSession receives the completion of a request started by
// RequestLifecycleObserver.StartRequest.
type RequestSession interface {
	End(ctx context.Context, obs RequestObservation)
}

// RequestObservation describes one completed HTTP request.
type RequestObservation struct {
	// Request is a snapshot of the request as it entered the metrics
	// middleware. It carries the original method, host, TLS state, protocol,
	// headers, and URL, and is safe to read during ObserveRequest even if the
	// handler mutates its request or continues after a timeout. Do not retain it.
	Request *http.Request

	// RoutePattern is the registered route pattern, e.g. "/users/{id}" for
	// "/users/42". It is empty when the request matched no route, including
	// 404 responses. OpenTelemetry instrumentation should omit http.route when
	// this is empty.
	RoutePattern string

	// StatusCode is the final response status. A handler that panics before
	// writing a response is reported as 500. A panic after a response was
	// committed keeps the committed status.
	StatusCode int

	// StartTime is when the middleware began measuring the request.
	StartTime time.Time

	// Duration is the time spent handling the request.
	Duration time.Duration

	// RequestSize is the declared request Content-Length, or -1 when unknown.
	RequestSize int64

	// ResponseSize is the number of response body bytes written.
	ResponseSize int64

	// Panicked reports whether the handler panicked, including panics handled
	// by the recover middleware.
	Panicked bool

	// PanicValue is the original value recovered from the panic, or nil when
	// the handler did not panic. Do not retain it or export it by default; it
	// may contain sensitive data.
	PanicValue any

	// CustomLabels contains the values returned by Config.CustomLabels for
	// this request, or nil when no callback is configured. Do not retain it.
	CustomLabels map[string]string
}

// isNilObserver reports whether observer is nil, including a typed nil pointer
// stored in the interface.
func isNilObserver(observer RequestObserver) bool {
	return isNilInterface(observer)
}
