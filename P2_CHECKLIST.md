# zerohttp v2 P2 checklist

P2 scope is the remainder of `V2_PLAN.md` Appendix B after the P0 and P1
checklists. P2 is not deferred past v2.0.0.

`P2_CATALOG.md` lists the triaged candidates, grouped by audit report. The
triage assigns 287 of the 746 catalog entries to P0 or P1 and 17 to the v2
migration, leaving 442 candidates. Catalog entries are candidates, not
confirmed defects; every item below starts by verifying its candidates against
the current tree and reclassifying any that P0, P1, or the migration already
fixed.

## Triage notes (verified)

- `statusCapture`, `shouldLogRequest`, `jsonNotFoundHandler`, and `jsonMethodNotAllowedHandler` were defined in `router.go` and referenced only from tests. They are removed in #330.
- The `finalize` assertion in `server.go` and `hmacauth.Config.OptionalHeaders` are live. They are reclassified as not dead.
- `securityheaders.DefaultStrictTransportSecurity` was a mutable package global. It is a function returning a fresh copy in #330.
- `internal/rwutil` is shared by most middleware. The ETag overflow delegation tried in #330 is now done through `rwutil.ResponseBuffer`: ETag, digest, Server-Timing, timeout, and idempotency share it, and the request logger keeps only a capture-only tee.

## Track A: Audit remainder by report

- [x] **P2-1. Core server and routing remainder**
  - Findings: B.1 candidates in `P2_CATALOG.md`
  - Scope: verify and resolve every B.1 candidate, covering lifecycle entry point consistency, HTTP/3 setter behavior, route matching and introspection, handler and HEAD remainder, static files, router surface, and naming and documentation nits.
  - Depends on: none.
  - Done when: every B.1 candidate is fixed with a test where behavior changes, or reclassified with a recorded reason, and the B.1 section of the catalog has no unresolved entry.
  - Completed: the B.1 ledger section has 0 open and 0 partial entries; the remaining candidates are reclassified with recorded reasons.

- [x] **P2-2. Request and response data plane remainder**
  - Findings: B.2 candidates in `P2_CATALOG.md`
  - Scope: verify and resolve every B.2 candidate, covering binding strictness and typing, multipart file handling, rendering and Problem Details remainder, validation remainder, OpenAPI remainder, versioning remainder, pagination remainder, and storage and tracing remainder.
  - Depends on: P2-1.
  - Done when: every B.2 candidate is fixed or reclassified, with regression tests for every behavior change, and the B.2 section of the catalog has no unresolved entry.
  - Completed: the B.2 ledger section has 0 open and 0 partial entries; the remaining candidates are reclassified with recorded reasons.

- [x] **P2-3. Authentication and security remainder**
  - Findings: B.3 candidates in `P2_CATALOG.md`
  - Scope: verify and resolve every B.3 candidate, covering HMAC canonicalization remainder, JWT store and claims remainder, CORS remainder, path filter consistency, context key safety, error handler shape, challenge headers, and config mutation safety.
  - Depends on: none.
  - Done when: every B.3 candidate is fixed or reclassified, with security regression tests for every behavior change, and the B.3 section of the catalog has no unresolved entry.
  - Completed: the B.3 ledger section has 0 open and 0 partial entries; the remaining candidates are reclassified with recorded reasons.

- [x] **P2-4. Traffic and resilience middleware remainder**
  - Findings: B.4 candidates in `P2_CATALOG.md`
  - Scope: verify and resolve every B.4 candidate, covering body handling, cache, idempotency, circuit breaker, bulkhead, load shedding, rate limiting, timeout, compression, ETag, content negotiation, metrics, request logging, reverse proxy, recover, early hints, server timing, and setheader remainder.
  - Depends on: none.
  - Done when: every B.4 candidate is fixed or reclassified, with regression tests for every behavior change, and the B.4 section of the catalog has no unresolved entry.
  - Completed: the B.4 ledger section has 0 open and 0 partial entries; the remaining candidate is reclassified with a recorded reason.

- [x] **P2-5. Support packages and extensions remainder**
  - Findings: B.5 candidates in `P2_CATALOG.md`
  - Scope: verify and resolve every B.5 candidate, covering metrics, healthcheck, pprof, SSE, tracing, logging, zhtest, extensions, early hints, and smaller support package remainder.
  - Depends on: none.
  - Done when: every B.5 candidate is fixed or reclassified, with regression tests for every behavior change, and the B.5 section of the catalog has no unresolved entry.
  - Completed: the B.5 ledger section has 0 open and 0 partial entries; the remaining candidates are reclassified with recorded reasons.

- [x] **P2-6. Contrib, config, and module topology remainder**
  - Findings: B.6 candidates in `P2_CATALOG.md`
  - Scope: verify and resolve every B.6 candidate, covering config loader remainder, Redis store remainder, SSE Redis remainder, JWX remainder, compression adapters, OTel adapter, extension adapters, CI and release remainder, docs, tags, and workspaces.
  - Depends on: none.
  - Done when: every B.6 candidate is fixed or reclassified, with tests for every behavior change, and the B.6 section of the catalog has no unresolved entry.
  - Completed: the B.6 ledger section has 0 open and 0 partial entries; the remaining candidates are reclassified with recorded reasons.

## Track B: §6.3 cross-cutting cleanups

- [x] **P2-7. Dead code and unused helpers**
  - Findings: `V2_PLAN.md` section 6.3, B.1 `DEAD` tags in `P2_CATALOG.md`
  - Scope: remove or use the `finalize` interface check, `statusCapture`, `shouldLogRequest`, `jsonNotFoundHandler`, `jsonMethodNotAllowedHandler`, `OptionalHeaders`, `ConfigWrapper.IsExcluded`, unreachable pprof proxy paths, and every other `DEAD`-tagged candidate.
  - Depends on: none.
  - Done when: the listed symbols and all `DEAD` candidates are removed or used, and lint no longer reports unused code.
  - Completed in: #330

- [x] **P2-8. Single bounded response recorder**
  - Findings: `V2_PLAN.md` section 6.3, buffering candidates in B.4 and B.5
  - Scope: consolidate the duplicated buffering in ETag, digest, Server-Timing, request logger, timeout, and idempotency onto the shared `internal/rwutil` recorder, with explicit bounds for each use.
  - Depends on: none.
  - Done when: no middleware owns a second response recorder, every buffer has an explicit limit, and the existing flush and 1xx tests pass.
  - Completed: ETag, digest, Server-Timing, timeout, and idempotency embed `rwutil.ResponseBuffer`; timeout and ETag keep only middleware-specific scheduling and validator state. Request logger is documented and tested as a capture-only prefix tee that never delays the response. Every use sets `MaxBufferSize`/`MaxBodySize`; flush, hijack, 1xx, overflow, and HEAD tests pass under `-race`.

- [x] **P2-9. Mutable global defaults**
  - Findings: `V2_PLAN.md` section 6.3, config candidates in B.1 and B.4
  - Scope: replace every remaining mutable default global, including `securityheaders.DefaultStrictTransportSecurity`, with a function that returns a fresh copy, and verify constructors snapshot their inputs.
  - Depends on: none.
  - Done when: no exported `var Default*` remains, mutating a returned config cannot affect a live server, and the existing default-copy race tests pass.
  - Completed in: #330

- [x] **P2-10. Naming and interface segregation**
  - Findings: `V2_PLAN.md` section 6.3
  - Scope: resolve `Files` versus `FilesDir`, `Static` versus `StaticDir`, `StartTLS` versus `ListenAndServeTLS`, `HTTP3AltSvcConfig`, `Route.Middleware` as a count, and related naming and interface candidates, recording a decision for every item.
  - Depends on: P2-1.
  - Done when: every naming candidate is renamed, kept with a documented rationale, or marked as a deliberate v1 compatibility alias.
  - Completed in: #369
  - Decisions: `FilesFS`/`StaticFS` rename; `AltSvcConfig` rename; `Route.MiddlewareCount` rename; `TRACE` and `Handle` added; `StartTLS`/`StartAutoTLS` stay removed; `Config.Binder`/`Config.Renderer` and the structured pipeline are not added; route-prefix groups stay a versioning feature; the remaining RECLASSIFIED rows in B.1 to B.5 record the kept APIs and their rationale.

- [x] **P2-11. Performance**
  - Findings: `V2_PLAN.md` section 6.3, `PERF` tags in `P2_CATALOG.md`
  - Scope: remove the static double stat, per-request whole `Config` copies, `OriginalPath` reparsing of `RequestURI`, request logger body copying, metrics label cardinality growth, and every other `PERF` candidate.
  - Depends on: none.
  - Done when: each `PERF` candidate has a before and after measurement, and allocation gates cover the context-bound data plane and route introspection.
  - Completed: `P2_PERF.md` records before and after evidence for every `PERF` candidate, `perf_gate_test.go` gates allocations for the data plane and route introspection, and `perf_bench_test.go` adds the missing microbenchmarks. `configHolder.get` now returns `*Config` instead of copying the whole configuration.

- [x] **P2-12. Documentation correctness**
  - Findings: `V2_PLAN.md` section 6.3, `DOCS` tags in `P2_CATALOG.md`
  - Scope: rewrite configuration claims, compile every example snippet, correct field names, middleware behavior, security defaults, and the documentation drift recorded in reports A to F.
  - Depends on: P2-1 to P2-6.
  - Done when: every `DOCS` candidate is fixed, the docs site builds, and a CI job compiles the documentation snippets.
  - Completed in: zerohttp-dev/docs #2, #3, #4 and zerohttp-dev/zerohttp #370. The docs site moved to its own repository, includes the recovered contrib and config pages, builds in CI, and checks both the Go snippets and the generated configuration reference against the core checkout.

- [x] **P2-13. Test gaps**
  - Findings: `V2_PLAN.md` section 6.3, `TEST` tags in `P2_CATALOG.md`
  - Scope: add the missing tests for metrics concurrency, SSE failure paths, pprof bypass, reverse proxy health checks, cache invalidation, conditional requests, body-size interactions, tracing propagation, cross-schema storage adapters, and every other `TEST` candidate.
  - Depends on: none.
  - Done when: every `TEST` candidate has a regression or conformance test, and the race suite covers the new tests.
  - Completed: the ledger records every `TEST` candidate as fixed or reclassified; each named test is present and passes under `-race` in core, config, and the contrib Redis and extension modules. `P2_VERIFICATION.md` lists the covering tests for all nine underspecified areas and for each candidate.

## Track C: §7 quality-plan gates

- [x] **P2-14. V2_PLAN §7 quality gates**
  - Findings: `V2_PLAN.md` section 7 items 5, 6, 8, 9, 10, 11, 12, and 13
  - Scope: add the `go mod tidy -diff` module check, the core module-graph test, the stricter lint set (`bodyclose`, `gosec`, `errorlint`, `copyloopvar`, `unparam`), the apidiff CI check, benchmark allocation gates, the consumer migration test, and a clean security review; run govulncheck on every module with dependencies.
  - Depends on: P2-6.
  - Done when: every gate runs in CI or is recorded as an upstream release gate with an owner, and the full module matrix passes with `GOWORK=off` once v2.0.0 is published.
  - Completed: core and config CI run `go mod tidy -diff`; `module_graph_test.go` guards the zero-dependency core; core, config, and contrib run the stricter lint set and pass; govulncheck covers core, examples, benchmarks, config, and every contrib module; benchmarks were re-run, the README was refreshed, and `Router.ServeHTTP` has an allocation gate. `P2_VERIFICATION.md` records the apidiff, public-proxy consumer, external security review, contrib tidy, and `GOWORK=off` matrix gates with the maintainer as owner.

## P2 completion gate

- [x] Every checklist item above is checked.
- [x] `P2_CATALOG.md` has no unresolved candidate; `P2_VERIFICATION.md` records 410 fixed and 32 reclassified candidates across B.1 to B.6, with 0 open and 0 partial.
- [x] Every §6.3 representative item maps to a checklist item: docs drift P2-12, dead code P2-7, unused parameters and data-plane remainder P2-1, P2-2, P2-4, and P2-14, buffering P2-8, mutable defaults P2-9, underspecified tests P2-13, naming P2-10, and performance P2-11.
- [x] `go test -race`, `go vet`, and govulncheck pass for every affected module: core, examples, benchmarks, config, and every contrib module pass in CI.
- [x] No P2 item is deferred past v2.0.0 without a recorded decision; the remaining release-time gates are recorded under P2-14 with the maintainer as owner.
