# OpenAPI client generator

`openapi/clientgen` turns a zerohttp OpenAPI 3.1 document into a standalone,
typed Go client. Generated clients depend only on the standard library and the
`go.zerohttp.dev/client/v2` runtime, so they can live in another module or
another repository.

## Generate

The server owns generation. It already has the document after
`openapi.Collect`, so generation is a direct call:

```go
doc, err := openapi.Collect(app, openapi.Config{Info: info})
if err != nil {
    log.Fatal(err)
}
err = clientgen.Generate(doc, clientgen.Options{
    Out:     "../users-sdk/usersapi",
    Package: "usersapi",
})
if err != nil {
    log.Fatal(err)
}
```

Run this from a small command in the server repository or at build time. `Out`
may point at a checkout of a separate SDK repository. Pass `Module` only when
the output directory is itself a module root. Generation writes the same
deterministic files every time:

| File | Contents |
|------|----------|
| `client.gen.go` | `Client`, `NewClient`, and one method per operation |
| `models.gen.go` | Models, enums, unions, typed results, and typed errors |
| `params.gen.go` | Parameter structs for query, header, and cookie parameters |
| `doc.gen.go` | Package documentation and the default base URL |
| `openapi.json` | The input document, embedded for reference |
| `go.mod` | Created once when `Module` is set and the file is missing |
| `zhclient.lock` | Generator version, spec hash, and runtime version |

`go.mod` is created only when `Module` is set and the file is missing, because
the SDK repository owns its dependencies. Everything else is regenerated.

## Use a generated client

```go
c, err := usersapi.NewClient(
    zhclient.WithBaseURL("https://api.example.com"),
    zhclient.WithSecurityBearerToken(usersapi.SecurityBearerAuth, token),
)
if err != nil {
    return err
}

user, err := c.GetUser(ctx, 42)
if err != nil {
    if apiErr, ok := errors.AsType[*usersapi.GetUserError](err); ok && apiErr.Status404 != nil {
        return apiErr.Status404
    }
    return err
}
```

Generated methods take path parameters positionally, group query, header, and
cookie parameters into an `<Operation>Params` struct, and take a body when the
operation documents one. Optional parameters and body fields are pointers or
`zhclient.Optional[T]`.

## Models

- Objects, arrays, maps, primitives, nullable values, boolean schemas, and
  component aliases.
- Named enums with generated constants.
- `allOf` objects are merged, and conflicting definitions fail generation.
- `additionalProperties` generates maps. Objects that mix fixed properties and
  additional properties get custom JSON codecs that preserve unknown members.
  Boolean schemas also work: `true` allows arbitrary values and
  `additionalProperties: false` closes a fixed object. In other positions,
  `false` fails generation because no value can satisfy it.
- Discriminated `oneOf` generates a variant interface and a discriminator-based
  unmarshaler. A `oneOf`, `anyOf`, or multi-type array without a discriminator
  becomes an explicit `json.RawMessage` wrapper instead of a guess.
- Component references for parameters, request bodies, response headers, and
  responses are resolved, including reference chains.
- `readOnly` and `writeOnly` fields produce `<Type>Input` and `<Type>Output`
  variants only when a component is used in both directions and its effective
  fields differ.

A field that is both optional and nullable uses `zhclient.Optional[T]`:

```go
type UserPatchRequest struct {
    Name zhclient.Optional[string] `json:"name,omitempty"`
}

req := usersapi.UserPatchRequest{Name: zhclient.Some("Ada")}
```

Unset optionals are omitted. `zhclient.Null[T]()` writes an explicit JSON
null, and `zhclient.Some(value)` writes the value. Optional arrays and maps also
use `zhclient.Optional`, so an explicitly empty slice or map is sent instead of
being dropped by `omitempty`.

## Bodies and streaming

Request bodies support JSON, `application/x-www-form-urlencoded`,
`multipart/form-data`, text, binary, and streaming. Form and multipart bodies
are structs serialized by `zhclient.FormBody` and `zhclient.MultipartBody`;
`[]byte` multipart fields become file parts.

Responses support JSON, text, and binary or streaming. Streaming responses
return `*zhclient.Stream`, whose `Body` the caller closes. A streaming request
body is an `io.Reader`; because it cannot be replayed, it disables CSRF retry,
session refresh, and request retries for that call.

## Pagination

Mark a typed route with `openapi.Endpoint.Paginated` to document the response
headers written by the server's `pagination` package. When the response also
takes a `page` query parameter, the generated client returns an
`<Operation>Result` with typed header fields, a `Pagination` method, and an
`<Operation>Pages` iterator:

```go
users, err := zhpagination.Collect(c.ListUsersPages(ctx, params))
if err != nil {
    return err
}
```

`Pagination` reads `X-Total`, `X-Total-Pages`, `X-Page`, and `X-Per-Page`, and
derives previous and next navigation when the optional headers are absent. The
iterator follows the reported next page, never mutates the caller's params, and
stops when no valid next page remains or a page request returns 304 Not
Modified. `zhpagination.FromHeader` parses the same metadata from an
`http.Header` directly.

## Server-sent events

A `text/event-stream` response with a schema becomes a typed
`*zhsse.Stream[T]`. The stream decodes the SSE wire format, ignores comments
and heartbeats, tracks `Last-Event-ID`, and reconnects using the server's retry
delay:

```go
stream, err := c.ListEvents(ctx, params)
if err != nil {
    return err
}
defer stream.Close()

for event, err := range stream.Events() {
    if err != nil {
        return err
    }
    handle(event.Name, event.Data)
}
```

Event data decoding follows the declared schema: string schemas decode raw
data with `zhsse.String` (or `zhsse.Text` for a defined string type and
`zhsse.Time` for date-time), byte schemas use `zhsse.Bytes`, and every other
schema uses `zhsse.JSON[T]`. Nullable schemas wrap the decoder with
`zhsse.Ptr`. The generated reconnect function repeats the original request
with `Last-Event-ID` when an event ID was seen, so missed events can be
replayed by the server. Without a schema, the method keeps returning the raw
`*zhclient.Stream`.

## Idempotency and conditional requests

`openapi.Endpoint.Idempotent` documents the `Idempotency-Key` request header
and the `X-Idempotency-Replay` response header. Generated methods create a key
with `zhclient.NewIdempotencyKey` when the caller does not supply one, and the
runtime retries reuse that key. `X-Idempotency-Replay` is exposed as a typed
result field.

`openapi.Endpoint.Conditional` documents `If-None-Match`, `If-Match`, `ETag`, a
304 response for GET and HEAD, and a 412 response for failed preconditions. The
generated result exposes `ETag` and `NotModified`; a 304 is returned as a
successful result instead of an error. Pass the previous result's `ETag` as
`IfNoneMatch` to revalidate.

## Preferences and rate limits

`openapi.Endpoint.Prefer` documents the `Prefer` request header and
`Preference-Applied` response header. Build values with the `prefer` runtime
package:

```go
value, err := prefer.Preferences{RespondAsync: true}.Header()
params.Prefer = &value
```

`openapi.Endpoint.RateLimited` documents both standard and legacy rate limit
response headers on successful responses, plus the 429 rejection response with
`Retry-After`. Generated results expose `RateLimitInfo`, which parses the
policy, limit, remaining quota, window, reset time, and `Retry-After` into
`ratelimit.Info`. Generated error types expose the same method so a throttled
call can read the quota and retry delay.

## Versioning

Use `zhclient.WithAPIVersion("v2")` to send the `API-Version` header, or
`zhclient.WithAPIVersionHeader(name, version)` for a custom header. Use
`zhclient.WithAccept(mediaType)` for vendor media type negotiation. A caller
header or generated per-operation Accept always takes precedence.

## Parameters and servers

Path, query, header, and cookie parameters support the OpenAPI serialization
rules the generator can prove are lossless:

- `form` for query and cookie parameters, with `explode`.
- `spaceDelimited`, `pipeDelimited`, and `deepObject` for query parameters.
- `simple` for path and header parameters.
- Scalar query parameters with `allowReserved`.

Server variables are expanded from their defaults. A relative server URL is
resolved against the document's default server, and an operation-level server
override is sent as the request's `BaseURL`.

## Security

Security scheme names and OAuth2 or OIDC scopes become package constants, and
each operation carries its OR and AND requirements:

```go
c, err := usersapi.NewClient(
    zhclient.WithSecurityBearerTokenSource(usersapi.SecurityOAuth2, source),
    zhclient.WithSecurityAPIKey(usersapi.SecurityAPIKey, "header", "X-API-Key", key),
)
```

`WithSecurityBearerTokenSource` accepts a `zhclient.TokenSource`. When the
source also implements `zhclient.ScopedTokenSource`, the scopes for the
operation are passed to `TokenScopes`. OR requirements succeed when any one
named scheme is configured; AND requirements require every scheme.

## Responses and errors

An operation with multiple success statuses or response headers returns a
typed result:

```go
result, err := c.GetUser(ctx, 42)
result.StatusCode
result.ETag
result.Status200
```

Every documented non-2xx response, including status ranges and `default`,
produces a typed error that wraps `*zhclient.Error`:

```go
if apiErr, ok := errors.AsType[*usersapi.GetUserError](err); ok {
    apiErr.Base.IsStatus(http.StatusNotFound)
    apiErr.Base.Header
    apiErr.Status404
    apiErr.Default
}
```

JSON and text error bodies are decoded. Binary error bodies remain available
through `apiErr.Base.Body`. Malformed documented error bodies surface as
`*zhclient.DecodeError`.

## Drift detection in CI

Commit generated output and run the same generation with `Check` in the
server's CI:

```go
err := clientgen.Generate(doc, clientgen.Options{
    Out:     "../users-sdk/usersapi",
    Package: "usersapi",
    Check:   true,
})
```

`Check` reads the existing files and fails with the list of missing or
out-of-date outputs. It never writes.

## Publish an SDK repository

A generated client is a normal Go module. A repository can contain one or
several generated packages:

```
users-sdk/
  go.mod                 module example.com/sdk/users
  usersapi/              generated package
  .github/workflows/
    verify.yaml          build, vet, and tests
```

Recommended workflow:

1. Generate from the server into the SDK checkout, using the zerohttp version
   pinned in the server's `go.mod`.
2. Commit the output and the lock file.
3. Check drift from the server's CI by regenerating with `Check: true` against
   the SDK checkout.
4. Run `go test ./...` and `go vet ./...` in the SDK repository.
5. Tag the module with semantic versions, for example `usersapi/v1.2.0` when
   the package is in a subdirectory.
6. Pin the runtime with `go get go.zerohttp.dev/client/v2@v2.3.0`. The generated
   `go.mod` records the minimum runtime version.

See [`examples/sdk_repository`](../../examples/sdk_repository) for a complete
repository layout and CI workflow.

## Limits

Generation fails instead of guessing. The remaining unsupported constructs
are:

- OpenAPI 3.0 documents, YAML input, remote specs, and remote `$ref` resolution.
- Parameter `content` objects, label and matrix path styles, nested array
  parameters, object cookie parameters, and object parameters with
  `additionalProperties`.
- Nested objects in form and multipart bodies.
- Streaming responses combined with response headers or multiple success
  statuses.
- Object and array enum schemas, and `not`.
- Nullable component schemas. Nullable fields and inline schemas are supported.
- `$ref` siblings other than annotations, `x-*` extensions, `readOnly`, and
  `writeOnly`.
- Unrecognized JSON Schema keywords. Validation is strict and covers component
  schemas, parameters, headers, request bodies, and every response media type,
  including media types that generation does not select.
- Unconstrained schemas, unless `Options.AllowAny` is set.
