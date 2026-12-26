# OpenAPI client generator

`openapi/clientgen` generates a standalone, typed Go or TypeScript client from a
zerohttp OpenAPI 3.1 document. Generated code depends only on the language
runtime, not the server.

## Generate

The server owns generation and already has the document after `openapi.Collect`:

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

Run this from the server repository or at build time. `Out` may be an SDK
checkout; `Module` creates a `go.mod` only when the file is missing. Output is
deterministic:

| File | Contents |
|------|----------|
| `client.gen.go` | `Client`, `NewClient`, and one method per operation |
| `models.gen.go` | Models, enums, unions, typed results, and typed errors |
| `params.gen.go` | Parameter structs for query, header, and cookie parameters |
| `doc.gen.go` | Package documentation and the default base URL |
| `go.mod` | Created once when `Module` is set and the file is missing |
| `zhclient.lock` | Generator version, spec hash, runtime version, and a custom TypeScript runtime import |

Request bodies default to JSON, then form, multipart, text, and binary. Set
`Options.RequestMediaType` to prefer a declared type; operations without it keep
the default order. Set `Options.IncludeDocument` to copy the input document to
`openapi.json`; it is off by default because `zhclient.lock` already records
the spec hash, and the copied file hashes to that same `specSha256`. Generation
removes renderer files the current run no longer emits, including files left by
a different language, and `Check` reports them as stale.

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

Path parameters are positional, other parameters form an `<Operation>Params`
struct, and optional fields are pointers or `zhclient.Optional[T]`. Go methods
take `(ctx, params, body)`; TypeScript methods take `(body, params, options)`.
An optional nullable JSON body uses `zhclient.Optional[T]` so callers can omit
it or send an explicit `zhclient.Null[T]()`.

## TypeScript clients

Set `Language: "ts"` for an ES module TypeScript client:

```go
err := clientgen.Generate(doc, clientgen.Options{
    Language: "ts",
    Out:      "../web/src/api/generated",
})
```

| File | Contents |
|------|----------|
| `client.gen.ts` | `Client`, `ClientOptions`, the default base URL, and one method per operation |
| `models.gen.ts` | Interfaces, aliases, enums, union types, and inline nested objects |
| `params.gen.ts` | Parameter interfaces for query, header, and cookie parameters |
| `results.gen.ts` | Result types for operations with typed response metadata |
| `errors.gen.ts` | Typed `ApiError` subclasses for documented failure responses |
| `index.gen.ts` | Re-exports of the generated modules |
| `zhclient.lock` | Generator version, spec hash, runtime version, and a custom TypeScript runtime import |

Set `Options.IncludeDocument` to keep a copy of the input `openapi.json`; it is
off by default. The runtime is source-only and not published to npm. Build
[`tsclient`](tsclient/) and install it with a file or workspace dependency, or
set `Options.RuntimeImport` when it is packaged under another name. Then run
`tsc --strict --noEmit` over the generated directory:

```ts
import { ApiError } from "@zerohttp/client"
import { Client } from "./api/generated/index.gen.js"

const client = new Client({ baseUrl: "https://api.example.com" })

try {
  const user = await client.getUser(42)
  const created = await client.createUser({ name: "Ada" })
  console.log(user.name, created.id)
} catch (error) {
  if (error instanceof ApiError && error.status === 404) {
    // Problem Details are parsed into error.problem.
  }
}
```

Operations with documented failures throw typed error classes that extend
`ApiError`, so `instanceof ApiError`, `status`, `headers`, `body`, `problem`,
and `fieldErrors` all work. The undecorated error remains available as `.base`,
matching the Go client's `Base` field.

Path parameters are positional, other parameters form
`Params.<Operation>Params`, and a request body is the `body` argument. Configure
`baseUrl`, headers, credentials, auth, interceptors, and fetch on
`HttpClientOptions`; `client.http` exposes the runtime directly.

TypeScript covers the same features as Go. A discriminated `oneOf` narrows
each variant with its literal tag, so `pet.kind === "cat"` discriminates the
union. Other differences: `date-time` is `string` except in response headers,
where it is `Date`; `byte` is base64 `string`; `binary` is `Uint8Array | Blob`
in multipart bodies and `string` elsewhere; unconstrained schemas are
`unknown`; and integers are `number`, so `int64` values beyond 2^53 lose
precision. JSON bodies reject `NaN` and infinities instead of sending `null`.
Both runtimes send `Accept: application/json` when an operation selects no
other representation and the caller does not configure one. CSRF management
and session refresh
are available through `HttpClientOptions`. Cookie request parameters and
cookie API keys throw in browsers, which cannot set `Cookie`. Cookie jars are
browser-native in TypeScript; Node `fetch` does not persist cookies, so cookie
sessions and CSRF double-submit need a cookie-managing fetch there. Session
requests follow same-origin redirects when the runtime can read the redirect
target, while browser manual redirects are opaque and refused. Automatic
retries beyond CSRF and session refresh remain Go-only. Go output remains the
default.

## Package layout

The root package owns `Generate`, options, lock files, and output.
`internal/engine` holds shared OpenAPI analysis, `internal/golang` and
`internal/typescript` render the clients, and `internal/clienttest` holds shared
test helpers.

## Models

- Objects, arrays, maps, primitives, nullable values, boolean schemas, aliases,
  and named enums with constants.
- `allOf` is merged and conflicts fail generation. `additionalProperties`
  becomes a map; mixed objects use codecs that preserve unknown members. `true`
  allows any value and `false` closes a fixed object, but fails elsewhere.
- Discriminated `oneOf` generates a variant interface and unmarshaler. Other
  `oneOf`, `anyOf`, and multi-type schemas become `json.RawMessage`. A
  discriminator on an `allOf` schema fails generation; put it on a `oneOf`.
- References are resolved, including chains. `readOnly` and `writeOnly` produce
  `<Type>Input` and `<Type>Output` variants only when the directions differ.

A field that is both optional and nullable uses `zhclient.Optional[T]`:

```go
type UserPatchRequest struct {
    Name zhclient.Optional[string] `json:"name,omitempty"`
}

req := usersapi.UserPatchRequest{Name: zhclient.Some("Ada")}
```

Unset optionals are omitted, `zhclient.Null[T]()` sends JSON null, and
`zhclient.Some(value)` sends the value. Optional arrays and maps use it too, so
an explicitly empty value is not lost to `omitempty`.

## Bodies and streaming

Request bodies support JSON, form, multipart, text, binary, and streaming. Form
and multipart bodies are structs serialized by `zhclient.FormBody` and
`zhclient.MultipartBody`. Nested objects and arrays become JSON text values
using JSON field names; arrays repeat by default and `encoding` style or explode can join them with
commas, spaces, or pipes. `format: binary` members are file parts and honor an
encoding content type; `format: byte` members are base64 text fields, and
nested values accept JSON content types. Encoding headers, `allowReserved`, and
non-JSON value content types fail generation.

Responses support JSON, text, binary, and streaming. Streaming responses return
`*zhclient.Stream`, whose `Body` the caller closes. Streaming request bodies
cannot be replayed, so they disable CSRF retry, session refresh, and retries for
that call.

## Pagination

Mark a typed route with `openapi.Endpoint.Paginated` to document the response
headers written by the server's `pagination` package. A list operation that
takes a `page` query parameter returns an `<Operation>Result` with typed headers,
a `Pagination` method, and a page iterator:

```go
users, err := zhpagination.Collect(c.ListUsersPages(ctx, params))
if err != nil {
    return err
}
```

`Pagination` reads `X-Total`, `X-Total-Pages`, `X-Page`, and `X-Per-Page` and
derives navigation when optional headers are absent. The iterator takes the
same path and body arguments as the operation, so nested collection routes and
paginated POST searches are supported. It follows the reported next page and
stops at the end or on a 304. A later page failure preserves the pages already
read: Go returns them alongside the error, and TypeScript throws
`CollectPagesError` with the partial list in `items`.

## Server-sent events

A `text/event-stream` response with a schema becomes a typed
`*zhsse.Stream[T]`:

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

The stream handles comments, heartbeats, `Last-Event-ID`, retry hints, and
reconnects. String schemas decode raw data, byte schemas use `zhsse.Bytes`, and
other schemas use `zhsse.JSON[T]`. Without a schema the method returns the raw
`*zhclient.Stream`.

## Idempotency and conditional requests

`openapi.Endpoint.Idempotent` documents `Idempotency-Key` and
`X-Idempotency-Replay`. Generated methods create a key when the caller does not
supply one, and retries reuse it.

`openapi.Endpoint.Conditional` documents `If-None-Match`, `If-Match`, `ETag`, a
304 for GET and HEAD, and a 412 for failed preconditions. Results expose `ETag`
and `NotModified`, and a 304 is a successful result.

## Preferences and rate limits

`openapi.Endpoint.Prefer` documents `Prefer` and `Preference-Applied`. Build
values with the `prefer` runtime package:

```go
value, err := prefer.Preferences{RespondAsync: true}.Header()
params.Prefer = &value
```

`openapi.Endpoint.RateLimited` documents standard and legacy rate limit headers
plus the 429 response with `Retry-After`. Results and generated errors expose
`RateLimitInfo` from the `ratelimit` package.

## Versioning

Use `zhclient.WithAPIVersion("v2")` for the `API-Version` header,
`zhclient.WithAPIVersionHeader(name, version)` for a custom header, or
`zhclient.WithAccept(mediaType)` for vendor media type negotiation.

## Parameters and servers

Path, query, header, and cookie parameters support the serialization rules the
generator can prove lossless:

- `form` for query and cookie parameters, with `explode`.
- `spaceDelimited`, `pipeDelimited`, and `deepObject` for query parameters.
- `simple` for path and header parameters.
- Scalar query parameters with `allowReserved`.

Header parameters named `Accept`, `Content-Type`, and `Authorization` are
ignored, as OpenAPI 3.1 requires; the generated client owns those headers.

Server variables are expanded from defaults. Relative server URLs resolve
against the document server, and operation-level overrides set `BaseURL` for
that call. A relative path-level server without an absolute document server is
ignored, so the client keeps using its configured base URL.

## Security

Scheme names and OAuth2 or OIDC scopes become constants, and operations carry
their OR and AND requirements:

```go
c, err := usersapi.NewClient(
    zhclient.WithSecurityBearerTokenSource(usersapi.SecurityOAuth2, source),
    zhclient.WithSecurityAPIKey(usersapi.SecurityAPIKey, "header", "X-API-Key", key),
)
```

`WithSecurityBearerTokenSource` accepts a `zhclient.TokenSource`; a
`zhclient.ScopedTokenSource` receives the operation's scopes. OR requirements
need one configured scheme, and AND requirements need all of them.

## Responses and errors

Multiple success statuses or response headers produce a typed result:

```go
result, err := c.GetUser(ctx, 42)
result.StatusCode
result.ETag
result.Status200
```

Response headers decode as strings, numbers, booleans, or `Date` in TypeScript.
An array or object header schema is exposed as its raw string value; the
unparsed wire values are always available through `result.Header` in Go and
`result.headers` in TypeScript.

Every documented non-2xx response, including ranges and `default`, produces a
typed error wrapping `*zhclient.Error`:

```go
if apiErr, ok := errors.AsType[*usersapi.GetUserError](err); ok {
    apiErr.Base.IsStatus(http.StatusNotFound)
    apiErr.Base.Header
    apiErr.Status404
    apiErr.Default
}
```

JSON and text errors are decoded; binary bodies remain in `apiErr.Base.Body`.
Malformed documented errors surface as `*zhclient.DecodeError`.

## Drift detection in CI

Commit generated output and check it from the server's CI:

```go
err := clientgen.Generate(doc, clientgen.Options{
    Out:     "../users-sdk/usersapi",
    Package: "usersapi",
    Check:   true,
})
```

`Check` fails with missing or out-of-date files and never writes.

## Publish an SDK repository

A generated client is a normal Go module. A repository can hold one or several
generated packages:

```
users-sdk/
  go.mod                 module example.com/sdk/users
  usersapi/              generated package
  .github/workflows/
    verify.yaml          build, vet, and tests
```

1. Generate from the server into the SDK checkout.
2. Commit the output and lock file.
3. Check drift in the server's CI with `Check: true`.
4. Run `go test ./...` and `go vet ./...` in the SDK repository.
5. Tag the module, for example `usersapi/v1.2.0`.
6. Pin `go.zerohttp.dev/client/v2@v2.5.0`; a generated `go.mod` created by
   setting `Module` records the minimum runtime version.

See [`examples/sdk_repository`](../../examples/sdk_repository) for a complete
layout and CI workflow.

## Limits

Generation fails instead of guessing. Both backends reject callbacks, response
links, header `content`, parameter `content`, and unrecognized schema keywords.
The remaining limits describe Go output:

- OpenAPI versions other than 3.1, YAML input, remote specs, or remote `$ref`.
- `oneOf` combined with `anyOf`, or a nullable `oneOf` or `anyOf`; add a null
  variant instead.
- Callbacks, response links, or header `content` objects.
- Parameter `content`, label and matrix path styles, nested array parameters,
  object cookie parameters, or object parameters with `additionalProperties`.
- Streaming responses with headers or multiple success statuses.
- Object and array enums, or `not`.
- Nullable component schemas. Nullable fields and inline schemas work.
- `$ref` siblings other than annotations, `x-*`, `readOnly`, and `writeOnly`.
- Unrecognized JSON Schema keywords. Validation covers components, parameters,
  headers, request bodies, and every response media type, selected or not.
- Unconstrained schemas, unless `Options.AllowAny` is set.
- Operation IDs that map to Go runtime `Client` methods such as `Refresh`,
  `Do`, or `HTTPClient`, because the generated method would hide them.
- Header parameter or response header names that are not HTTP tokens.
