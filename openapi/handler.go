package openapi

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"reflect"
	"slices"
	"strings"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/internal/bind"
	"go.zerohttp.dev/zerohttp/v2/validator"
)

// Endpoint configures the OpenAPI operation for a typed handler.
type Endpoint struct {
	OperationID string
	Summary     string
	Description string
	Tags        []string
	Deprecated  bool

	// Status is the success response status code. It defaults to 200, or 204
	// when Resp is [NoContent].
	Status int

	// Security lists the security scheme names that apply to the operation.
	// A nil slice leaves security unset; a non-nil slice marks the operation
	// as using those schemes.
	Security []string

	// Paginated documents the response headers written by the pagination
	// package. It adds X-Total, X-Total-Pages, X-Page, X-Per-Page,
	// X-Prev-Page, X-Next-Page, and Link to the success response. Client
	// generators can use those headers to expose pagination metadata and
	// page iterators.
	Paginated bool

	// Idempotent documents the contract of the idempotency middleware. It
	// adds an Idempotency-Key request header and an X-Idempotency-Replay
	// response header. Generated clients create a key per call and reuse it
	// across retries.
	Idempotent bool

	// Conditional documents conditional request support. It adds If-None-Match
	// and If-Match request headers, an ETag response header, a 304 response for
	// GET and HEAD, and a 412 response for failed preconditions. Generated
	// clients expose the ETag and treat 304 as a successful result.
	Conditional bool

	// Prefer documents RFC 7240 preference support. It adds a Prefer request
	// header and a Preference-Applied response header.
	Prefer bool

	// RateLimited documents the response headers written by the rate limit
	// middleware. Both the standard RateLimit headers and the legacy
	// X-RateLimit headers are documented as optional, and a 429 response
	// documents the rejection with Retry-After. Generated clients expose
	// typed rate limit metadata on results and errors.
	RateLimited bool
}

// NoBody is a request type for typed handlers that take no request body.
type NoBody struct{}

// NoContent is a response type for typed handlers that return no body.
// The handler responds with 204 No Content.
type NoContent struct{}

// HandlerFunc is the function signature used by [Handler].
type HandlerFunc[Req, Resp any] func(w http.ResponseWriter, r *http.Request, req *Req) (*Resp, error)

// Handler returns an http.Handler for a typed endpoint. The handler binds
// path parameters (path tags), query parameters (query tags), and a JSON
// request body (json tags) into Req, validates Req with the server's
// configured validator (falling back to zerohttp.Validate), renders Resp as
// JSON using the endpoint's status code, and converts returned errors into
// RFC 9457 Problem Details responses.
//
// Path parameters are bound last, so a path parameter always takes precedence
// over a query parameter or JSON body value for the same field. The returned
// handler carries its operation metadata, which [Collect] uses to build the
// OpenAPI document.
//
// Example:
//
//	app.POST("/users", openapi.Handler[UserCreateRequest, UserResponse](
//	    openapi.Endpoint{Summary: "Create a user", Status: http.StatusCreated},
//	    func(w http.ResponseWriter, r *http.Request, req *UserCreateRequest) (*UserResponse, error) {
//	        return createUser(req)
//	    },
//	))
func Handler[Req, Resp any](ep Endpoint, fn HandlerFunc[Req, Resp]) http.Handler {
	if err := validateEndpointStatus(ep.Status, reflect.TypeFor[Resp]()); err != nil {
		panic("openapi: " + err.Error())
	}
	return &typedHandler[Req, Resp]{endpoint: ep, fn: fn}
}

// Wrap applies middleware to h and keeps the OpenAPI metadata of a typed
// handler visible to [Collect]. The middleware run in the same order as
// middleware passed to a route: the first one runs outermost.
//
// Use Wrap when a typed handler needs middleware that is not part of the
// route's chain:
//
//	app.GET("/users", openapi.Wrap(
//	    openapi.Handler[NoBody, []UserResponse](...),
//	    auth,
//	))
//
// Collect also follows handlers that implement Unwrap() http.Handler.
func Wrap(h http.Handler, middleware ...zh.MiddlewareFunc) http.Handler {
	info, ok := operationInfoOf(h)
	for _, mw := range slices.Backward(middleware) {
		h = mw(h)
	}
	if !ok {
		return h
	}
	info.middleware = append(slices.Clone(info.middleware), middleware...)
	return &wrappedHandler{Handler: h, info: info}
}

// wrappedHandler serves the wrapped chain and carries the operation metadata
// of the typed handler inside it.
type wrappedHandler struct {
	http.Handler
	info operationInfo
}

func (h *wrappedHandler) openAPIOperation() operationInfo {
	return h.info
}

// operationInfoOf returns the operation metadata of h, looking through
// wrappers that implement Unwrap() http.Handler. The depth bound prevents a
// broken Unwrap loop from hanging Collect.
func operationInfoOf(h http.Handler) (operationInfo, bool) {
	for range 64 {
		if provider, ok := h.(operationProvider); ok {
			return provider.openAPIOperation(), true
		}
		unwrapper, ok := h.(interface{ Unwrap() http.Handler })
		if !ok {
			return operationInfo{}, false
		}
		h = unwrapper.Unwrap()
		if h == nil {
			return operationInfo{}, false
		}
	}
	return operationInfo{}, false
}

// validateEndpointStatus rejects status codes a typed handler cannot produce
// consistently, and statuses that contradict a [NoContent] response.
func validateEndpointStatus(code int, resp reflect.Type) error {
	if code == 0 {
		return nil
	}
	if code < http.StatusOK || code > 599 {
		return fmt.Errorf("Endpoint.Status %d is not a final HTTP status code", code)
	}
	if resp == noContentType && code != http.StatusNoContent {
		return fmt.Errorf("Endpoint.Status %d conflicts with a NoContent response, which always uses 204", code)
	}
	return nil
}

type typedHandler[Req, Resp any] struct {
	endpoint Endpoint
	fn       HandlerFunc[Req, Resp]
}

var (
	noBodyType      = reflect.TypeFor[NoBody]()
	noContentType   = reflect.TypeFor[NoContent]()
	emptyStructType = reflect.TypeFor[struct{}]()
)

// requireJSONContentType rejects a request body that is not declared as JSON.
// Without this check a typed handler would accept cross-site simple requests
// carrying a text/plain or form body, which can reach a handler protected by
// ambient credentials. A missing type is rejected when the request declares a
// body or when an unknown-length (chunked or HTTP/2 streaming) body has data.
// An empty streaming body is allowed because there is nothing to decode.
func requireJSONContentType(r *http.Request) error {
	contentType := strings.TrimSpace(r.Header.Get(httpx.HeaderContentType))
	if contentType == "" {
		if r.ContentLength > 0 {
			return &validator.UnsupportedMediaTypeError{ContentType: contentType}
		}
		if r.ContentLength == 0 {
			return nil
		}
		// The body length is unknown. Peek one byte so an empty body can
		// proceed without a type while a body that would be decoded as JSON is
		// rejected. Peek does not consume the byte; the handler reads the
		// original body when the peek finds EOF.
		buffered := bufio.NewReader(r.Body)
		if _, err := buffered.Peek(1); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return &validator.UnsupportedMediaTypeError{ContentType: contentType}
		}
		return &validator.UnsupportedMediaTypeError{ContentType: contentType}
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return &validator.UnsupportedMediaTypeError{ContentType: contentType}
	}
	if mediaType == httpx.MIMEApplicationJSON || strings.HasSuffix(mediaType, "+json") {
		return nil
	}
	return &validator.UnsupportedMediaTypeError{ContentType: mediaType}
}

func (h *typedHandler[Req, Resp]) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		reqType := reflect.TypeFor[Req]()

		var req Req
		if reqType != noBodyType {
			if reqType.Kind() == reflect.Struct {
				// Query and body values are bound first. Path parameters are
				// bound last because the URL path is authoritative: a query or
				// body value must not override the path a route was matched on.
				if err := bindError(zh.Bind.Query(r, &req, zh.WithTaggedOnly())); err != nil {
					return err
				}
			}
			if hasRequestBody(r.Method, reqType) && r.Body != nil && r.ContentLength != 0 {
				if err := requireJSONContentType(r); err != nil {
					return err
				}
				body := bind.NewRequestBody(r.Body, r.ContentLength)
				if err := zh.Bind.JSON(body, &req); err != nil && !errors.Is(err, io.EOF) {
					return bindError(err)
				}
			}
			if reqType.Kind() == reflect.Struct {
				if err := bindError(zh.Bind.Path(r, &req)); err != nil {
					return err
				}
				if err := zh.ValidatorForRequest(r).Struct(&req); err != nil {
					return err
				}
			}
		}

		resp, err := h.fn(w, r, &req)
		if err != nil {
			return err
		}
		return h.render(w, resp)
	}).ServeHTTP(w, r)
}

func (h *typedHandler[Req, Resp]) render(w http.ResponseWriter, resp *Resp) error {
	if reflect.TypeFor[Resp]() == noContentType {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}

	status := h.endpoint.Status
	if status == 0 {
		status = http.StatusOK
	}
	return zh.Render.JSON(w, status, resp)
}

// bindError wraps binding failures so the framework renders them as 400 Bad
// Request. Unknown-field errors are returned unchanged because they map to
// 422 Unprocessable Entity, and body-size errors are returned unchanged so
// they map to 413.
func bindError(err error) error {
	if err == nil {
		return nil
	}
	if validator.IsBindError(err) {
		return err
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return err
	}
	if validator.IsUnknownFieldError(err) {
		return err
	}
	return &validator.BindError{Err: err}
}

// hasRequestBody reports whether the method and request type take a JSON body.
func hasRequestBody(method string, t reflect.Type) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace, http.MethodConnect:
		return false
	}
	if t == noBodyType || t == emptyStructType {
		return false
	}
	if t.Kind() == reflect.Struct {
		return hasJSONFields(t)
	}
	return true
}

// requestBodyRequired reports whether the request type requires a JSON body.
// It is true when at least one field that encoding/json decodes from the body
// has the required validation rule, so a type whose fields are all optional
// accepts an empty body.
func requestBodyRequired(t reflect.Type) bool {
	if t == nil || t.Kind() != reflect.Struct {
		return false
	}

	visited := map[reflect.Type]bool{t: true}

	var walk func(reflect.Type) bool
	walk = func(rt reflect.Type) bool {
		for field := range rt.Fields() {
			name, _ := parseJSONTag(field.Tag.Get("json"))
			if name == "-" {
				continue
			}

			ft := field.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if field.Anonymous && name == "" && ft.Kind() == reflect.Struct {
				if !visited[ft] {
					visited[ft] = true
					if walk(ft) {
						return true
					}
				}
				continue
			}
			if field.PkgPath != "" {
				continue
			}
			if validationHas(field.Tag.Get("validate"), "required") {
				return true
			}
		}
		return false
	}

	return walk(t)
}

// hasJSONFields reports whether t has at least one field that encoding/json
// would encode or decode.
func hasJSONFields(t reflect.Type) bool {
	visited := map[reflect.Type]bool{t: true}

	var walk func(reflect.Type) bool
	walk = func(rt reflect.Type) bool {
		for field := range rt.Fields() {
			name, _ := parseJSONTag(field.Tag.Get("json"))
			if name == "-" {
				continue
			}

			ft := field.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if field.Anonymous && name == "" && ft.Kind() == reflect.Struct {
				if !visited[ft] {
					visited[ft] = true
					if walk(ft) {
						return true
					}
				}
				continue
			}
			if field.PkgPath != "" {
				continue
			}
			return true
		}
		return false
	}

	return walk(t)
}

type operationInfo struct {
	Endpoint Endpoint
	Req      reflect.Type
	Resp     reflect.Type

	// middleware holds middleware applied with [Wrap]. Collect includes it
	// when inferring security requirements.
	middleware []zh.MiddlewareFunc
}

func (h *typedHandler[Req, Resp]) openAPIOperation() operationInfo {
	return operationInfo{
		Endpoint: h.endpoint,
		Req:      reflect.TypeFor[Req](),
		Resp:     reflect.TypeFor[Resp](),
	}
}

// operationProvider is implemented by handlers created with [Handler]. The
// unexported method keeps unrelated handlers from satisfying it.
type operationProvider interface {
	openAPIOperation() operationInfo
}
