# secprobe

secprobe is a zerohttp security conformance testkit: a reference fixture, a
framework-neutral runner, and shared JSON cases for security-sensitive HTTP
behavior. The fixture runs the cases over plain HTTP, TLS, and mutual TLS.

The fixtures are security test services. The binaries refuse to start unless
`SECPROBE_ENABLE=1` is set, bind loopback by default, refuse non-loopback
addresses unless `SECPROBE_ALLOW_REMOTE=1`, and must never be deployed.

## Layout

- `fixture/` builds the zerohttp test server with fixed per-route middleware
  configurations. `fixture/testdata/` holds the published test CA, server, and
  client certificates plus the CRLs used by the revocation cases. Run
  `go run generate.go` in that directory to regenerate all of them.
- `spec/fixture.md` documents the fixture surface and runner conventions.
- `fixture.json` is the fixture manifest.
- `cases/middleware/<group>/` contains middleware cases, and `cases/framing/`
  contains raw protocol framing cases.
- `schema/case.schema.json` documents the case format.
- `runner/` loads cases and executes them over HTTP transports or raw
  connections, including TLS profiles.
- `cmd/fixture` runs the zerohttp fixture.
- `cmd/secprobe` runs or validates the cases.
- `integration_test.go` proves every zerohttp case passes and that each
  group's cases fail when that middleware is disabled.

## Run it

Start the fixture:

```sh
SECPROBE_ENABLE=1 go run ./cmd/fixture -addr 127.0.0.1:8099
```

The fixture serves plain HTTP on the configured address, TLS on the port plus
1, and mutual TLS on the port plus 2. The test certificates are obvious fakes
in `fixture/testdata`.

In another terminal, run the cases:

```sh
go run ./cmd/secprobe run \
  --base-url http://127.0.0.1:8099 \
  --cases ./cases \
  --manifest fixture.json \
  --fail-on low -v
```

`--manifest` filters cases by the manifest's declared capabilities, reports
missing capabilities as skips, and refuses to run against a fixture that was
started with a group disabled. `--compat` applies declared per-case assertion
overrides and skips.

Pass `--junit report.xml` to also write a JUnit XML report. It contains one
`testsuite` and one `testcase` per case, with the case group as `classname` and
the case ID as `name`. Assertion failures become `failure` elements, runner
errors become `error`, and skipped cases become `skipped` with the reason.
Case durations include the reset before each case.

Pass `--sarif report.sarif` to write a SARIF 2.1.0 log for code scanning.
Failures and runner errors become results whose level follows the case
severity, skipped cases use level `none`, and each rule carries the case
references as tags plus a `security-severity` score. The result location points
at the case file.

Select a TLS profile with `--profile`:

```sh
go run ./cmd/secprobe run --cases ./cases --manifest fixture.json --profile tls
go run ./cmd/secprobe run --cases ./cases --manifest fixture.json --profile mtls
```

Split a run across CI jobs with `--shard index/count`. Cases are assigned by a
stable hash of their ID, so every case runs in exactly one shard:

```sh
go run ./cmd/secprobe run --cases ./cases --shard 1/4
```

The runner rewrites `--base-url` to `https` and adds the manifest's
`portOffset`: 1 for `tls`, 2 for `mtls`. The `mtls` profile loads the client
certificate and key declared in the manifest. Cases without a `profiles` array
run under `http` only. Scheme-agnostic cases list `["http", "tls"]` and run in
both; scheme-bound cases such as signed URLs get separate TLS variants where
the signature changes. TLS profiles use HTTP/1.1 so header sanitization and
framing behavior match plain HTTP. See `spec/fixture.md`.

Validate case files without a server:

```sh
go run ./cmd/secprobe validate --cases ./cases
go run ./cmd/secprobe list --cases ./cases --group cache
```

Validation with `--manifest` also fails when the manifest declares a
capability that no non-exempt case guards. A case guards its group by default,
or the capability named by `negative.guard`; capability matching uses the root
before any dot.

Generate a coverage matrix from the case references:

```sh
go run ./cmd/secprobe coverage --cases ./cases --format markdown
go run ./cmd/secprobe coverage --cases ./cases --format json --output coverage.json
```

The report lists case, guarding-case, and high-severity counts per group, then
indexes every `CWE-N` and `ASVS X.Y.Z` reference with the cases and groups that
cite it, and the highest severity among them.

Run the integration and negative-control tests:

```sh
go test ./...
```

The suite includes an end-to-end test that builds `cmd/fixture` and
`cmd/secprobe`, starts the real fixture, runs the CLI over HTTP, TLS, and mTLS,
and drives the negative control with the fixture as an external process. It
also checks the fixture's TLS listener: TLS 1.0, TLS 1.1, RSA key exchange, and
RC4 are rejected, while TLS 1.2 and TLS 1.3 are accepted. The end-to-end test is
skipped under `go test -short ./...`.

## Negative control

Run the fixture once per middleware group with that group disabled:

```sh
SECPROBE_ENABLE=1 go run ./cmd/secprobe negative \
  --manifest fixture.json \
  --server-cmd "go run ./cmd/fixture -addr 127.0.0.1:8099" \
  --cases ./cases
```

The runner restarts the fixture for every claimed group, confirms
`/tests/meta` reports the group as disabled, and requires every case that
guards that group to fail. A case guards its group by default, or every
capability in `requires`. Use `negative.guard` to name a different capability,
or `negative.exempt` with a reason when the case asserts that a route, header,
or rejection condition is absent and cannot distinguish a missing middleware:

```json
"negative": {"guard": "cache"}
"negative": {"exempt": "The case asserts that the default path is absent."}
```

A guarding case that still passes fails the control. Cases outside the group
must keep passing. Groups whose guarding cases are all skipped under the
profile are reported as skipped, never as passes.

To disable one group manually against a running fixture:

```sh
SECPROBE_ENABLE=1 SECPROBE_DISABLE_MIDDLEWARE=cache go run ./cmd/fixture
go run ./cmd/secprobe run --cases ./cases --fail-on low
```

The run must fail. `TestNegativeControl` checks every group this way and
asserts that unrelated groups keep passing.

## Case format

A case is either one request with one expectation or a sequence of steps:

```json
{
  "version": 1,
  "id": "cache-miss-then-hit-001",
  "name": "Cache miss stores an upstream Cache-Status member",
  "group": "cache",
  "severity": "medium",
  "references": ["RFC 9211"],
  "endpoint": "/tests/cache/hit",
  "steps": [
    {
      "request": {"method": "GET"},
      "expect": {
        "status": 200,
        "headers": {"Cache-Status": {"contains": "stored"}},
        "body": {"json": {"call": 1}}
      }
    }
  ]
}
```

Every case must carry public `references` (RFC, specification section, or CWE).
`group` is an open lowercase name. `requires` lists the capabilities needed to
run the case and defaults to the group; when the fixture manifest does not
claim a required capability, the case is reported as a skip.

`negative` controls per-case negative validation. A case guards its group by
default, or every capability in `requires`. Set `negative.guard` to name a
different capability, or `negative.exempt` with a reason when the case asserts
that a route, header, or rejection condition is absent and cannot distinguish a
missing middleware. An exempt case is reported separately by the negative
control instead of being required to fail.

Header and trailer assertions are `equals`, `contains`, `matches` (regexp),
`absent: true`, or `count` for the number of field values. Body assertions are
`equals`, `json` (recursive subset), or `matches`. Header names are
case-insensitive; multi-value headers are compared as a comma-joined value
unless `count` is used. Trailers are read after the body, so they work with the
HTTP client and the raw transport.

Set `tls` on an expectation to assert the negotiated connection:

```json
"tls": {
  "minVersion": "TLS 1.2",
  "maxVersion": "TLS 1.3",
  "ciphers": ["TLS_AES_128_GCM_SHA256", "TLS_AES_256_GCM_SHA384"]
}
```

Version names use the `tls.VersionName` spelling and cipher names use
`tls.CipherSuiteName`. Cases with TLS assertions must list only `tls` or
`mtls` profiles.

Bound the wall-clock time of a request with `duration`:

```json
"duration": {"minMillis": 40, "maxMillis": 5000}
```

Use generous bounds so CI scheduling delays do not create flakiness. The queue
timeout case uses a lower bound to prove that a queued request actually waits.

Check that a workload does not leave goroutines behind with `leak`:

```json
"leak": {"match": "timeoutIgnore", "settleMillis": 1500, "maxDelta": 0, "minPeak": 1}
```

The runner reads `matched` from `/tests/meta/goroutines` before the steps and
polls after them until the increase is within `maxDelta` or the settle deadline
expires. `match` selects goroutine stacks by substring, which ignores idle HTTP
connection goroutines. `minPeak` proves the match observed the workload at
least once; it is useful for handlers that outlive their response.

The runner sends `Accept: application/json` by default
so problem-detail assertions exercise JSON rendering. Set `delayMillis` on a
request to wait before sending it. The reference fixture prefers its
`POST /tests/clock/advance` endpoint for cache freshness cases, which advances
a controllable clock instantly and deterministically; `delayMillis` remains
available for fixtures that cannot expose a clock.

The runner calls `POST /tests/meta/reset` before each case. Use `--no-reset`
when targeting a server that does not expose the endpoint.

### Captures and cookie jars

Steps can capture response values into case-scoped variables and substitute
them in later requests. A case can also opt into a cookie jar:

```json
{
  "id": "csrf-dynamic-token-flow-001",
  "cookies": true,
  "endpoint": "/tests/csrf/protected",
  "steps": [
    {
      "request": {"method": "GET"},
      "expect": {"status": 200},
      "capture": {"csrf": {"cookie": "__Host-csrf_token"}}
    },
    {
      "request": {
        "method": "POST",
        "headers": {"X-CSRF-Token": "{{csrf}}"}
      },
      "expect": {"status": 200}
    }
  ]
}
```

Capture sources are `header`, `cookie`, `json` (dot-separated object keys and
array indices), and `regex` (first capture group, or the whole match). Exactly
one source is set. Substitution applies to `path`, `host`, header values,
`body`, and `raw`; an unknown variable fails the case. Captures run after the
step's assertions pass, and a missing or empty value fails the case.

`cookies: true` stores every `Set-Cookie` value after an HTTP step and merges
those cookies into later requests. `jwtauth-login-cookie-flow-001` exercises a
full login, refresh, protected request, and logout flow. Rotation cases prove
that a consumed refresh token and an access token used as a refresh token are
both rejected. The jar ignores Domain, Path, and Secure so a Secure CSRF
cookie works over loopback HTTP, and it is dropped after the case. Cookie jars
are HTTP-only; raw steps with a jar are rejected at load time.

## Raw transport

Set `"transport": "raw"` and put the complete request bytes in `"raw"`.
`{{authority}}` is replaced with the target host and port. Raw requests follow
the selected profile: plain `http` dials TCP, while `tls` and `mtls` perform a
TLS handshake using the manifest's CA and client certificate. Add
`"close": true` to the expectation to require that the server closed the TCP
connection.

```json
{
  "request": {
    "transport": "raw",
    "raw": "POST /tests/requestbodysize/limit64 HTTP/1.1\r\nHost: {{authority}}\r\nContent-Length: 65\r\nConnection: close\r\n\r\n"
  },
  "expect": {
    "status": 413,
    "close": true
  }
}
```

Raw cases cover conflicting, signed, comma-joined, empty, leading-zero, or
trailing-whitespace `Content-Length`, `Transfer-Encoding` plus
`Content-Length`, duplicated, obsolete, list-form, parameterized, or
mixed-case transfer codings, malformed, empty, tab-separated, or HTTP/0.9
request lines, lowercase method tokens, HTTP/2 prefaces and HTTP/2.0 version
lines, whitespace before header colons, empty header names, NUL bytes in
header values, absolute-form and asterisk-form targets, chunk extensions and
trailers, HTTP/1.0 Host rules, and declared-oversize bodies that never arrive.

## Not yet implemented

- CI wiring for the JUnit and SARIF reports in downstream projects.
