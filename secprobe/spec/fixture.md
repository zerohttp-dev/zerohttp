# Fixture guide

This guide describes the fixture surface and the runner conventions implemented
in this repository. The reference fixture is `fixture/` with `fixture.json` at
the repository root.

## Safety

A fixture is a security test service and must never be deployed.

- It refuses to serve test routes unless `SECPROBE_ENABLE=1` is set.
- It binds loopback by default and refuses a non-loopback address unless
  `SECPROBE_ALLOW_REMOTE=1` is set.
- Test secrets, tokens, and certificates are obvious fakes and are published
  with the repository.

## HTTP surface

- `GET /tests/meta` returns JSON with `contract: 1`, `name`, `capabilities`,
  and `disabled`. Recommended fields are `framework`, `frameworkVersion`,
  `adapterVersion`, `transports`, `profiles`, `errorFormat`, and `groups`.
- `POST /tests/meta/reset` returns 204 and clears every mutable state a case
  can observe: caches, idempotency records, rate limits, JWT revocation and
  consumption, request-log capture, circuit breaker state, the cache clock, and
  counters. The runner resets before every case.
- `POST /tests/clock/advance` with `{"milliseconds": N}` advances the
  reference fixture's cache clock. Cache cases use it to cross freshness and
  stale windows without sleeping. The clock resets with the rest of the state.
- `/tests/defaults/...` is a mounted sub-application with zerohttp's built-in
  middleware chain enabled. It exposes `echo` and `panic` routes so cases can
  check secure defaults on success, 404, 405, and panic responses.
- All other test routes live under `/tests/<group>/...`. The case corpus
  defines the exact paths and methods.

## Errors

Middleware errors use `application/problem+json` with at least `status`,
`title`, and `detail`. A request that explicitly prefers `text/plain` may get
the same detail as one line of text. Error bodies never include stack traces,
panic values, credentials, or internal paths.

## Manifest

`fixture.json` declares the fixture to the runner.

- Required: `contractVersion` (1), `name`, `capabilities`, `disableEnv`.
- Execution-relevant optional fields: `transports` (defaults to `http`) and
  `profiles` (TLS and mTLS connection details).
- `framework`, `frameworkVersion`, `adapterVersion`, `errorFormat`,
  `middleware`, and `notes` are accepted for documentation but are not used
  when running cases.
- `capabilities` filters the corpus. A case runs only when every capability it
  needs is declared. A case needs its `group` unless it sets `requires`.
  Missing capabilities are reported as skips, never passes. The declared
  capabilities must match the fixture's `/tests/meta` output;
  `TestFixtureManifestInSync` enforces that for the reference fixture.
- `disableEnv` names the startup environment variable that disables
  middleware for the negative control.

## Profiles

- `http` is implicit and needs no manifest entry.
- `tls` and `mtls` entries declare `caFile` and optionally `portOffset`,
  `serverName`, and, for `mtls`, `clientCertificateFile` and `clientKeyFile`.
  Paths are relative to the manifest. Default port offsets are 1 and 2.
- The runner rewrites the base URL scheme to `https` and adds the offset. It
  loads the CA, and for `mtls` the client certificate and key.
- A case without `profiles` runs over `http` only. Raw cases can run under
  `tls` and `mtls`; the runner performs the handshake with the same profile
  CA and client certificate used for regular HTTP requests.
- The reference fixture's TLS listener requires TLS 1.2 or newer and does not
  offer key exchange without forward secrecy or the RC4 cipher. The end-to-end
  test asserts that TLS 1.0, TLS 1.1, RSA key exchange, and RC4 are rejected
  (CWE-326, CWE-327).

## Cases

A case is one JSON file with `version: 1`, a lowercase `id` and `group`,
`severity`, public `references`, and either one `request` with `expect` or a
sequence of `steps`. Expectations cover status, headers, body, and whether the
server closed the connection. Header assertions are `equals`, `contains`,
`matches`, or `absent`. Body assertions are `equals`, `json` (recursive
subset), or `matches`.

Steps may capture response values into `{{variables}}` and may opt into a
cookie jar. A request may set `delayMillis` to wait before it is sent, which
cases use to cross cache freshness and stale windows. The JSON schema at
`schema/case.schema.json` provides editor support; the runner is the
authoritative validator.

## Negative control

`SECPROBE_DISABLE_MIDDLEWARE` is a comma-separated startup list. The runner's
negative mode restarts the fixture once per group, confirms `/tests/meta`
reports the group as disabled, and requires at least one failure inside that
group and no failures outside it. Groups with no middleware to disable, such as
`framing` and `ordering`, are not part of the negative control.

## Compat

A compat file can override an individual case or skip it. Every override needs
a `reason`. Overrides may adjust representation-level assertions, such as a
different status wording or error body, but must never turn a rejection into a
success.
