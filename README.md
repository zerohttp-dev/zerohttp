# zerohttp

[![CI](https://github.com/zerohttp-dev/zerohttp/actions/workflows/test.yaml/badge.svg)](https://github.com/zerohttp-dev/zerohttp/actions/workflows/test.yaml)
[![Coverage Status](https://coveralls.io/repos/github/zerohttp-dev/zerohttp/badge.svg?branch=master)](https://coveralls.io/github/zerohttp-dev/zerohttp?branch=master)
[![Go Reference](https://pkg.go.dev/badge/go.zerohttp.dev/zerohttp/v2.svg)](https://pkg.go.dev/go.zerohttp.dev/zerohttp/v2)
[![Release](https://img.shields.io/github/v/release/zerohttp-dev/zerohttp)](https://github.com/zerohttp-dev/zerohttp/releases/latest)

A lightweight, secure-by-default HTTP framework for Go. Built on `net/http` with zero external dependencies.

## Why zerohttp?

**Built on stdlib, not instead of it.** zerohttp builds on Go's `net/http` rather than replacing it, so your handlers stay standard `http.HandlerFunc` and work with existing middleware and tooling.

**Secure by default.** Sensible security headers, request body limits, panic recovery, and request IDs are applied automatically for every request.

**Zero dependencies.** Single module, standard library only, so your service stays lean and easy to upgrade.

**Handler errors that make sense.** Handlers return `error`, and RFC 9457 Problem Details responses are generated for you automatically.

**OpenAPI 3.1 from the same types.** Typed handlers declare their request and response structs, and the spec is generated from them, so documentation, validation, and binding cannot drift apart.

**Typed clients for Go and TypeScript.** The same handlers generate standalone clients, not just a spec. Your SPA and your Go consumers get typed models, parameters, responses, and errors from one source of truth.

## Features

- **Zero dependencies** - Single module, no external deps
- **Secure by default** - Security headers, body limits, recovery, request IDs enabled automatically
- **Standard library foundation** - Built on `net/http`, works with any `http.Handler` middleware
- **Handler errors** - Return `error`, get proper HTTP responses automatically
- **Request binding** - JSON, form, multipart, and query params to structs with struct tags
- **Validation** - Built-in struct validation with 40+ validators
- **Problem Details** - RFC 9457 compliant error responses
- **Middleware** - CORS, rate limiting, auth, circuit breaker, adaptive load shedding, and more
- **API versioning** - Path, header, and vendor media type negotiation, with deprecation and sunset support
- **Web standards** - Problem Details, Digest Fields, Deprecation/Sunset, Prefer, 103 Early Hints, Alt-Svc, and more (see [Standards](#standards))
- **Route introspection** - List routes and label requests by route pattern
- **Asset fingerprinting** - Content-hashed asset URLs from any `fs.FS`, with immutable caching for hashed paths and ETag revalidation for logical ones
- **OpenAPI 3.1** - Generate a spec from typed handlers and your bind/validate structs
- **Generated clients** - Typed Go and TypeScript clients generated from the same handlers and document
- **Metrics** - Optional Prometheus-compatible metrics on a dedicated server, plus OpenTelemetry RED metrics and OTLP export through contrib
- **Tracing and logging** - W3C Trace Context, trace-correlated `log/slog` handlers, and OpenTelemetry adapters through contrib
- **Lifecycle hooks** - Pre/post startup and shutdown hooks
- **Pluggable** - Bring your own validator, tracer, HTTP/3, WebSocket, SSE

## Standards

zerohttp implements these HTTP standards in its core packages and middleware.
For large specifications, the table lists the supported scope rather than
claiming full compliance:

| Standard | Coverage |
|----------|----------|
| [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457.html) | Problem Details for HTTP APIs, including validation errors |
| [RFC 9530](https://www.rfc-editor.org/rfc/rfc9530.html) | Digest Fields (`Content-Digest`, `Repr-Digest`) |
| [RFC 9745](https://www.rfc-editor.org/rfc/rfc9745.html) | `Deprecation` header |
| [RFC 8594](https://www.rfc-editor.org/rfc/rfc8594.html) | `Sunset` header |
| [RFC 8288](https://www.rfc-editor.org/rfc/rfc8288.html) | `Link` headers for deprecation, pagination, and early hints |
| [RFC 7240](https://www.rfc-editor.org/rfc/rfc7240.html) | `Prefer` and `Preference-Applied` |
| [RFC 8297](https://www.rfc-editor.org/rfc/rfc8297.html) | `103 Early Hints` |
| [RFC 7838](https://www.rfc-editor.org/rfc/rfc7838.html) | `Alt-Svc` for HTTP/3 |
| [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html) | Conditional requests, range requests, and content coding in the relevant packages |
| [RFC 9111](https://www.rfc-editor.org/rfc/rfc9111.html) | Shared-cache subset: freshness, `Vary`, revalidation, stale serving, request directives |
| [RFC 5861](https://www.rfc-editor.org/rfc/rfc5861.html) | `stale-while-revalidate` in the cache middleware |
| [RFC 6265](https://www.rfc-editor.org/rfc/rfc6265.html) | Cookies through `net/http` |
| [RFC 7578](https://www.rfc-editor.org/rfc/rfc7578.html) | `multipart/form-data` binding |
| [RFC 8259](https://www.rfc-editor.org/rfc/rfc8259.html) | JSON binding and rendering through `encoding/json` |
| [RFC 3339](https://www.rfc-editor.org/rfc/rfc3339.html) | Date and time formatting through the standard library |
| [RFC 7617](https://www.rfc-editor.org/rfc/rfc7617.html) | HTTP Basic authentication middleware |
| [RFC 2104](https://www.rfc-editor.org/rfc/rfc2104.html) | HMAC request signing middleware |
| [RFC 6797](https://www.rfc-editor.org/rfc/rfc6797.html) | HTTP Strict Transport Security in the security headers middleware |
| [W3C Server-Timing](https://www.w3.org/TR/server-timing/) | Server-Timing middleware |
| [W3C Trace Context](https://www.w3.org/TR/trace-context/) | `traceparent` and `tracestate` propagation in the tracer middleware |
| [IETF RateLimit headers](https://datatracker.ietf.org/doc/draft-ietf-httpapi-ratelimit-headers/) | `RateLimit-*` headers in the rate limit middleware (draft) |

## Installation

```shell
go get go.zerohttp.dev/zerohttp/v2
```

Requires Go 1.27 or later.

## Quick Start

```go
package main

import (
    "context"
    "log"
    "net/http"

    zh "go.zerohttp.dev/zerohttp/v2"
)

func main() {
    app := zh.New()

    app.GET("/hello/{name}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
        name := zh.Param(r, "name")
        return zh.Render.JSON(w, http.StatusOK, zh.M{"message": "Hello, " + name + "!"})
    }))

    log.Fatal(app.Start(context.Background()))
}
```

```shell
go run main.go
curl http://localhost:8080/hello/world
{"message":"Hello, world!"}
```

## Generated clients

The same typed handlers that produce the OpenAPI document also produce the
client. There is no exported spec to drift: `openapi.Collect` returns the
document in memory, and `clientgen.Generate` writes a standalone client.

```go
doc, err := openapi.Collect(app, openapi.Config{Info: info})
if err != nil {
    log.Fatal(err)
}
if err := clientgen.Generate(doc, clientgen.Options{
    Out:      "../web/src/api",
    Language: "ts",       // Omit for Go output.
    Package:  "usersapi", // Required for Go output; ignored for TypeScript.
}); err != nil {
    log.Fatal(err)
}
```

Go clients use the standard library and `go.zerohttp.dev/client/v2`. TypeScript
clients use the fetch-based `@zerohttp/client` runtime. Both cover:

- Typed models, parameters, response statuses, response headers, and documented
  errors.
- JSON, form, multipart, text, binary, and streaming bodies.
- Bearer, basic, API-key, OAuth2, and OIDC security.
- Cookie sessions, CSRF, and refresh on 401.
- Pagination, Server-Sent Events, idempotency, conditional requests, Prefer, and
  rate limit metadata.

Generation is deterministic. Commit the output and run `Generate` with
`Check: true` in CI to fail without writing when the client drifts. See
[`openapi/clientgen`](openapi/clientgen/) for the full guide, including
TypeScript setup and publishing an SDK repository.

## Examples

See the [`examples/`](examples/) directory for focused examples.

Start from [`starter`](https://github.com/zerohttp-dev/starter):
a minimal API starter with typed CRUD, validation, Problem Details, OpenAPI,
health probes, configuration, metrics, tracing, and Docker.

Example applications built on the starter:

- [`example-fullstack`](https://github.com/zerohttp-dev/example-fullstack):
  a full-stack starter with a Solid SPA embedded in the Go binary, cookie JWT
  sessions with CSRF, MongoDB and Redis support, and observability.
- [`example-gateway`](https://github.com/zerohttp-dev/example-gateway):
  an API gateway with routing, authentication, weighted traffic, resilience,
  and tracing.
- [`example-edge-cache`](https://github.com/zerohttp-dev/example-edge-cache):
  an RFC 9111 edge cache with Redis, purge, signed URLs, and tracing.
- [`example-jobs`](https://github.com/zerohttp-dev/example-jobs):
  a simulated pipeline runner with live SSE job logs, Redis Streams replay,
  and Pub/Sub fan-out across replicas.

Integrations such as Redis storage, JWT/JWKS authentication, OpenTelemetry
tracing, and distributed rate-limit stores live in
[`contrib`](https://github.com/zerohttp-dev/contrib).

### Request Binding & Validation

```go
type CreateUserRequest struct {
    Name  string `json:"name" validate:"required,min=2,max=50"`
    Email string `json:"email" validate:"required,email"`
}

app.POST("/users", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    var req CreateUserRequest
    if err := zh.BindAndValidate(r, &req); err != nil {
        return err // Automatic Problem Details response
    }
    // Process valid request...
    return zh.Render.JSON(w, http.StatusCreated, req)
}))
```

### Route Groups with Middleware

```go
app.Group(func(api zh.Router) {
    api.Use(basicauth.New(basicauth.Config{
        Credentials: map[string]string{"admin": "secret"},
    }))
    api.GET("/admin/dashboard", dashboardHandler)
})
```

### Query Parameters

```go
type SearchRequest struct {
    Query string `query:"q" json:"-" validate:"required"`
    Limit int    `query:"limit" json:"-" validate:"max=100"`
}

app.GET("/search", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    var req SearchRequest
    if err := zh.BindAndValidate(r, &req); err != nil {
        return err
    }
    return zh.Render.JSON(w, http.StatusOK, zh.M{"results": []string{}})
}))
```

### Error Handling

```go
app.GET("/users/{id}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    id := zh.Param(r, "id")
    user, err := db.GetUser(id)
    if err != nil {
        // Returned errors become RFC 9457 responses automatically.
        return zh.NewProblemDetail(http.StatusNotFound, "user not found")
    }
    return zh.Render.JSON(w, http.StatusOK, user)
}))
```

### OpenAPI 3.1

Typed handlers declare their request and response types, and the spec is generated from them:

```go
type UserCreateRequest struct {
    Name string `json:"name" validate:"required,min=2"`
}

app.POST("/users", openapi.Handler[UserCreateRequest, UserResponse](
    openapi.Endpoint{Summary: "Create a user", Status: http.StatusCreated},
    func(w http.ResponseWriter, r *http.Request, req *UserCreateRequest) (*UserResponse, error) {
        return createUser(req)
    },
))

_, _ = openapi.Collect(app, openapi.Config{
    Info:          openapi.Info{Title: "Users API", Version: "1.0.0"},
    ServeDocument: true,
})
```

JSON only: no UI, no YAML. Schemas are derived from the same structs and `validate` tags used for binding. See [`examples/core/openapi`](examples/core/openapi). The same handler types generate typed Go and TypeScript clients; see [Generated clients](#generated-clients).

### Response Helpers

```go
app.GET("/health", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    return zh.Render.Text(w, http.StatusOK, "healthy")
}))

app.GET("/docs", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    return zh.Render.Redirect(w, r, "https://pkg.go.dev/go.zerohttp.dev/zerohttp/v2", http.StatusFound)
}))
```

## Observability

The core framework stays dependency-free and exposes extension points for
metrics, logs, and traces. The
[`contrib`](https://github.com/zerohttp-dev/contrib) modules connect those
hooks to OpenTelemetry over OTLP gRPC or HTTP.

### Metrics

Built-in HTTP metrics remain Prometheus-compatible. Set
`metrics.Config.Observer` to record standard OpenTelemetry HTTP server RED
metrics (`http.server.request.duration`, request and response body sizes, and
active requests) with `contrib/metrics/otel`:

```go
observer, err := otelmetrics.NewObserver(otelmetrics.Config{
    MeterProvider:        provider.MeterProvider,
    RecordBodySize:       true,
    RecordActiveRequests: true,
})
if err != nil {
    log.Fatal(err)
}

app := zh.New(zh.Config{
    Metrics: zhmetrics.Config{
        Enabled:  new(true),
        Observer: observer,
    },
})
```

`contrib/metrics/otel/registry` implements `metrics.Registry` over an
OpenTelemetry meter for custom metrics, collectors, `Gather`, and `/metrics`.
Its handles accept the request context, so the core `metrics.CounterInc`,
`metrics.GaugeSet`, `metrics.HistogramObserve`, and `metrics.BindContext`
helpers attach OpenTelemetry exemplars. `contrib/metrics/otel/otlp` builds the
`MeterProvider` and reader. When the observer is also enabled, pass
`metrics.BuiltinHTTPMetricNames()` to the adapter's `Ignore` list so the
built-in HTTP metrics are not exported under both naming schemes.

### Logs

`log.NewTraceHandler` wraps any `slog.Handler` and adds `trace_id` and
`span_id` from the active span context. `log.NewFanoutHandler` forwards records
to multiple handlers, such as an OTLP log exporter and a JSON stdout handler:

```go
logger := slog.New(log.NewFanoutHandler(
    otlpHandler,
    log.NewTraceHandler(slog.NewJSONHandler(os.Stdout, nil)),
))
app := zh.New(zh.Config{Logger: logger})
```

`contrib/log/otel/otlp` exports logs over OTLP and populates log record trace
IDs from active spans. For custom tracers, pass an extractor with
`log.WithTraceContextExtractor`.

### Traces

`middleware/tracer` propagates W3C Trace Context. `trace.SpanContextFromContext`
reads the active span context for log correlation and metric exemplars, and
tracers can implement `trace.SpanContextProvider` to expose it.
`contrib/middleware/tracer/otel` adapts an OpenTelemetry tracer, with OTLP
export in its `otlp` submodule.

See the [contrib documentation](https://zerohttp.dev/docs/contrib/) and the
runnable [`observability` example](https://github.com/zerohttp-dev/contrib/tree/master/examples/observability)
for a complete server wiring traces, metrics, and logs together.

## Configuration

zerohttp uses struct-based configuration:

```go
app := zh.New(zh.Config{
    HTTP: zh.HTTPConfig{Addr: ":8080"},
    TLS: zh.TLSConfig{
        Addr:     ":8443",
        CertFile: "cert.pem",
        KeyFile:  "key.pem",
        // Optional: restrict TLS versions and cipher suites
        MinVersion:   tls.VersionTLS13, // default
        MaxVersion:   tls.VersionTLS13,
        CipherSuites: []uint16{tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256},
    },
    RequestBodySize: requestbodysize.Config{
        MaxBytes: 5 * 1024 * 1024, // 5MB
    },
})
```

## Secure by Default

These middlewares are applied automatically:

- **Request ID** - Unique IDs for tracing
- **Panic Recovery** - Graceful panic handling with stack traces
- **Request Body Size Limits** - DoS protection (1MB default)
- **Security Headers** - CSP, HSTS, X-Frame-Options, etc.
- **Request Logging** - Structured request/response logging

Disable or customize via `zh.Config`.

## Asset Fingerprinting

`NewAssets` walks a filesystem once at startup and maps each eligible file to
a name with a short SHA-256 content hash inserted before the final extension
(files with an extension, skipping dotfiles and dot directories). Register the
manifest with `AssetsFS` and build URLs with `URL` from handlers or templates:

```go
//go:embed public
var publicFiles embed.FS

assets, err := zh.NewAssets(publicFiles, zh.AssetConfig{
    Dir:    "public",
    Prefix: "/public/",
})
if err != nil {
    log.Fatal(err)
}
app.AssetsFS(assets)

assets.URL("style.css")
// -> "/public/style-9f2c1a7b3e.css"
```

Fingerprinted names in the manifest are served with
`Cache-Control: public, max-age=31536000, immutable`. Unhashed logical paths
stay correct with `Cache-Control: no-cache` and ETag revalidation, and a stale
or mistyped hash returns the NotFound handler. Fingerprinted responses are
verified against the file's current content, so a file changed after startup
is not served under its old hash. ETags, range requests, HEAD, content types,
and directory index handling match the existing static handler.

When registered through a versioning group, add the asset prefix to the
versioning `Config.ExcludedPaths` so version negotiation does not rewrite
asset requests.

## Storage

The `storage` package provides a shared interface for middleware storage backends. Implement `storage.Storage` once (for Redis, PostgreSQL, etc.) and reuse it across multiple middlewares via adapters:

```go
import (
    "go.zerohttp.dev/zerohttp/v2/middleware/cache"
    "go.zerohttp.dev/zerohttp/v2/middleware/idempotency"
    "go.zerohttp.dev/zerohttp/v2/storage"
)

// Implement storage.Storage and storage.Locker in your own package
type MyRedis struct { /* ... */ }
func (r *MyRedis) Get(ctx context.Context, key string) ([]byte, bool, error) { /* ... */ }
func (r *MyRedis) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error { /* ... */ }
func (r *MyRedis) Delete(ctx context.Context, key string) error { /* ... */ }
func (r *MyRedis) Lock(ctx context.Context, key string, ttl time.Duration) (storage.LockToken, bool, error) { /* ... */ }
func (r *MyRedis) Unlock(ctx context.Context, key string, token storage.LockToken) error { /* ... */ }

// One backend, multiple middlewares
redis := &MyRedis{}

cacheStore, err := cache.NewStorageAdapter(redis)
if err != nil {
    log.Fatal(err)
}
app.Use(cache.New(cache.Config{
    Store: cacheStore,
}))

idempotencyStore, err := idempotency.NewStorageAdapter(redis)
if err != nil {
    log.Fatal(err)
}
app.Use(idempotency.New(idempotency.Config{
    Store: idempotencyStore,
}))
```

A ready-made Redis implementation is available in
[`contrib/storage/redis`](https://github.com/zerohttp-dev/contrib/tree/master/storage/redis).

## Benchmarks

In-process comparison against `net/http`, Echo, Fiber, Gin, and Chi on the
same routes and handlers. Median of 6 runs at `GOMAXPROCS=12` on an Apple M2
Pro with Go 1.27.5. There is no network involved.

| Framework | GET `/users/{id}` | GET + 3 middleware | POST JSON decode | Allocs (GET) |
|---|---:|---:|---:|---:|
| zerohttp | 135 ns | 143 ns | 428 ns | 2 |
| `net/http` | 131 ns | 138 ns | 430 ns | 2 |
| Echo | **58 ns** | **88 ns** | 392 ns | **0** |
| Fiber | 102 ns | 118 ns | **257 ns** | **0** |
| Gin | 174 ns | 186 ns | 508 ns | 3 |
| Chi | 310 ns | 320 ns | 519 ns | 5 |

zerohttp routes through `net/http`'s `ServeMux`, so it tracks the standard
library within noise and adds no allocations of its own. The two allocations
per GET come from `ServeMux` wildcard matching and setting the response
`Content-Type`. Echo and Fiber use their own routing and context pooling, and
Fiber runs on fasthttp rather than `net/http`, so it is not a like-for-like
server comparison.

The harness, workloads, and methodology live in [`benchmarks/`](benchmarks).
Run `make bench` and `make compare` there to reproduce the numbers.

## Testing

The `zhtest` package provides fluent test helpers:

```go
func TestGetUser(t *testing.T) {
    app := setupRouter()
    req := zhtest.NewRequest(http.MethodGet, "/users/123").Build()
    w := zhtest.Serve(app, req)
    zhtest.AssertWith(t, w).Status(http.StatusOK).JSONPathEqual("name", "John")
}
```

The repository also contains the secprobe security conformance suite in
[`secprobe/`](secprobe). It runs the reference fixture against shared cases over
HTTP, TLS, and mTLS, including a negative control that disables each middleware
group and proves its cases catch the missing behavior. CI runs it on every
change.

## License

MIT License - see [LICENSE](LICENSE) for details.
