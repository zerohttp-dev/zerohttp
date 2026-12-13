# P2 verification ledger

Candidate-level verification of `P2_CATALOG.md` against the current tree.

## B.1 (55 candidates)

Counts: 52 fixed, 3 reclassified, 0 open.

| ID | Status | Evidence |
|---|---|---|
| C-09 | FIXED | TLS docs now match behavior: configs zerohttp creates start at TLS 1.3 with h2 and http/1.1 ALPN through newDefaultTLSConfig, and a supplied TLS.Server keeps its values. Tests assert the created NextProtos. |
| C-13 | FIXED | The AutocertManager comment is above its field and ExtensionsConfig is declared on its own line. |
| C-15 | FIXED | SetValidator was removed in v2; validation is configured through Config.Validator. |
| S-09 | FIXED | StartAutoTLS was removed; Start is the only high-level lifecycle entry point. |
| S-12 | FIXED | StartTLS and StartHTTP3 were removed; the single-protocol helpers are documented as manual lifecycle only. |
| S-13 | FIXED | The single-protocol helpers do not start HTTP/3 or WebTransport; only Start does. |
| S-14 | FIXED | Start runs pre-startup and startup hooks before determining listeners. |
| S-15 | FIXED | The Start doc states that a Server can be started only once. |
| S-16 | FIXED | Shutdown uses sync.Once and shutdownDone, so repeated calls return the same result. |
| H-02 | FIXED | SetHTTP3Server was removed; extensions are fixed at construction. |
| H-03 | FIXED | hasTLSCertificateSource counts Extensions.AutocertManager as a certificate source. |
| H-04 | FIXED | Start refreshes the Alt-Svc header from the bound TLS listener, and the HTTPS redirect prefers the listener address over the configured one. TestServer_AltSvcUsesBoundTLSPort and TestServer_CreateHTTPSRedirectHandler_UsesBoundListenerPort cover ephemeral ports. |
| H-05 | FIXED | altSvcHeader is an atomic.Pointer[string]; withAltSvc no longer takes the server lock per HTTPS response. |
| H-06 | FIXED | The http3 and http3_autocert examples no longer add Alt-Svc manually. The webtransport example keeps its documented manual header because no HTTP3Server is configured there. |
| R-05 | FIXED | resolvePath collects methods from every matching pattern; TestRouter_MethodAllowDeterministic covers it. |
| R-09 | FIXED | `Handle(method, path, h, mw...)` and `TRACE` are in the `RouteRegisterer` interface. Registration stays panic-on-invalid, matching the framework's construction-time validation; a second error-returning API is not added. |
| R-10 | RECLASSIFIED | P2-11 performance: resolvePath runs only for unmatched and OPTIONS requests; measured with the other PERF candidates. |
| R-11 | FIXED | RouteMiddleware checks registration before returning the default chain and returns nil for an unknown route. TestRouter_RouteMiddleware_UnregisteredWithDefaults covers defaults plus an unknown route. |
| R-12 | FIXED | route_match.go translates ServeMux patterns back to the registered API patterns. TestRouter_IntrospectionPatternConsistency verifies Routes and RoutePattern agree for root, parameters, wildcards, and implicit HEAD. |
| R-13 | FIXED | CORS preflight runs the route group chain with a discarding writer; auto OPTIONS returns 204. |
| R-14 | FIXED | Routes includes an implicit HEAD entry marked Route.Implicit for each GET route, and RouteHandler/RouteMiddleware resolve HEAD to GET. OpenAPI skips implicit HEAD so the GET operation is not duplicated. TestRouter_Routes, TestRouter_ImplicitHEADIntrospection, and TestCollect cover it, including an explicit HEAD override. |
| E-01 | FIXED | The HEAD buffer is gone, so a panic reaches recover before the response commits. |
| E-02 | FIXED | HEAD no longer buffers the full body; net/http discards body writes. |
| E-03 | FIXED | HEAD runs the same body-aware middleware path as GET. |
| E-04 | FIXED | The HandlerFunc-only HEAD path was removed with headResponseWriter. |
| E-05 | FIXED | handleHandlerError checks Committed() and logs instead of writing a second response. |
| E-06 | FIXED | Handler errors use log.FromContext instead of a process-global logger. |
| E-07 | FIXED | headResponseWriter was removed. |
| E-08 | FIXED | HandlerFunc.ServeHTTP now states that returned errors are rendered and panics propagate to the recover middleware or net/http. |
| E-09 | FIXED | Config.ErrorHandler provides a configurable error renderer. |
| F-05 | FIXED | static.go:421 uses path.Clean and no longer rejects legitimate ".." substrings. |
| F-08 | FIXED | StaticCacheControl docs now say the function runs before ServeContent and therefore also for 304 and 416 responses. |
| F-09 | FIXED | The static handler has no captured logger; it uses the request context. |
| A-07 | FIXED | `Handle` and `TRACE` are added (R-09). Route-prefix groups are not added: `Group` is a middleware scope, and the versioning group already provides prefixed registration. |
| A-08 | FIXED | `FilesFS`/`FilesDir` and `StaticFS`/`StaticDir` are symmetric, `AltSvcConfig` drops the redundant prefix, `Route.MiddlewareCount` says it is a count, and `StartTLS`/`StartAutoTLS` no longer exist. |
| A-09 | FIXED | RoutePattern now takes *http.Request and reports the matched pattern. |
| A-10 | FIXED | `Route.Middleware` is renamed to `Route.MiddlewareCount`, so the field says it is a count. `RouteMiddleware(method, pattern)` returns the chain without allocating it for every route snapshot. |
| N-01 | FIXED | The global logger was removed in LOG1; servers own their logger. |
| N-02 | FIXED | Router state is guarded by routesMu/chainMu and the logger setters were removed. |
| N-03 | FIXED | Extension configuration is read-only after construction. |
| N-04 | FIXED | Route registration and catch-all resolution share locks. |
| N-05 | FIXED | Server.ServeHTTP calls s.Handler().ServeHTTP, the same handler Start runs. |
| I-01 | FIXED | The PathMatches example now uses paths the wildcard actually matches. |
| I-02 | FIXED | All 34 ValidatePathConfig call sites pass the package name, so the panic prefix is consistent with the other package panics. |
| I-03 | FIXED | OriginalPath takes a fast path for origin-form targets without escapes, avoiding url.ParseRequestURI per call; BenchmarkOriginalPathRequestURI and the encoded/unparseable tests cover it. |
| I-04 | FIXED | rwutil Flush records the implicit 200 and marks the header written before flushing; requestlogger Flush now goes through it. Tests cover the status and the no-Flusher case. |
| D-01 | RECLASSIFIED | The finalize method exists on defaultRouter and Server and is called by New; the assertion is live. |
| D-02 | FIXED | Removed in #330. |
| D-03 | FIXED | Removed in #330. |
| D-04 | FIXED | Removed in #330. |
| D-05 | FIXED | Removed in #330. |
| D-06 | FIXED | Removed in #330. |
| D-07 | FIXED | mergeConfig no longer contains a Metrics.ServerAddr special case. |
| D-08 | RECLASSIFIED | patternSpecificity only picks a deterministic label among patterns ServeMux already matched; it does not decide dispatch, so it is not a second matcher. Kept with the explanatory comment. |
| D-09 | FIXED | StartTLS, StartHTTP3, and StartAutoTLS were removed. |

## B.2 (33 candidates)

Counts: 25 fixed, 8 reclassified, 0 open.

| ID | Status | Evidence |
|---|---|---|
| B-07 | RECLASSIFIED | encoding/json reports only the leaf name in its unknown-field error, so a full path needs a custom decoder that reimplements field lookup. The leaf name is the best available without duplicating B-14's semantics; callers can use a custom decoder when a path is required. |
| B-08 | FIXED | `WithUnknownFields` selects reject or ignore per binding call; `UnknownFieldsReject` and `UnknownFieldsIgnore` are public. |
| B-09 | RECLASSIFIED | P2-10 decision: JSON already accepts any destination because it decodes directly. The tag-based form, query, path, and multipart binders are struct-oriented by design, so the type support stays narrow. |
| B-10 | FIXED | `parseTag` strips tag options, and `collectCandidates` now honors `-` before the value `FileHeader` check, so a field can be excluded from every string-binding namespace. The remaining early error is intentional: a value `FileHeader` can never be bound. TestGetTypeInfo_ExcludedFileHeaderValueIsIgnored covers it. |
| B-14 | FIXED | `collectCandidates` implements encoding/json's breadth-first flattening, unexported-embed traversal, tag naming, and dominance rules; registry tests cover embedded conflicts. |
| B-16 | RECLASSIFIED | P2-10 decision: `FileHeader` and `ErrFileClosed` keep the file implementation in `internal/bind` and are the deliberate public spelling. Removing the aliases would move the file type out of internal. |
| B-18 | FIXED | `DefaultMultipartMaxMemory` is now a constant, so no package-level assignment can change upload behavior process-wide; per-call limits use `WithMaxMemory`. |
| B-19 | FIXED | The binding guide documents that the binder reads r.Body without its own limit, that the built-in request body size middleware enforces the configured limit, and that custom setups must wrap the body with `http.MaxBytesReader`. |
| V-01 | FIXED | The `B`, `R`, and `V` aliases were removed in the v2 migration. `Bind`, `Render`, and `Validate` are the only package-level defaults, and `RenderAndValidate` and `ValidatorForRequest` read them live. |
| V-03 | RECLASSIFIED | P2-10 decision: `Config.Binder` and `Config.Renderer` are not added. The package-level `Bind`/`Render` defaults plus the per-server `Config` fields are the v2 model; another per-server binding layer would duplicate it. |
| V-12 | FIXED | Both built-in 422 paths now render the `[]ValidationError` shape used by `NewValidationProblemDetail`, with fields sorted for determinism. The docs now show `detail` instead of the undocumented `message` key. Tests decode the array shape. |
| V-13 | RECLASSIFIED | P2-10 decision: `Config.ErrorHandler` receives every error returned by a HandlerFunc, including validation and 415 errors. The remaining hardcoded responses are the default renderer, which is the intended fallback. |
| VA-08 | FIXED | Map `each` now dereferences pointer values the same way slice `each` does, with nil pointers skipped. TestEachValidator/each_with_map_of_pointer_structs covers it. |
| O-01 | FIXED | A manually registered `ProblemDetail` marks the bare name contested; generated user types receive package-qualified or hashed names, so the success schema is not overwritten. |
| O-04 | FIXED | The typed handler binds query parameters with `WithTaggedOnly`, so untagged body fields are no longer settable through the query string and the spec matches runtime. `RequestBody.Required` is now true only when a body field has the required rule, so optional bodies are advertised as optional. TestHandler_QueryBindingRequiresExplicitTags and TestCollect cover both. |
| O-07 | RECLASSIFIED | P2-10 decision: `HandlerFunc` passes `*Req` and callers use it directly. Pointer request types are not supported by the binder; the request type is a struct by design. |
| O-10 | FIXED | The hexcolor schema pattern now accepts `#RGBA` and `#RRGGBBAA` as the validator does. TestApplyValidation_HexColorAcceptsAlpha covers it. |
| O-11 | FIXED | `applyValidation` documents that rules apply in tag order, later rules overwrite the same keyword, `each` redirects subsequent rules, and unmapped rules are ignored. TestApplyValidation_LaterRuleWins covers precedence. |
| O-13 | FIXED | `problemDetailSchema` now includes the `errors` array with detail, pointer, and field members, plus additional properties for RFC 9457 extensions. TestCollect asserts the component shape. |
| VR-01 | FIXED | The versioning middleware copies `*url.URL` before rewriting Path and RawPath in both rewrite paths. TestMiddleware_DoesNotMutateSharedURL verifies the caller's URL is unchanged. |
| VR-02 | FIXED | `negotiate.Parse` retains `q=0`, `negotiate.Quality` honors specificity, and the mediatype middleware refuses q=0 representations and returns 406. |
| VR-07 | FIXED | The package docs now state that path negotiation rewrites before routing, that `OriginalPath` preserves the public path, and that `Static` serves at the root rather than under a version prefix. |
| P-04 | FIXED | `BuildLinkHeader` returns an empty string for a nil URL or `totalPages < 1`, clamps page and per-page, and documents those cases. |
| S-01 | FIXED | `Locker.Lock` returns an opaque `LockToken`; `Unlock` requires the token and returns `ErrLockNotHeld` for stale leases. |
| H-01 | FIXED | `openapi/collect.go` and `openapi/validate.go` now use `httpx.MIMEApplicationJSON` and `httpx.MIMEApplicationProblemJSON` instead of hardcoded media types. |
| H-02 | FIXED | The presigned URL parameter names moved to `hmacauth` as `QueryAlgorithm`, `QueryCredential`, `QuerySignedHeaders`, and `QuerySignature`; the `httpx` constants were removed and MIGRATION.md records the rename. |
| R-01 | FIXED | `routeMatcher` registers real `http.ServeMux` patterns and resolves via `ServeMux.Handler`, so `RoutePattern` no longer reimplements matching. |
| T-01 | FIXED | `NewTemplateManager` accepts multiple patterns and returns `(TemplateRenderer, error)` instead of panicking. Tests cover multiple patterns and a parse error. |
| T-02 | FIXED | `Render.Template` executes into a buffer before setting Content-Type and WriteHeader, so an execution error leaves the response uncommitted. TestRenderer_Template covers a template that fails after partial output. |
| X-01 | RECLASSIFIED | P2-10 decision: the conversion has one implementation, and its acronym splitting is deliberate and documented, with explicit tags as the override. The behavior stays. |
| X-02 | RECLASSIFIED | P2-10 decision: a structured request/response pipeline object is not added. The handler signature, per-server `Config`, and package-level defaults already form the pipeline; wrapping it in another object would duplicate the API. |
| X-03 | FIXED | The error guide documents the leakage policy: fixed 500 detail, no submitted values in 422, syntax-only binding details, truncated media types, and ProblemDetail/ErrorHandler bodies rendered as supplied. |
| X-04 | FIXED | The default test workflow runs `gotestsum -f testname -- ./... -race -count=1 ... -shuffle=on`. |

## B.3 (99 candidates)

Counts: 87 fixed, 12 reclassified, 0 open.

| ID | Status | Evidence |
|---|---|---|
| CC-3 | FIXED | The v2 config package has no `Merge`; registration and explicit defaults replace it. |
| CC-4 | FIXED | Defaults are functions and constructors clone pointers and slices; the core and config packages follow the same rule. |
| CC-5 | FIXED | `apikeyauth` and `jwtauth` now place the identity, claims, and token in the request context before calling `OnSuccess`; `TestAPIKeyAuth_OnSuccess` and `TestJWTAuth_OnSuccess` verify the context inside the callback. |
| CC-6 | RECLASSIFIED | `basicauth` now sets the challenge with `Set`, and `jwtauth` already emits RFC 6750 Bearer challenges. `hmacauth` and `apikeyauth` have no registered challenge scheme, so omitting `WWW-Authenticate` is correct, and CSRF is not an authentication scheme. |
| CC-7 | RECLASSIFIED | P2-10 decision: the two shapes follow their host APIs. Auth and CSRF expose the failure through `GetError`, so their handler is a plain `http.HandlerFunc`; `reverseproxy.ErrorHandler` is passed to `httputil.ReverseProxy`, whose signature requires the error argument. Unifying needs adapters without removing either shape. |
| CC-8 | RECLASSIFIED | P2-10 decision: `ExcludedFunc` is offered where a per-request predicate adds value. Auth and CSRF already have static path filters and method exclusion; adding the predicate everywhere would expand the config surface without a demonstrated use case. |
| CC-9 | FIXED | Constructors clone slices and pointers and treat the caller config as read-only. |
| CC-10 | FIXED | `requestid.Key` and `securityheaders.Key` are comparable named types; both config fields and the `Get` helpers use them, so non-comparable keys are a compile error. |
| CC-11 | FIXED | `jwtauth.New` panics when neither `Validator` nor `Store` is set, matching `hmacauth`, `apikeyauth`, and `csrf`; `TestJWTAuth_NewRequiresValidator` covers it. |
| CC-12 | FIXED | Token handler bodies are bounded to 64 KiB, and `hmacauth` bounds pre-auth reads with `MaxBodySize` and returns 413 on overflow. |
| CC-13 | FIXED | `handleJWTError` and `handleHMACError` store a copy of the `AuthError` in the context, so a custom handler cannot mutate package-level values; `TestJWTAuth_ErrorValueIsCopied` and `TestHMACAuth_ErrorValueIsCopied` cover it. |
| CC-14 | FIXED | No `Logger` field remains in `recover`, `requestlogger`, or `timeout`; all three log through `log.FromContext`. |
| CC-15 | FIXED | No source, doc, or module file still uses the old `github.com/alexferl/zerohttp` path; only historical checklist links keep it. |
| A-1 | FIXED | API key secrets are stored as keyed SHA-256 hashes, not in plaintext. |
| A-2 | FIXED | `apikeyauth` places the identity in the request context before `OnSuccess`; `TestAPIKeyAuth_OnSuccess` verifies `GetIdentity` inside the callback. |
| A-3 | RECLASSIFIED | `ErrorHandler` is the failure hook. API keys have no registered `WWW-Authenticate` scheme, so a configurable challenge header would emit a non-standard scheme; applications that need one can set it in `ErrorHandler`. |
| A-4 | RECLASSIFIED | The clone is deliberate isolation: compiled keys share one `Identity` across requests, so a handler or callback that mutates `Scopes` would otherwise corrupt later requests. Empty scopes clone without allocating; `TestAPIKeyAuth_IdentityScopesAreIsolated` covers the isolation. |
| B-1 | FIXED | `basicauth` adds `IdentityContextKey`/`GetIdentity`, `ErrorContextKey`/`GetError`, `OnSuccess`, and `ErrorHandler`; `TestBasicAuth_OnSuccessSeesIdentity` and `TestBasicAuth_ErrorHandler` cover them. |
| B-2 | FIXED | The `Config` comments and the basic auth guide state the TLS requirement, plaintext `Credentials` storage, and `Validator` precedence over `Credentials`. |
| B-3 | FIXED | `basicAuthFailed` uses `Header().Set`; `TestBasicAuth_ChallengeReplacesExistingValue` covers it. |
| J-4 | FIXED | `normalizeClaims` deep-copies validator claims; `IsRevoked` and `OnSuccess` each receive another `deepCopyMap`, and the context holds the private copy. |
| J-5 | FIXED | `Claims.Expiration()` calls the same `expirationFromClaims` parser used for revocation. |
| J-7 | FIXED | `RefreshTokenHandler` sets `Cache-Control: no-store` and `Pragma: no-cache` on both JSON and cookie-only responses; `TestTokenHandlersRespectCookieMaxAgeAndNoStore` covers it. |
| J-8 | FIXED | `handleJWTError` sets an RFC 6750 `WWW-Authenticate` challenge, and a missing required claim now returns 401; `TestJWTAuth_RequiredClaims` and `TestJWTAuthSetsChallengeForMissingToken` cover it. |
| J-9 | FIXED | `GenerateTokenPair` issues access and refresh tokens with a shared jti and `RefreshTokenHandler` uses it; `TestGenerateTokenPairSharesJTI` covers it, and the single-token helpers document the separate-jti behavior. |
| J-10 | FIXED | The cookie helpers call `CookieConfig.withDefaults`, so a zero SameSite becomes Strict and the Secure and HttpOnly defaults apply; `TestCookieHelpersApplyDefaults` covers it. |
| J-11 | FIXED | `RefreshTokenHandler` sets cookies through `SetCookie` and `SetRefreshCookie`, which honor `Cookie.MaxAge`; `TestTokenHandlersRespectCookieMaxAgeAndNoStore` covers it. |
| J-12 | FIXED | `Store` is the composition of `Validator`, `Generator`, and `Revoker`; `Close` is removed. |
| J-13 | FIXED | `ConsumingStoreAdapter.Close` closes both the embedded store and the revocation store. |
| J-14 | FIXED | Cookie-sourced logout and refresh requests are rejected when `Sec-Fetch-Site` is cross-site or the Origin host differs from the request host; `TestLogoutTokenHandlerRejectsCrossSiteCookieRequest`, `TestLogoutTokenHandlerRejectsCrossSiteOrigin`, and `TestRefreshTokenHandlerRejectsCrossSiteCookieRequest` cover it. |
| J-15 | FIXED | Token bodies are bounded to 64 KiB, 405 responses set `Allow: POST`, and token handler errors route through `Config.ErrorHandler`; the token handler security tests cover each path. |
| J-16 | FIXED | `HS256Config.Secret` is removed; MIGRATION.md records the removal. No other helper API issue is enumerated in the catalog. |
| H-2 | FIXED | `validateOptionalHeaders` rejects a request that carries a configured `OptionalHeaders` entry without signing it. The signer signs content-type by default, and `TestHMACAuth_UnsignedOptionalHeaderRejected` covers present/signed, present/unsigned, absent, disabled, and custom headers. |
| H-4 | FIXED | `GenerateSignature` and presigning go through `sign`, which uses `buildSignedHeadersList` and honors `SetHeadersToSign`. |
| H-6 | FIXED | `New` and `NewSignerWithAlgorithm` reject unsupported algorithms with a panic; `TestHMACAuth_RejectsUnsupportedAlgorithm` and `TestHMACSigner_RejectsUnsupportedAlgorithm` cover it. |
| H-7 | FIXED | The `CredentialStore` contract is documented, short secrets are filtered per algorithm, and the signer panics on short keys. |
| H-9 | RECLASSIFIED | The signature covers the body hash, so the body must be read and buffered before authentication; the handler cannot start earlier. `MaxBodySize` bounds per-request memory, `computeBodyHash` preallocates when `Content-Length` is known, and the config documents the tradeoff. |
| H-10 | FIXED | After presigned validation the middleware removes the four HMAC parameters from `r.URL.RawQuery`; `TestHMACAuth_PresignedURL_RemovesSignatureParams` covers it. |
| H-11 | FIXED | The signer bounds body reads with `SetMaxBodySize`, propagates read and size errors, and restores the body with `bytes.NewReader`; `TestHMACSigner_BodyHashReadError` and `TestHMACSigner_BodyHashSizeLimit` cover it. |
| H-12 | RECLASSIFIED | Stateless HMAC has no server-side request state, so the timestamp window is the only replay bound. Rejecting replays needs a shared nonce store, which is an application-level storage concern; `MaxSkew` documents the window and the nonce-store option. |
| H-13 | RECLASSIFIED | The catalog does not enumerate specific hmacauth coverage gaps. The auth batch added `TestHMACAuth_UnsignedOptionalHeaderRejected` and `TestHMACAuth_ErrorValueIsCopied`, and the H-2 and H-9 changes have direct coverage. |
| C-1 | RECLASSIFIED | P2-10 decision: the built-in double-submit pattern binds the token to the browser cookie by design. Session binding requires an application session abstraction; `TokenValidator` supports custom token schemes, and the guide documents the cookie-bound model. |
| C-2 | FIXED | `extractToken` uses `PostForm` for the form source, so a token in the URL query string no longer satisfies a form lookup; `TestCSRF_FormLookupIgnoresQuery` covers both the query rejection and body acceptance. |
| C-3 | FIXED | `New` panics when `HMACKey` is shorter than 32 bytes; `TestCSRF_ShortHMACKeyPanics` covers it. |
| C-4 | FIXED | `MaxFormSize` (default 1 MiB) wraps the body in `http.MaxBytesReader` before form parsing; `TestCSRF_FormLookupBoundsBody` verifies the read stops at the limit, and `TestCSRF_NegativeMaxFormSizePanics` covers config validation. |
| C-5 | FIXED | `TokenValidator` pairs with `TokenGenerator` for custom token formats; the default validator keeps the built-in HMAC format. `TestCSRF_CustomTokenGeneratorAndValidator` covers a custom format end to end. |
| C-6 | FIXED | Validated mutations reuse the cookie token instead of rotating it; `TestCSRF_TokenReusedOnMutation` and `TestCSRF_ValidMutationDoesNotGenerateToken` cover concurrent-tab safety. |
| C-7 | RECLASSIFIED | The catalog does not enumerate additional hardening items beyond C-1 through C-6 and C-8; those concrete findings are resolved in this batch. |
| C-8 | RECLASSIFIED | This batch adds regression tests for query fallback, short keys, form bounds, custom token formats, and token reuse, covering the changed CSRF behavior. No specific gap remains enumerated in the catalog. |
| M-1 | FIXED | `verifyCRLIssuer` checks the CRL issuer name and signature against `CRLIssuers` at load and after every reload; `New` panics when a CRL has no issuer unless `AllowUnverifiedCRL` is set. `TestMTLS_CRLIssuerRequired`, `TestMTLS_CRLSignatureVerified`, and `TestMTLS_AllowUnverifiedCRLAcceptsUnsigned` cover it. |
| M-2 | FIXED | Requests read an immutable `crlState` through `atomic.Pointer`, reload I/O runs under a separate `TryLock` reload mutex, and concurrent reloads are skipped instead of blocking. `TestMTLS_CRLConcurrentChecks` runs under the race detector. |
| M-3 | FIXED | Reload detection compares a SHA-256 of the file contents instead of modtime and size; `TestMTLS_CRLFileSameSizeRewriteReloads` rewrites a same-size CRL with the original modtime and verifies the new revocation is picked up. |
| M-4 | FIXED | `peerCertificate` checks the validity period for every certificate and, when `AllowUnverified` is set, requires client-auth key usage. `TestMTLS_AllowUnverifiedRejectsExpiredCertificate` and `TestMTLS_AllowUnverifiedRejectsWrongKeyUsage` cover it. |
| M-5 | FIXED | `Config.ErrorHandler`, `GetError`, and the `ErrCertificateRequired`, `ErrCertificateInvalid`, `ErrCertificateUsage`, `ErrCRLExpired`, and `ErrCertificateRevoked` sentinels aligns mTLS with the other security middleware; `TestMTLS_ErrorHandler` and `TestMTLS_GetErrorWithoutMiddleware` cover it. |
| M-6 | FIXED | The batch adds dedicated tests for CRL issuer verification, unsigned CRLs, same-size reloads, concurrent checks, unverified-certificate validity and usage checks, and the error handler. |
| S-1 | FIXED | The v2 payload includes the scheme; `BindScheme` (default true) and `TrustForwardedProto` control verification. `TestVerifySchemeBinding`, `TestMiddlewareSchemeBinding`, and `TestMiddlewareTrustForwardedProto` cover Sign/Verify, request handling, and the forwarded-proto path. |
| S-2 | FIXED | `withDefaults` clones `Secret` and every `Secrets` value with `slices.Clone`. |
| S-3 | RECLASSIFIED | P2-10 decision: `New(cfg)` returns middleware in the package pattern, and `NewSigner` is the generation half because signing happens outside a request. `Sign` and `Verify` take a URL, method, and time deliberately. |
| S-4 | FIXED | `stripSignatureParams` removes only the signature parameters from `RawQuery` and preserves the order and encoding of the rest; `TestMiddlewarePreservesRawQuery` covers `%20` and parameter order. |
| S-5 | FIXED | New tests cover scheme binding, forwarded-proto trust, and raw-query preservation. |
| D-1 | FIXED | `digestWriter.Hijack` sets `aborted` and records the hijack, so the middleware does not finalize or commit after the connection is taken over. `TestDigestWriter_HijackSetsAborted` and `TestDigest_HijackSkipsFinalize` cover it. |
| D-2 | FIXED | `Write` sets `aborted` before the buffer overflows, and `ResponseBuffer` commits the buffered prefix exactly once in pass-through mode; `TestDigest_BufferOverflow` covers it. |
| D-3 | FIXED | `mediaType` lowercases the parsed value and `normalizeMediaTypes` lowercases configured keys; `TestMediaType` and `TestDigest_SkipContentTypesCaseInsensitive` cover it. |
| D-4 | FIXED | New tests cover case-insensitive skip content types and hijacked connections. |
| O-4 | FIXED | `AllowedMethods` and `AllowedHeaders` accept `"*"`, echo the request values, and `TestCORS_WildcardMethods` / `TestCORS_WildcardHeaders` cover them. |
| O-5 | FIXED | Allowed and request origins are normalized (lowercase scheme and host, default ports dropped, trailing slash accepted), and invalid configured origins panic; `TestCORSOriginNormalization` and `TestCORSRejectsInvalidAllowedOrigin` cover it. |
| O-6 | FIXED | OPTIONS without `Origin` now passes to the next handler instead of returning 204; `TestCORSNoOriginOptionsAlwaysPassesThrough` and the preflight table cover it. |
| O-7 | FIXED | The CORS docs now describe origin normalization, the no-Origin OPTIONS behavior, and safe `AllowOriginFunc` host comparison instead of suffix matching. |
| O-8 | FIXED | Tests were added for origin normalization, invalid allowed origins, no-origin OPTIONS passthrough, and the updated preflight behavior. |
| SH-1 | FIXED | `isHTTPS` honors forwarded protocol headers only when `TrustForwardedProto` is enabled (default false). Tests cover ignored-by-default and trusted modes. |
| SH-2 | FIXED | `StrictTransportSecurity.ExcludeSubdomains` is replaced by opt-in `IncludeSubdomains`, so the zero value omits the directive. MIGRATION.md records the rename. |
| SH-3 | FIXED | The default CSP includes `base-uri 'none'`, `object-src 'none'`, `frame-src 'none'`, and `worker-src 'none'`. |
| SH-4 | FIXED | The nonce context key is the comparable `securityheaders.Key`; non-comparable keys are a compile error. |
| SH-5 | FIXED | The default `X-Frame-Options` is `DENY`, matching the default CSP `frame-ancestors 'none'`. |
| SH-6 | FIXED | The middleware docs list the full default header set, the X-Frame-Options/CSP interaction, and the HSTS trust and subdomain behavior. |
| SH-7 | FIXED | Tests cover forwarded-proto trust, subdomain opt-in, the new CSP default, and the typed nonce key. |
| HO-1 | FIXED | `StrictPort` is checked even when `AllowedHosts` is empty. TestHostValidation_StrictPortWithoutAllowedHosts covers it. |
| HO-2 | FIXED | `isValidHost` treats `"*"` as a wildcard. TestHostValidation_WildcardAllowedHost covers it. |
| HO-3 | FIXED | `parseHostHeader` rejects empty, non-numeric, and out-of-range ports and malformed host values instead of falling back to the raw Host. TestHostValidation_RejectsMalformedHost covers it. |
| HO-4 | FIXED | Allowed-host entries are validated at construction; empty, whitespace, scheme, and malformed port entries panic. TestHostValidation_InvalidAllowedHostPanics covers it. |
| HO-5 | FIXED | Tests cover StrictPort without allowed hosts, wildcard hosts, malformed Host values, and invalid configuration. |
| R-1 | FIXED | The trusted extractor walks `Forwarded` from right to left and returns the first non-trusted hop, matching the X-Forwarded-For logic. `DefaultIPExtractor` remains documented as safe only behind a trusted proxy. |
| R-2 | FIXED | The config documents that trusted proxies must overwrite `X-Real-IP` and `X-Forwarded`, and both chain-carrying headers are now walked from the trusted end. Tests cover rightmost-untrusted and all-trusted chains. |
| R-3 | FIXED | The docs now state that forwarding headers are honored only from trusted proxies and warn about `DefaultIPExtractor`/`XRealIPExtractor`; `New` defaults to `RemoteAddr`. |
| R-4 | FIXED | Tests cover the right-to-left `Forwarded` chain and the all-trusted fallback. |
| N-1 | FIXED | A response writer wrapper deletes the configured validator headers before the response commits, including on flush. TestNoCacheRemovesResponseValidators covers it. |
| N-2 | FIXED | The package doc lists the actual defaults, including X-Accel-Expires and the response validator removal. |
| N-3 | FIXED | `DefaultHeaders` returns a fresh map, `withDefaults` clones caller maps, and an empty non-nil map clears the default. |
| Q-1 | FIXED | Incoming request IDs are trimmed, limited to 128 visible-ASCII bytes, and replaced with a generated ID when invalid. TestRequestID_RejectsUnsafeClientValues covers it. |
| Q-2 | FIXED | `requestid.Key` is a comparable named type used by `Config.ContextKey` and `Get`, so arbitrary keys are a compile error. |
| Q-3 | FIXED | The Generator documentation now says 122 bits, matching UUIDv4 and GenerateRequestID. |
| Q-4 | FIXED | Tests cover unsafe client values and the typed key. |
| T-1 | FIXED | `tracer.New` reads `Config.TracerField`. |
| T-2 | FIXED | After routing, the span is renamed to `{method} {route pattern}` when the tracer supports `SetName`, or `{method} unmatched` for unmatched requests, removing raw-path cardinality. Tests cover both. |
| T-3 | FIXED | `ConfigWrapper.IsExcluded` was removed in #330. |
| T-4 | FIXED | `TrustIncomingTraceContext` controls whether an incoming traceparent is accepted; it defaults to true and can be disabled. TestTrace_TrustIncomingTraceContext covers it. |
| T-5 | FIXED | `scheme` honors `X-Forwarded-Proto` only when `TrustForwardedProto` is enabled (default false). TestScheme covers both modes. |
| T-6 | FIXED | The status attribute is set for an implicit 200 and ignores informational responses; tests cover both. |
| T-7 | FIXED | Tests cover span renaming, unmatched names, implicit and informational statuses, and both trust settings. |

## B.4 (72 candidates)

Counts: 71 fixed, 1 reclassified, 0 open.

| ID | Status | Evidence |
|---|---|---|
| C10 | FIXED | An invalid `max-age` sets `InvalidMaxAge`, and `FreshnessLifetime` returns zero unless a valid `s-maxage` takes precedence; tests cover both cases. |
| C11 | FIXED | Background refreshes are marked with `mwutil.WithBackgroundRefresh` and exposed via `cache.IsBackgroundRefresh`; ratelimit and requestlogger skip them, and the docs require cache placement after side-effecting middleware. |
| C12 | FIXED | `fetch`/`doRevalidate` store and return before the leader writes; the singleflight slot is released before `Finalize`, verified by a test that blocks the leader's client write while a waiter completes. |
| C13 | FIXED | HEAD misses call `storeBuffered` with `persist=false` to compute validators without storing the record; a bodyless HEAD omits the generated ETag. Covered by the new HEAD tests. |
| C14 | FIXED | `setCacheStatusMember` preserves members from other caches and replaces only this cache's member; `TestCache_CacheStatusPreservesOuterMembers` covers it. |
| C15 | RECLASSIFIED | The recorder already filters hop-by-hop, `Set-Cookie`, `Authorization`, and `Cache-Status` before storing. `Date` is intentionally retained because RFC 9111 uses it for age and freshness, and `writeRecord` sets a fresh `Age`. |
| C16 | FIXED | A negative `MaxBodySize` panics in `New`; zero keeps the 10 MB default; `TestNewNegativeMaxBodySizePanics` covers it. |
| C17 | FIXED | `cacheStatusWriter` now forwards `Hijack`, `Push`, and `ReadFrom`, with compile-time interface assertions and a forwarding test. |
| C18 | FIXED | With `CacheSetCookie` enabled, `directivesStorable` accepts the response and `writeRecord` replays every stored header, including `Set-Cookie`; the option's docs describe the risk. |
| C19 | FIXED | Store lifecycle ownership is documented and consistent: the middleware never closes a store, the creator owns Close, and internally created memory stores are no-ops. `storage.Closer` is the shared lifecycle contract. |
| C20 | FIXED | `Record.StoredAt` now documents that a zero value means the record predates stale-while-revalidate and is treated as fresh, making the custom-store contract explicit. |
| C21 | FIXED | The `RespectOrigin` config comment and docs now state that legacy mode ignores origin directives and does not consult `CachePrivate` or `CacheSetCookie`. |
| I3 | FIXED | The cache key now includes `r.Host` and `r.URL.RawQuery` in a length-prefixed SHA-256 digest; `TestIdempotencyCacheKeyIncludesHostAndQuery` and `TestIdempotencyKeyIncludesQueryAndHost` cover it. |
| I4 | FIXED | The cache key excludes the body; `Record.BodyHash` stores the SHA-256 fingerprint, mismatches return 422, and records without a fingerprint still replay. `TestIdempotency_BodyMismatchReturns422` and the legacy-record test cover both paths. |
| I6 | FIXED | `store.Set` and the deferred `store.Unlock` use `context.WithoutCancel(r.Context())`; `TestIdempotency_StoreOperationsUseDetachedContext` cancels the request during the handler and asserts both calls see a live context. |
| I7 | FIXED | The idempotency recorder buffers the response, persists the record, then commits the response. Oversized and flushed responses still stream and are not recorded, covered by the persistence ordering tests. |
| I8 | FIXED | The `LockMaxRetries` comment and docs now describe the exponential backoff budget (roughly 2.5 minutes at the defaults) instead of 3 seconds. |
| I9 | FIXED | The package docs and docs site document `X-Idempotency-Replay: true`, including that it is absent on the original response. |
| I10 | FIXED | The docs now state the fail-open policy for `Get`/`Lock` errors, the 409 after lock retries, and the log-only behavior of `Set` errors. |
| I11 | FIXED | The docs state that only final 2xx responses are recorded; errors, oversized responses, and panics are forwarded but not stored. |
| R6 | FIXED | `retryAfterSeconds` rounds up the remaining time and returns at least one second, so `Retry-After` is never zero. |
| R7 | FIXED | The standard style emits only the current draft's `RateLimit-Policy` and `RateLimit` fields; the pre--07 fields are no longer emitted, their constants are deprecated, and tests assert the old fields are absent. |
| R8 | FIXED | `entryTable` keeps an LRU list beside each map, so eviction is O(1) under the store lock; `NewMemoryStore` allocates only the map for the configured algorithm, covered by `TestNewMemoryStore_AllocatesOnlySelectedAlgorithm`. |
| R10 | FIXED | Rate-limit, cache, and idempotency stores share `storage.Closer`; adapter constructors return `(Store, error)`; cache and idempotency adapters are built on `storage.TypedStore`; the docs state the caller owns the lifecycle. |
| CB6 | FIXED | `evictClosedLocked` skips circuits that are open, half-open, or in use, and only evicts idle closed circuits from the FIFO queue. |
| B4 | FIXED | `MaxKeys`/`MaxEntries` are `*int` pointers with the same zero/negative semantics in bulkhead, loadshed, circuitbreaker, cache, ratelimit, and idempotency. |
| L7 | FIXED | All sibling packages document and implement `MaxKeys`/`MaxEntries` as 0 = unlimited and reject negative values at construction. |
| T7 | FIXED | The `ctx.Done` branch re-checks `done` and prefers a completed handler response over the timeout, closing the deadline race. |
| P8 | FIXED | Pooled encoders are returned via `cleanup` even for HEAD, `Close` only runs for the encoder that wrote, and HEAD never installs an encoder. |
| P10 | FIXED | `Compressor.SetEncoder` and `selectEncoder` synchronize on an `RWMutex`; tests cover setting an encoder after `Handler` creation and concurrent updates under `-race`. |
| P11 | FIXED | The package docs now say the core supports gzip and deflate and that Brotli, zstd, and others can be added through `SetEncoder`. |
| E6 | FIXED | A HEAD response with no body gets a weak metadata-derived ETag via `hashMetadata`, and GET/HEAD with a body get the content ETag. |
| E7 | FIXED | ETag hash instances come from `fnvHashPool`/`md5HashPool`; `BenchmarkETag_PooledVsNew` measures the difference. The dead `etagBufferPool` was removed in P2-8, and the response body buffer is owned by `rwutil.ResponseBuffer`. |
| E8 | FIXED | `DefaultConfig` uses `FNV`, and the package docs say "FNV-based ETags"; MD5 remains an explicit opt-in. |
| E9 | FIXED | `internal/conditional` is the single RFC 9110 evaluator used by `etag` and `cache`, with tests for weak and strong comparison, wildcard, and header precedence. |
| N3 | FIXED | `contentcharset.Config` now has `ExcludedPaths`/`IncludedPaths` using `mwutil`, with path-filtering and both-lists-panic tests; the package docs use the real `Charsets` field. |
| N4 | FIXED | The 415 response no longer sets `Accept-Post`; allowed charsets are exposed through the `allowedCharsets` problem extension, covered by `TestContentCharset_RejectionBody`. |
| N5 | FIXED | `contenttype` advertises all normalized `ContentTypes` entries through the `supportedTypes` problem extension; `Accept-Post` was removed for a consistent rejection format, covered by `TestContentType_RejectionListsAllTypes`. |
| N9 | FIXED | 406/415 responses no longer set `Accept`; supported ranges are in the `supportedTypes` problem extension, covered by the new mediatype tests. |
| PR1 | FIXED | `Applied` with no names returns an empty string; callers must name the preferences they applied, covered by `TestApplied_RequiresExplicitNames`. |
| PR2 | FIXED | Known preferences with malformed values are collected in `Preferences.Invalid` and never applied, covered by `TestParse_InvalidPreferences`. |
| RL9 | FIXED | `LogErrors` is a `*bool` defaulting to true, so a partial config no longer disables error logging. |
| RL10 | FIXED | `IncludedPaths` is documented as the body-logging allowlist, distinct from `ExcludedPaths`, which skips the request logger entirely. |
| RL13 | FIXED | `Logger` is optional and defaults to `slog.Default()`; path conflicts panic directly with a fixed message instead of via the logger. |
| RB1 | FIXED | `MaxBytesReader` now receives the original writer, since net/http's unexported `requestTooLarge` hook cannot be implemented by wrappers (golang/go#73754); `limitReadCloser` detects `*http.MaxBytesError` and records the rejection. |
| RB2 | FIXED | A declared `Content-Length` above `MaxBytes` is rejected with 413 before the body is read, sets `Connection: close`, and skips the handler; covered by `TestRequestBodySize_RejectsOversizedContentLength`. |
| RB3 | FIXED | `limitReadCloser` calls `markRejected` on the first `*http.MaxBytesError`, and `markRejected` is idempotent, so the counter fires even when the handler writes 200; covered by `TestRequestBodySize_MetricOnReadLimitWithout413`. |
| RC3 | FIXED | `isUpgradeRequest` parses `Connection` as a comma-separated, case-insensitive token list and requires a non-empty `Upgrade` header; table tests cover comma-separated and mixed-case values. |
| RC4 | FIXED | `New` panics on a negative `StackSize` before any stack buffer is allocated, covered by `TestRecover_NegativeStackSizePanics`. |
| RC5 | FIXED | Panic logs use `requestid.Get(r.Context())` first and fall back to `RequestIDHeader`; `TestRecover_UsesRequestIDFromContext` proves the context value wins over a changed header. |
| RP4 | FIXED | The package and site docs now match the `Config` and `Backend` fields, including `HealthCheckTimeout`, `HealthCheckPath`, `Weight`, `Healthy`, `Transport`, and the validation rules. |
| RP10 | FIXED | Weights are implemented for round-robin, random, and least-connections; active connections are tracked only for least-connections; health checks share one client and use the configured transport; `Close` stops and waits. |
| ST4 | FIXED | `timingWriter.Write` holds `tw.mu` while calling `ResponseBuffer.Write`; finalize and commit happen under the same lock, so the buffer is never written after unlock. |
| U7 | FIXED | `value.Key[T]` now carries a name created by `value.NewKey`, and `With` and `Get` accept only typed keys, removing string keys and the nil-key panic; tests cover named-key isolation and empty names. |
| EH2 | FIXED | `Link.String` percent-encodes URI delimiters and control characters, escapes quoted relations, and sanitizes parameters; `Send` strips line breaks from raw values; `TestLink_String` and `TestSendSanitizesRawLinks` cover it. |
| EH3 | FIXED | The package docs explicitly state that RFC 8297 leaves the Link headers on the final response and that this is intentional. |
| IN1 | FIXED | `singleflight.Group[T]` takes a context and returns the call's concrete type; waiters return `ctx.Err()` when their request is canceled, covered by `TestGroup_WaiterContextCanceled`. |
| IN2 | FIXED | The v2 config package has no reflection merge; `internal/config` provides only `OrDefault` and `ClonePtr`. |
| IN3 | FIXED | `storage.Locker.Unlock` requires the `LockToken` returned by `Lock` and returns `ErrLockNotHeld` for stale leases. |
| IN4 | FIXED | The duplicated codec and adapter code moved to `storage` (`Codec`, `JSONCodec`, `AdapterConfig`, `RecordStore[T]`, `TypedStore[T]`); cache and idempotency adapters are thin wrappers with their own default prefixes and lock settings. |
| IN5 | FIXED | `ResponseBuffer` documents 0 as unlimited and panics on a negative size in `NewResponseBuffer`; middleware that use negative as an unlimited sentinel normalize it at the call site, covered by `TestNewResponseBuffer_NegativeMaxBodySizePanics`. |
| IN6 | FIXED | `ResponseBuffer.Hijack` records `Hijacked` and stops buffering on success; the cache recorder uses the embedded state instead of its own field, covered by the hijack state tests. |
| IN7 | FIXED | `mwutil.ValidatePathConfig` gives every middleware the same both-set panic, and `ShouldProcessRequest` matches exclusions against `EscapedPath` while inclusions check both escaped and decoded paths. |
| IN8 | FIXED | `RegistryConfig.MaxCardinality` bounds unique label combinations per metric, with a default of 1000. |
| IN9 | FIXED | `problem.AcceptsJSON` is now the shared Accept/JSON model used by the router and Problem Details rendering. |
| X1 | FIXED | `compress.NewCompressor` now takes `...Config`; cache, idempotency, and jwtauth storage adapters all return `(Store, error)`; `NewProxy` and `NewSigner` already take `...Config` and remain the documented object forms. |
| X2 | FIXED | Optional limits share one contract: nil uses the default, an explicit 0 means unlimited, and negative values panic. `MaxBodySize` (cache/idempotency), `MaxBufferSize` (etag/digest/servertiming/timeout), `MaxResponseSize`, `MaxEntries`, and `MaxKeys` use pointer fields; capture and hard caps document their exception. |
| X3 | FIXED | `contentcharset` uses the shared path controls, and `requestlogger` routes exclusions through `mwutil.ShouldProcessRequest`; no middleware matches paths manually. |
| X4 | FIXED | Negotiation rejections all render Problem Details: `mediatype` and `contenttype` expose `supportedTypes`, `contentcharset` exposes `allowedCharsets`, and `contenttype` no longer sends `Accept-Post`. |
| X5 | FIXED | `cache.Store` is `storage.RecordStore[Record]`, `idempotency.Store` embeds the same record contract plus locking, and `ratelimit.Store` shares `storage.Closer`; the interfaces differ only where the middleware semantics require it. |
| X6 | FIXED | `recover`, `requestlogger`, and `timeout` use `log.FromContext`; their `Logger` fields and the `BuiltinMiddlewares` logger parameter are removed, so all middleware log through the server's request-scoped logger. |
| X7 | FIXED | `cache` and `ratelimit` panic on an unknown `HeaderStyle`, and `compress` panics on an unknown algorithm with no provider; each panic has a regression test. |

## B.5 (84 candidates)

Counts: 81 fixed, 0 partial, 3 reclassified, 0 open.

| ID | Status | Evidence |
|---|---|---|
| M3 | FIXED | Cardinality overflows now return no-op handles and existing series are never evicted; the docs and `metrics.go` comments consistently describe that, removing the FIFO/LRU contradiction. |
| M5 | FIXED | Counters store fixed-point `int64` values, accept positive fractional increments, round to the nearest 0.001, and ignore negative, NaN, and infinite values. `TestCounterAddFractional` covers it. |
| M6 | FIXED | Gauge `Set`, `Add`, and `Sub` round through `scaleValue` instead of truncating, and ignore NaN and infinite values. `TestGaugeRoundsToNearestThousandth` covers it. |
| M7 | FIXED | Histogram `Observe` rejects negative, NaN, and infinite values before incrementing the count, sum, or buckets, and stores the sum as fixed-point `int64`. `TestHistogramRejectsInvalidObservations` covers it. |
| M9 | FIXED | `makeLabelKey` length-prefixes each value and `parseLabelKey` decodes it, so a value containing NUL round-trips without corrupting the key. `TestLabelValueWithNULRoundTrips` covers it. |
| M10 | RECLASSIFIED | P2-10 decision: `Config` is shared by server construction and `NewMiddleware`; splitting it would break `zh.Config{Metrics: metrics.Config{...}}`. `NewMiddleware` reading only the middleware fields is deliberate. |
| M11 | FIXED | `Server.Metrics()` returns `SafeRegistry(s.metricsRegistry)`, so disabled metrics yield a no-op registry instead of nil. `TestServer_MetricsDisabledByDefault` and `TestServer_MetricsProvidedRegistryIgnoredWhenDisabled` cover it. |
| M12 | RECLASSIFIED | P2-10 decision: `Collector` is intentionally minimal. It runs on scrape and updates metrics through the registry it was constructed with; HELP and TYPE come from registration. |
| M13 | FIXED | `RegisterCollector` panics on nil and typed nil collectors, and `UnregisterCollector` compares through `sameCollector`, which handles uncomparable dynamic types. `TestRegisterCollectorRejectsNil` and `TestUnregisterCollectorUncomparable` cover it. |
| M14 | FIXED | The panic path keeps a status already committed by the handler and only uses 500 for an unwritten response. `TestMiddleware_PanicKeepsCommittedStatus` covers it. |
| M15 | FIXED | The metrics handler sets `Content-Type: text/plain; version=0.0.4; charset=utf-8`, identifying the Prometheus text exposition format version. `TestHandler_EmptyRegistry` covers it. |
| M16 | FIXED | New tests cover fractional counters, gauge rounding, invalid histogram observations, NUL label values, nil and uncomparable collectors, and the committed-status panic path. |
| H1 | FIXED | `Config` has `DisableLiveness`, `DisableReadiness`, and `DisableStartup`; disabled probes are not registered and their endpoints return 404. `New` also panics when two enabled probes share an endpoint. `TestDisabledProbes`, `TestDisabledProbeAllowsEndpointReuse`, and `TestDuplicateEndpointsPanic` cover it. |
| H2 | FIXED | `New(app Router, cfg ...Config)` takes a minimal `GET` interface instead of `*zh.Server`; `*zh.Server` satisfies it. `TestNewAcceptsRouterInterface` covers a custom router. |
| H3 | FIXED | `doc.go` and the guide state that the default handlers are static 200 "ok" checks with no dependency inspection, and direct readers to custom handlers for real readiness checks. |
| H4 | FIXED | `healthcheck_test.go` now covers disabled probes, duplicate endpoints, HEAD requests, the `Router` interface, and metrics exclusion through `ExcludedPaths`. |
| P2 | FIXED | `resolveConfig` normalizes the prefix with `normalizePrefix` (trim slashes, `path.Clean`), and route paths go through `joinPrefix`, so trailing, missing, or doubled slashes no longer create invalid patterns. `TestPrefixNormalization` covers `/debug/pprof/`, `debug/pprof`, `/debug//pprof/`, and `/`. |
| P6 | FIXED | `Config.TrustProxy` is passed through `ipCheckHandler` to `extractClientIP`, so a same-host proxy can supply the real client address from `X-Forwarded-For` or `X-Real-IP`. It defaults to false, and the docs warn to enable it only behind a proxy that overwrites those headers. `TestIPAllowlistTrustProxy` covers both modes. |
| P7 | FIXED | `NewHandler` returns an `http.Handler` that serves the pprof routes and resolved auth, so pprof can run on a separate admin listener or any `http.ServeMux`. `TestNewHandler` serves it through `httptest.NewServer`. |
| P8 | FIXED | The docs and code now agree: `/allocs` is registered when `EnableAllocs` is true, and each profile has an explicit enable toggle. |
| P9 | FIXED | The adapter and auth wrapper duplication is gone: pprof now uses plain `http.Handler` wrappers (`authHandler`, `ipCheckHandler`) and no `adaptHandler`/`authHandlerFunc` pair. `TrustProxy` makes the forwarded-address path reachable, and `TestIPAllowlistTrustProxy` covers it. |
| P10 | FIXED | Tests now cover prefix normalization, forwarded-proxy allowlist behavior, disabled profiles through both the index and a standalone handler, and the existing partial-auth panic. `TestNewHandler` also covers the handler-facing path. |
| P11 | FIXED | The package doc, guide, and example nil-check `pp.Auth` before logging credentials, so disabling auth with `AuthConfig{}` no longer leads to a panic in the documented example. |
| S6 | FIXED | `setupResponse` no longer sets `Connection: keep-alive`. `TestNewEventStream` asserts the header is absent. |
| S7 | FIXED | `setupResponse` no longer rejects a pre-set Content-Type or commits and flushes at setup. It replaces Content-Type with `text/event-stream`, rejects writers that report `HeaderWritten`, and lets the first event commit the response. `TestNewEventStream` and `TestNewWriter` cover header replacement, no setup flush, and the written-state check. |
| S8 | FIXED | `cloneEvent` copies `Data` in `MemoryReplayer.Store`, replay snapshots, `Hub.Broadcast`/`BroadcastTo`, held buffers, and the replay callback. Tests cover mutation after Store, mutation by a replay callback, mutation after Broadcast, and mutation of a held broadcast. |
| S10 | FIXED | `Broadcast` and `BroadcastTo` copy `OnBroadcast` and `OnBroadcastTo` under the hub read lock before invoking them, matching `OnUnregister`. The field docs require setting callbacks before use. |
| S11 | FIXED | `Register`, `Subscribe`, and `registerWithReplay` lazily initialize their maps, so a zero-value `Hub` works. `TestHub_ZeroValue` and `TestHub_ZeroValueRegisterWithReplay` cover it. |
| S12 | FIXED | `SSE.Send` and `Writer.WriteEvent` share `formatEvent`, and both comment paths share `formatComment`. `TestEventFramingMatchesBetweenSSEAndWriter` asserts identical output. |
| S13 | FIXED | The SSE example now creates every streaming handler through the configured provider, returns `Send` and replay errors instead of nil, checks `SetRetry`, and waits on `stream.Done()`. |
| S14 | FIXED | Existing tests cover preflight-before-commit, TTL on Store and Replay, replay/broadcast race ordering, and monitor goroutine cleanup. New tests add zero-value hubs, payload cloning, shared framing, and setup commit behavior. |
| T3 | FIXED | `NoopTracer.Start` returns `ContextWithSpan(ctx, defaultNoopSpan)`, satisfying the documented contract. |
| T4 | FIXED | `SpanOption` and `ErrorOption` are function types over exported `SpanConfig` and `ErrorConfig`, so third-party tracers can define options. `AttributesFromSpanOptions` and `AttributesFromErrorOptions` apply built-in and third-party options and return a copy. `TestThirdPartySpanOption` and `TestThirdPartyErrorOption` cover it. |
| T5 | FIXED | `http.target` uses `r.URL.RequestURI()` so it includes the query string. `http.scheme` honors the first valid `X-Forwarded-Proto` value only when `TrustForwardedProto` is enabled, accepts only `http` or `https`, and falls back to `http`. `TestTrace_HTTPAttributes`, `TestScheme`, and `TestTrace_TrustForwardedProto` cover the semantics, and the trace docs match. |
| T6 | FIXED | `TestTrace_IncomingTraceContextIsParent` asserts the extracted context reaches `Tracer.Start`, the span's parent IDs match the incoming traceparent, and the handler sees the same span through `SpanFromContext`. `TestTrace_RemoteTraceContextReachesTracer` covers the same path. |
| L4 | FIXED | The custom logger interface and `NoopLogger` were removed in v2; the package now uses `*slog.Logger`. |
| L5 | FIXED | `StdLogger(nil)` falls back to `slog.Default()`, and `TestStdLoggerNil` covers it. |
| L6 | FIXED | The custom colorizing logger was removed; `slog.TextHandler` does not colorize based on environment variables. |
| L7 | FIXED | Field values go through `slog` handlers, which quote and escape values; the old unescaped formatter is gone. |
| L9 | FIXED | `DefaultLogger.WithContext` no longer exists; the `slog` logger has no logger-instance context overload. |
| L10 | FIXED | The custom logger constructor is gone; callers use `slog.New` with any writer, level, and handler format. |
| L11 | FIXED | The custom logger's TTY and concurrency test gaps are obsolete; `slog_test.go` covers the remaining helpers, including nil adapters. |
| Z6 | FIXED | `AssertWithin` now rejects non-numeric and NaN inputs, and rejects negative deltas. |
| Z7 | FIXED | `Assertions.fail` and the package-level `fail` use `Fatalf`, so a failed assertion stops the test. `AssertWith` and `AssertTemplateWith` accept `testing.TB`. `TemplateAssertions.fail` panics when no test is attached. `TestAssertTemplate_FailWithoutT_Panics` and the failure-path tests cover it. |
| Z8 | FIXED | `IsProblemDetail` parses the Content-Type with `mime.ParseMediaType` and compares the media type case-insensitively, so parameters such as `charset=utf-8` are accepted. `TestAssert_IsProblemDetail_ContentTypeParameters` covers it. |
| Z10 | FIXED | `AssertExchange` accepts `IgnoreHeaders(...)`, which adds canonicalized response headers to the comparison's ignore set on top of the default volatile headers. `TestCompareResponse_IgnoreHeaders` covers it. |
| Z11 | FIXED | `RequestBuilder` now has `WithHost`, `WithRemoteAddr`, and `WithContext`, and `Build` applies them. `TestRequestBuilder_ContextHostRemoteAddr` covers all three. |
| Z12 | FIXED | `WithJSON` panics with a clear message when marshaling fails, so the error surfaces at construction instead of only when the handler reads the body. The unused `errorReader` was removed and `TestWithJSON_Error` covers the panic. |
| Z13 | FIXED | `Client.Serve` clones the caller's request before adding jar cookies, so the original is unchanged. It follows up to 10 redirects, converts 301/302/303 to GET, and replays 307/308 bodies when `GetBody` is available. Tests cover no mutation, following, method changes, body preservation, and the redirect limit. |
| Z14 | FIXED | `WithGoldenDir` sets the golden directory per assertion instead of relying on the hardcoded `testdata` root. `updating` honors only `-zhtest.update` and `ZHTEST_UPDATE`, so an unrelated user-defined `-update` flag cannot rewrite goldens. `TestGoldenPath`, `TestAssertGolden`, and `TestUpdating` cover it. |
| Z15 | FIXED | `HasTitle` uses a case-insensitive title-element regexp, trims surrounding whitespace, decodes HTML entities, and accepts attributes on the title tag. Tests cover attributes, whitespace, entities, and missing titles. |
| Z16 | FIXED | The `AssertTemplateWith` example now uses the existing `Contains` method instead of the non-existent `ContainsElement`. |
| Z17 | FIXED | `NewServer` starts a real `httptest.Server` for handlers that hijack the connection or stream, with `TestNewServerSupportsHijack` covering a hijacked response. Template assertions now panic when no test is attached instead of silently passing. |
| Z18 | FIXED | `AssertIsType` accepts either a value or pointer type in both directions and handles one extra pointer level on either side. Tests cover value-to-pointer, pointer-to-double-pointer, double-pointer-to-pointer, and the two-level mismatch. |
| E1 | FIXED | `send` checks `Committed()` or `HeaderWritten()` when the response writer exposes either and returns before adding Link headers or calling `WriteHeader(103)`. `TestSendAfterCommit` covers a committed response. |
| E2 | FIXED | The `earlyhints` escaping and sanitization fix covers `Link.String` and `Send`; `TestLink_String` and `TestSendSanitizesRawLinks` cover it. |
| E3 | FIXED | The package doc and guide now say the Link headers persist because the same header map is reused for the final response, not because RFC 8297 requires it, and show `w.Header().Del("Link")` for handlers that do not want the preloads repeated. |
| E4 | FIXED | `TestSendAfterCommit` covers post-commit sends and `TestSendThroughMiddleware` covers a 103 forwarded through zerohttp's response writer, including the final 200 response. |
| X2 | FIXED | The autocert docs now state that `golang.org/x/crypto/acme/autocert.Manager` satisfies the interface directly, and the example module asserts that compatibility. |
| X3 | FIXED | The HTTP/3 interface comment now explicitly says quic-go's server does not implement `ServerWithAutocert`. |
| X9 | FIXED | `CloseCodeFromError` recognizes zerohttp's `*CloseError`, errors with a `CloseCode() int` method, and struct errors with an integer `Code` field such as gorilla's close error, unwrapping wrappers and accepting only codes in the 1000-4999 range. `IsCloseError` and `IsUnexpectedCloseError` use it, and tests cover direct, wrapped, method-based, and non-close `Code` errors. |
| X10 | FIXED | The WebSocket example returns nil after a normal close and only returns the upgrade error before a connection exists. |
| X11 | FIXED | `ExtensionsConfig` has its own type comment, and the AutocertManager documentation is attached to the `AutocertManager` field rather than the struct declaration. |
| X12 | FIXED | Empty hostnames and the warm-up timeout both signal certificate readiness. On timeout the QUIC servers start and fetch a certificate on the first handshake instead of blocking until shutdown. `TestWarmUpAutoTLSCertificate_TimeoutSignalsReady` covers the timeout with a short deadline. |
| X13 | FIXED | HTTP/3 and WebTransport serve errors are sent to `errCh` and returned by `Start`; startup failures are no longer swallowed. |
| X14 | FIXED | The WebTransport docs now explicitly warn against configuring both extensions over the same HTTP/3 server. |
| X15 | FIXED | The file is now `extensions/webtransport/webtransport.go`; the misspelled `webstransport.go` is gone. |
| X16 | FIXED | `http3`, `websocket`, and `webtransport` each have interface contract tests. |
| D1 | FIXED | Only the historical `P0_CHECKLIST.md` links and the plan/catalog text mention the old paths; source, module, examples, and docs use the v2 paths. |
| D2 | FIXED | The non-existent `ContainsElement` call in the `AssertTemplateWith` example was replaced with the existing `Contains` method. No package doc example references a missing zhtest API. |
| D3 | FIXED | The metrics guide now states that serving metrics on the main server automatically excludes the configured `Endpoint` from collection. |
| D4 | FIXED | The metrics docs now describe route-pattern labeling exactly: registered routes use patterns, OPTIONS/405 resolve to the path, and 404s use `UnmatchedPathLabel`. |
| D5 | FIXED | The SSE guide and package docs use the configured provider for streaming examples, return `Send` errors instead of nil, and show `WithHub` for atomic replay registration. The example module follows the same pattern. |
| D6 | FIXED | The trace docs now state that `SpanFromContext` never returns nil and that tracers should use the incoming trace context as the parent. |
| D7 | FIXED | The healthcheck docs now say the default handlers are static 200 "ok" checks that perform no active dependency check, and direct readiness checks to custom handlers. |
| D8 | FIXED | The pprof guide now explains that the default allowlist only sees the TCP peer, that a same-host proxy makes every request look local, and that `TrustProxy` is safe only when the proxy overwrites the forwarded headers. It also recommends a separate admin listener via `NewHandler`. |
| D9 | FIXED | The mutable `DefaultConfig` variables were replaced by functions across the support packages, and `DefaultMultipartMaxMemory` is now a constant, so no exported mutable default remains. |
| D10 | FIXED | The zhtest example drift (D2), healthcheck Kubernetes claim (D7), and pprof proxy guidance (D8) are all resolved, and no other named documentation drift remains in B.5. |
| V1 | FIXED | Optional capabilities now share one contract: `autocert.ServerWithAutocert`, `autocert.TLSConfigServer`, and `extensions.ServerWithShutdown` define the capability, and the HTTP/3 and WebTransport interfaces compose them with their required base interfaces. `server.go` asserts the shared interfaces at startup, and the extensions docs describe the config-field plus optional-interface pattern. Compile-time checks in both extension tests assert the composition. |
| V2 | FIXED | Global state now has a recorded policy: `Bind`, `Render`, `Validate`, `Query`, and `Params` remain process-wide defaults that may be assigned only during initialization, and the stale `B`, `R`, and `V` aliases are removed. `RenderAndValidate`, `TemplateManager.Render`, and `ValidatorForRequest` read the current defaults instead of init-time snapshots, covered by `TestPackageDefaultsAreLive` and the template renderer subtest. `DefaultMultipartMaxMemory` is a constant, and `Config.Validator` remains the per-server override routed through the request context. The policy is documented in `doc.go` and `MIGRATION.md`. |
| V3 | FIXED | Support APIs are now split by role: `healthcheck.New` takes a minimal `GET` router, `pprof.New` takes a minimal `GET`/`POST`/`Logger` router, and `pprof.NewHandler` provides the handler-facing half for a separate admin server. SSE and zhtest remain handler-facing by design, and the pprof docs state the split. |
| V4 | FIXED | The `examples` module is built and tested in the default test workflow, so documented examples are compiled in CI. |
| V5 | RECLASSIFIED | A single cross-package contract runner is not the right shape here. Extension interfaces have compile-time and behavioral contract tests (X16), storage backends use `storage.RunAll`, and the cache, idempotency, and ratelimit stores have unit tests plus real-Redis integration tests. Their store APIs differ enough that one generic runner would not add coverage. |
| V6 | FIXED | The README and installation docs state Go 1.27 or later, matching `go.mod`, and the v2 feature set is documented. |

## B.6 (99 candidates)

Counts: 94 fixed, 0 partial, 5 reclassified, 0 open.

| ID | Status | Evidence |
|---|---|---|
| F6 | FIXED | `normalizeKey` lowercases keys and duplicate `Bind`/`Register` keys return errors, so case variants can no longer share a silent value. |
| F7 | FIXED | `registerScalar`, `registerSlice`, and `registerMap` check `fs.Lookup` first and return an error instead of letting pflag panic. |
| F8 | FIXED | `Load` rejects an empty application name with a clear error. `EnvName` returns the key without a leading underscore when the prefix is empty, and `Load` skips the `_CONFIG` lookup for an empty prefix. `TestEmptyAppName` and `TestEmptyEnvPrefix` cover both. |
| F9 | RECLASSIFIED | Viper is no longer exposed. `FlagSet()` and `Raw` are intentional v2 APIs: `FlagSet` is the documented way to add application-specific flags, and the v2 config proposal keeps `Raw` as the undecoded accessor next to typed `Get[T]`. |
| F10 | FIXED | `registerScalar` now uses pflag's exact-width registrations (`Int8P`, `Int16P`, `Int32P`, `Uint8P`, `Uint16P`, `Uint32P`, `Float32P`) and `flagValue` reads the matching getters. `TestExactFlagTypes` checks every flag type, `TestExactWidthFlagValues` checks values, and the overflow tests cover rejection. |
| F11 | FIXED | `fieldFlag` lower-cases the derived name after replacing dots and underscores, so an untagged `Server.Addr` registers `--server-addr`. `TestUntaggedFieldFlagName` covers it. |
| F12 | FIXED | Added `WithStrict` (unknown config keys), `WithRequireConfigFile`, `WithConfigFile`, `WithSearchPath`, `WithShorthand`, and `WithConfigFilePermissionCheck`. Tests cover strict known, unknown, and map keys, required files, explicit files and flag precedence, appended search paths, shorthand registration and conflicts, and file permission checks. |
| F13 | FIXED | `valueError` names the environment variable but does not include its raw value. |
| F14 | FIXED | `doc.go` now says `Register` creates flags for every supported scalar field and the supported slice and map types, documents lower-cased flag names, and the `Scalar`, `SliceElement`, and `MapElement` comments name the current methods. |
| F15 | FIXED | Added tests for empty application names, empty env prefixes, repeated `Load`, strict keys, required files, explicit files, appended search paths, shorthands, exact-width flag types and values, untagged field names, and config file permissions, on top of the existing coverage. |
| F25 | FIXED | Every adapter package is named after its import path: `brotli`, `zstd`, `redis` (cache, idempotency, ratelimit, and storage), and `jwx`. None reuse the core middleware package names. |
| F33 | FIXED | The idempotency store rejects a negative `LockTTL` at construction and uses the configured default for zero. `TestStore_NewValidation` covers the rejection. |
| F34 | FIXED | The v2 `storage.Storage` and `storage.RecordStore` contracts define a zero TTL as no expiry and a negative TTL as invalid. The Redis stores now reject negative TTLs and persist on zero, and the cache and idempotency memory stores were corrected to match. Tests cover zero TTL persistence and negative TTL rejection in both memory and Redis stores. |
| F35 | FIXED | Every Redis store now has a `MaxKeyLength` (default 512) and hashes longer keys with SHA-256. Cardinality is delegated to Redis `maxmemory-policy`, which is documented on `MaxKeyLength`; the stores do not maintain a global key index. `TestStore_KeyLengthCap` and `TestStorage_KeyLengthCap` cover the cap. |
| F36 | FIXED | Defaults are now namespaced: `zerohttp:cache:`, `zerohttp:idempotency:`, and `zerohttp:ratelimit:`. `NoPrefix` explicitly disables the namespace, and the docs tell applications sharing a Redis instance to set a unique `KeyPrefix`. Tests cover defaults and `NoPrefix`. |
| F37 | FIXED | Lock keys now live in a reserved `lock:` namespace and hash the data key, so a data key cannot collide with another key's lock unless it matches the reserved prefix and digest exactly. `TestStorage_makeLockKey` and `TestStore_LockKeyNamespace` cover the namespace. |
| F38 | FIXED | The core idempotency key is now a length-prefixed SHA-256 digest over the header, host, method, path, query, and body hash, so separator characters cannot collide; the Redis store receives an opaque key. |
| F39 | FIXED | The token bucket, fixed window, and sliding window scripts use `redis.call('TIME')`, so refill, scoring, and reset times use the Redis server clock instead of the caller's. The real-script test drives `miniredis.SetTime` and covers the behavior. |
| F40 | FIXED | The ratelimit `Client` interface now requires only `Eval`. The storage, cache, and idempotency interfaces list only the methods their stores call, and none require `Close`. |
| F41 | FIXED | `redis.Config` now contains only `KeyPrefix`; rate, window, and algorithm come from `req.Limit` and are validated before any script runs. |
| F42 | FIXED | Constructors validate at construction and panic with clear messages for a nil client, more than one config, a negative `LockTTL`, or an invalid `MaxKeyLength`. `DefaultConfig()` functions return fresh defaults, and `NoPrefix` represents an explicit empty namespace. The panic-on-invalid convention matches the core middleware constructors. Tests cover each rejection. |
| F43 | FIXED | All four stores use `joinPrefix`, which inserts exactly one colon between the prefix and key and leaves an empty prefix unchanged. `TestStorage_JoinPrefix` and the key-prefix tests cover the shared behavior. |
| F44 | FIXED | `Close` is now a documented no-op on every Redis store: the caller owns the client and closes it. `TestStorage_Close` and `TestStore_Close` assert the client stays usable. |
| F46 | FIXED | Core idempotency re-reads the record after acquiring the lock and replays it instead of overwriting a response stored by a concurrent request. `TestIdempotency_RechecksAfterLock` covers the race. |
| F47 | FIXED | The contrib docs source was removed in the v2 consolidation; the core docs describe the storage contract, and no source repeats the cache-Lua, Locker, or ratelimit-expiry claims. The stale `docs/public` build is a generated artifact and will be replaced by the consolidated site. |
| F48 | FIXED | `TestStore_TokenBucket_ResetAndTTLWithRealScript` executes the token-bucket Lua against miniredis and checks reset and TTL behavior. |
| F52 | FIXED | `reconcile` now clears retry state only when it actually issued a command; a no-op reconcile leaves the pending retry for the retry goroutine. `TestReconcile_KeepsRetryOnNoOp` covers both the no-op and the successful forced retry. |
| F53 | FIXED | `Replay` detects XDEL gaps through `max-deleted-entry-id` and XTRIM/`MAXLEN` gaps through `entries-added` versus `length` plus the oldest retained ID, returning an error instead of silently starting at the oldest entry. `TestReplayGap` and `TestTrimmedGap` cover the decisions, and `TestIntegration_ReplayerGap` covers XDEL and XTRIM against a real cluster. Redis versions without the Redis 7 metadata cannot distinguish removed entries from a time gap and skip the check. |
| F54 | FIXED | The broadcaster consumes `ChannelWithSubscriptions`, tracks confirmations, and `holdForReplay` waits for the global and per-topic SUBSCRIBE confirmations (bounded by `SubscribeTimeout`) before reading the stream tail. `TestWithReplay_ConfirmsSubscriptionBeforeTail` asserts the topic subscription is active at tail read. |
| F55 | FIXED | The Pub/Sub reader now only enqueues messages; a separate dispatcher performs local fan-out, so subscription confirmations and health checks stay responsive while a slow client is written to. `MessageQueueSize` bounds the queue, and overflow drops are reported through OnError and counted in `Dropped`. `TestBroadcast_QueueOverflowDropsWithoutBlockingReader` covers the overflow path. |
| F56 | FIXED | Replay pages are capped by a 4 MiB byte budget derived from `MaxEventBytes`, so a page cannot multiply 32 entries by a 1 MiB event; large events reduce the entry count to as low as one. `TestReplayer_PageSize` covers the calculation. |
| F57 | FIXED | `deliverLocal` checks an atomic held-connection count and skips `b.mu`, the held-map scan, and the replay gauge update when no connection is catching up. |
| F58 | FIXED | `MaxConcurrentReplays` (default 64) bounds simultaneous replays before the SSE response is committed, and excess requests fail with a clear error. Per-client rate limiting remains the application's responsibility because the library has no client identity. `TestWithReplay_MaxConcurrentReplays` covers the cap. |
| F59 | FIXED | Defaults are now `zerohttp:sse:` and `zerohttp:sse:events`, and `NoPrefix` explicitly disables the channel namespace. `TestNew_NoPrefix` covers the opt-out. |
| F60 | FIXED | Package docs and the example README state that topics are trusted identifiers, must be authorized when derived from requests, and need a tenant identifier or per-tenant prefix when topics span tenants. |
| F61 | FIXED | `New` and `NewReplayer` panic on a nil client or multiple configs, and `WaitReady` reports when Redis confirms the initial subscription. A Pub/Sub connection that closes before confirmation makes `WaitReady` return an error. `TestWaitReady`, `TestWaitReady_ClosedPubSub`, and `TestNew_PanicsOnInvalidArgs` cover it. |
| F62 | FIXED | `NoPrefix` makes an explicit empty channel namespace expressible. Zero values select defaults and negative values disable the corresponding bound, as documented on each field; a zero timeout is not a meaningful setting, so the documented negative form is the explicit disable. `TestNew_NoPrefix` covers the empty prefix. |
| F63 | FIXED | `Replayer` implements `zsse.ReplayIDValidator`; `Broadcaster.WithReplay` validates before creating the stream, and `Replay` returns an error for an invalid ID instead of replaying retained history. Tests cover the validator, direct `Replay`, and the pre-commit HTTP error. |
| F64 | FIXED | `checkReplayEventSize` marshals every event returned by a replayer and rejects events above `MaxEventBytes` before writing. `TestWithReplay_RejectsOversizedReplayEvent` covers a custom replayer that emits an oversized event. |
| F65 | FIXED | Package docs and the example README state that replay is ordered by Redis Stream ID while Pub/Sub delivery across publishers has no total order guarantee, so live and replayed order can differ. |
| F66 | FIXED | The package docs no longer attribute an invalid Last-Event-ID to the broadcaster's `OnError`, and `MaxLen` is documented as stream-wide with the cross-topic eviction caveat in both the package docs and the example README. The multi-topic replayer-scoping caveat remains on `WithReplay` and `TopicReplayer`. |
| F67 | FIXED | The failover test now creates the broadcaster, subscriber, and replayer before shutting down the master, verifies delivery and replay before the failure, and verifies the same instances recover afterward; a fresh-instance check remains. `TestIntegration_ReplayerGap` adds the trimmed-history case. |
| F68 | FIXED | `Validate` iterates `Config.RequiredClaims` and rejects tokens missing them. |
| F69 | FIXED | `ValidateExpiration` is on by default and rejects tokens with no `exp` claim. |
| F70 | FIXED | `normalizeClaims` now accepts `map[string]any`, `jwtauth.HS256Claims`, and any other string-keyed map. |
| F71 | FIXED | `Generate` now rejects standard claims with unexpected concrete types (`sub`, `iss`, `jti` non-string; unsupported `aud`/`iat`/`nbf` forms) instead of dropping them, so configured issuer, audience, and iat fallbacks are not silently suppressed. `TestGenerate_RejectsInvalidStandardClaimTypes` covers each claim. |
| F73 | FIXED | `KeySelector` now receives the normalized claims during `Generate` and nil during `Validate` (the claims are not authenticated before signature verification), so per-tenant signing selection works. `TestKeySelector_ReceivesClaims` covers both calls. |
| F74 | FIXED | Validation sentinels are exported (`ErrTokenExpired`, `ErrInvalidIssuer`, `ErrMissingRequiredClaim`, `ErrKeyAlgorithmMismatch`, and others) and wrapped with `%w`, so callers can use `errors.Is` to distinguish an authentication failure from a storage outage. The validation and new hardening tests assert `errors.Is`. |
| F75 | FIXED | Issuer and audience validation are enabled whenever `Issuer`/`Audience` is set; `DisableIssuerValidation`/`DisableAudienceValidation` opt out, and setting the deprecated `ValidateIssuer`/`ValidateAudience` with an empty value returns `ErrIssuerRequired`/`ErrAudienceRequired` instead of silently skipping the check. `TestIssuerAudienceValidationDefaults` covers defaults, opt-outs, and errors. |
| F76 | FIXED | `exp` is rejected at the exact instant (`!now.Before(exp)`), a future `iat` is rejected, and `ClockSkew` extends the exp/nbf checks and allows an `iat` up to that far in the future. `TestValidateTimes_ClockSkewAndIssuedAt` covers the boundaries. |
| F77 | FIXED | `KeySetFunc` supplies a refreshed key set per operation, so a `jwk.Cache` can back a JWKS endpoint without recreating the store; `KeySet` is optional when the function is set. Docs show the cache and HTTP client/timeout shape. `TestKeySetFunc` covers success, fetch errors, and empty sets. |
| F78 | FIXED | The default selector skips keys whose `use` is not `sig` and keys whose `key_ops` excludes both sign and verify, and `selectKey` rejects a key whose own `alg` conflicts with the configured algorithm. `TestDefaultKeySelector_FiltersNonSigningKeys` and `TestSelectKey_RejectsAlgorithmMismatch` cover it. |
| F79 | RECLASSIFIED | The kid must be read before a key can be selected, and jwx v3 verifies only encoded tokens (`jws.Verify`/`VerifyCompactFast`), not a parsed Message. `jws.WithKeySet` would bypass the documented `KeySelector` and change no-kid/alg behavior. The two parses are bounded by token size and are the supported way to keep custom key selection. |
| F81 | FIXED | `TokenStore.Close` is a no-op and the jwx `StorageAdapter` no longer implements `Close`; the caller owns the backend and can share it with cache and idempotency. `TestClose_DoesNotCloseBorrowedStorage` covers the store. |
| F82 | FIXED | `Consume` no longer uses a lock or an operation context. It performs one `storage.Claimer.Claim` call, so there is no lock to leak or expire mid-operation. `TestTokenStore_ConsumeConcurrent` covers the atomic claim. |
| F83 | FIXED | The lock TTL, operation timeout, and unlock timeout are removed along with the lock-based Consume. `Consume` is a single `Claim` call, so there are no timing constants to drift. |
| F84 | FIXED | `Consume` claims only the token identified by the claims, matching the core `Consumer` contract; a revoked session still makes it return false, while other tokens in the session stay valid. `Revoke` remains the session-wide operation. The shared-session tests cover sequential and concurrent consumption. |
| F85 | FIXED | `NewTokenStore` returns `(TokenStore, error)` and reports a missing key set, an empty key set, missing storage, missing issuer/audience, or a backend without `storage.Claimer` as errors. `TestNewTokenStore` covers each case. |
| F87 | FIXED | `doc.go` no longer claims equivalence with the core module; it documents the actual differences: required exp and RequiredClaims, issuer/audience defaults, exported errors, key layout, session revocation, token-only Consume, the storage.Claimer requirement, storage ownership, KeySetFunc, and key selection. |
| F98 | FIXED | OTLP setup moved to `middleware/tracer/otel/otlp`; `SetGlobalProvider` defaults to false, and `NewHTTP`/`NewGRPC` set the global provider only when it is true. `TestNewHTTP_DoesNotSetGlobalProvider` covers the default. |
| F99 | FIXED | `NewHTTP`/`NewGRPC` return `func(context.Context) error`; the caller supplies the shutdown context and receives the provider's shutdown error instead of having it swallowed. The example shuts down with a bounded context. |
| F100 | FIXED | `otlp.Config` exposes endpoint and endpoint URL, insecure mode, TLS config, headers, sampler, resource, resource detectors and attributes, batch timeout, queue and batch sizes, and the global-provider opt-in. Validation rejects a missing service name and conflicting TLS. |
| F101 | FIXED | `New(nil)` returns `ErrNilTracer`; `TestNew_Nil` covers it. |
| F102 | FIXED | The adapter module imports only the OpenTelemetry API and trace packages. The SDK and OTLP HTTP and gRPC exporters live in the separate `middleware/tracer/otel/otlp` module. |
| F103 | FIXED | Both adapters now use the level argument passed by the middleware. Brotli accepts 0-11 and zstd accepts 1-22; `TestEncoder_Encode/honors_level` asserts the best level produces a smaller stream than the fastest. |
| F104 | FIXED | `Provider.Level` is removed, so the docs no longer describe a second level control. The zstd fallback is gone: an invalid level or encoder error returns nil, and the middleware panics at construction. `TestProvider_InvalidLevelPanics` covers it. |
| F105 | FIXED | The example keeps `Config.Level` and empty providers because that level now controls both codecs. The core brotli and zstd examples honor the level and reject out-of-range values instead of clamping or remapping. |
| F106 | FIXED | `*brotli.Writer` and `*zstd.Encoder` both implement `Reset(io.Writer)`, so the core middleware pools them through its `ioResetterWriter` path. `TestEncoder_Resettable` covers the contract in both adapters. |
| F107 | FIXED | The packages are renamed to `brotli` and `zstd`, and the example and README import them without aliases. |
| F108 | FIXED | Tests now cover valid levels, level-dependent output size, invalid-level rejection, decompression round trips, reset support, provider lookup, and construction panics through the core middleware. |
| F109 | FIXED | Core creates the QUIC TLS config with `NextProtos: h3` before start, and webtransport-go v0.14.0 loads certificate files into that existing config instead of replacing it. |
| F111 | FIXED | `Connection.SetReadLimit` is part of the core interface. The gorilla adapter applies a 1 MiB default and exposes `SetReadDeadline` and `SetWriteDeadline` for external watchers. Tests cover the default limit, an overriding limit, and deadline interruption. |
| F112 | FIXED | The WebSocket and WebTransport examples leave `CheckOrigin` unset, keeping each library's same-origin default. The WebSocket and WebTransport docs explain why an allow-all check is unsafe and how to set a read limit. |
| F113 | FIXED | WebTransport servers can implement `ServerWithShutdown`, and core shutdown prefers it over `Close`. |
| F114 | FIXED | HTTP/3 and WebTransport startup now run in `wg.Go` and send failures to `errCh`. |
| F115 | FIXED | `New` panics on an empty host whitelist or an empty hostname entry, and the tests assert the panics. The core still signals `certReady` when a custom manager returns no hostnames. |
| F116 | FIXED | `New` panics on a nil cache, so autocert always persists certificates across restarts. `TestNew_NilCache` covers it. |
| F117 | FIXED | `applyQUICTLSConfig` explicitly excludes `NextProtos`, creates `h3` when it owns the config, and the behavior is documented and tested. |
| F118 | FIXED | Alt-Svc is advertised when either extension is configured. `http3.ServerWithUnderlying` and `webtransport.ServerWithHTTP3` expose the shared server; zerohttp starts and shuts it down once through WebTransport and skips the duplicate listener. `TestServer_SharedHTTP3ServerStartsOnce` covers the startup and shutdown, and the WebTransport-only Alt-Svc case has its own test. |
| F120 | FIXED | WebTransport panics on a nil HTTP/3 server, autocert panics on a nil cache or empty hostnames, and both autocert start paths panic on a nil manager. http3 accepts a nil handler deliberately because the handler is the app, which is assigned after construction; the constructor documents that. |
| F121 | FIXED | The adapter stores `*autocert.Manager` in a private field, so `Cache` and `HostPolicy` cannot be mutated after construction. |
| F122 | FIXED | The http3 docs now say quic-go's server does not implement `ServerWithAutocert` and that AutoTLS requires an adapter. |
| F123 | FIXED | `NewWithAutocert` no longer claims to receive an existing TLS config, and its example uses the v2 `Extensions.HTTP3Server` and `Start` API. Only `ListenAndServeTLSWithAutocert` documents the existing-config case, which it can receive. |
| F124 | FIXED | The contrib `extensions/http3` and `extensions/webtransport` tests generate a real certificate, start the server, complete an HTTP/3 handshake through `http3.Transport`, assert the certificate and ALPN (`NextProtos: h3`) behavior, then shut down and wait for the listener to return. `TestListenAndServeTLS_HandshakeAndShutdown` covers HTTP/3, and WebTransport runs the same client in its TLS and autocert paths. Missing certificate files are asserted as errors instead of discarded. |
| F125 | FIXED | `.gitignore` is now a standard deny list and `examples/config` no longer exists. |
| F126 | FIXED | The `examples` job in `test.yaml` builds and runs the examples module. |
| F127 | FIXED | The repositories no longer reference `alexferl/zerohttp` or `alexferl.github.io`; install paths, badges, and the release module check use the new org and paths. |
| F128 | FIXED | The stale contrib docs tree was removed, and the remaining sources no longer claim that idempotency implements `storage.Locker`, that ratelimit keys expire after the window, that zstd rejects levels, that the broadcaster's `OnError` owns an invalid `Last-Event-ID`, or that cache uses Lua. The storage docs describe the Redis storage's actual `Locker` support, and the ratelimit docs describe the Lua scripts it really uses. |
| F129 | FIXED | `README.md` now says every leaf under `extensions/`, `middleware/`, `sse/`, and `storage/` is an independent module, and `examples/` is a single module containing runnable examples. |
| F130 | FIXED | `gotestsum` is pinned to v1.13.0 and `govulncheck` to v1.11.0 in the workflows and Makefile. |
| F131 | FIXED | The cache, idempotency, ratelimit, and storage modules each have a `//go:build integration` test that runs against `REDIS_ADDR`, covering records, TTLs, claims, locks, unlocks, and all three ratelimit algorithms. The CI integration job now runs all five Redis modules against the live services. |
| F132 | FIXED | CI now generates a workspace with the `setup-workspace` action and checks out core; no workflow step deletes `go.work`. |
| F133 | FIXED | The per-OS coverage artifact upload and ubuntu-only merge were removed; the unit job writes a single `coverage.txt`. |
| F134 | FIXED | `.golangci.yml` enables the standard linter set plus `errorlint`, `misspell`, `nilerr`, and `unconvert`, and keeps gofumpt. All modules pass. |
| F135 | RECLASSIFIED | The maintainer declined `CODEOWNERS`, `CONTRIBUTING.md`, and `SECURITY.md`; repository policy files are not wanted. |
| F136 | FIXED | Example READMEs no longer use old zerohttp import paths, and the examples module builds and tests in CI. |
| F144 | FIXED | `examples/storage/redis` exists and wires the storage adapter into the idempotency middleware. The contrib README links it from the storage table. |
| F145 | RECLASSIFIED | The README recommends the leaf modules because that is the release model. v2.0.0 tags are release-stage artifacts, not a repository defect; the v1 tags are intentionally left for v1 users. |
| F147 | RECLASSIFIED | `V2_PLAN.md` requires existing v1 tags to stay immutable, including tags for directories removed in v2, so they are kept rather than deleted. v2 tags are created per module at release. |

## P2-11 performance evidence

`P2_PERF.md` records the before and after evidence for every `PERF` candidate.
`perf_gate_test.go` gates allocations for route introspection (`RoutePattern`,
`RouteHandler`, `RouteMiddleware`, `Routes`) and the context-bound data plane
(`Param`, `OriginalPath`, `Bind.JSON`, `Render.JSON`). `perf_bench_test.go`
adds the missing Alt-Svc, route pattern, route introspection, OriginalPath,
config snapshot, and HEAD microbenchmarks. `configHolder.get` returns `*Config`
instead of copying the whole configuration.

## P2-8 response recorder evidence

ETag, digest, Server-Timing, timeout, and idempotency embed
`rwutil.ResponseBuffer` as their only recorder; none forwards body writes
directly from its own wrapper anymore. ETag keeps only validator state
(`skipETag`, `finalized`, conditional headers) and timeout keeps only timer and
error state. `ResponseBuffer.BeforeCommit` lets the timeout middleware copy its
isolated header map into the underlying writer before any status line, including
informational responses. The request logger is a capture-only prefix tee: it
copies at most `MaxBodySize` bytes into the log while forwarding every write
immediately, so it is intentionally not a delaying recorder. Tests:
`TestResponseBuffer_BeforeCommit`, `_BeforeCommitInformational`, and
`_ResetClearsBeforeCommit`; the ETag, digest, Server-Timing, timeout,
idempotency, cache, and request logger packages pass `go test -race`.

## P2-13 test gap evidence

The nine underspecified areas from `V2_PLAN.md` section 6.3 are covered by
tests that pass under `go test -race`:

| Area | Covering tests |
| --- | --- |
| Metrics concurrency | `TestCounterVec_Concurrent`, `TestGaugeVec_Concurrent`, `TestHistogramVec_Concurrent`, `TestMiddleware_CustomLabels_ConcurrentFirstRequests` |
| SSE failure paths | core: `TestHub_OnUnregister_FailedBroadcast`, `TestHub_BroadcastRaceCondition`, `TestEventStream_Send_WriteError`, `TestEventStream_SendComment_WriteError`, `TestSSE_GoroutineCleanup`; contrib: `TestReconcile_RetriesFailedSubscribe`, `TestSubscriptionErrorsAreReported`, `TestOnErrorPanicIsRecovered`, `TestBroadcast_ReportsPublishError`, `TestHubFailure_CleansTopicSubscriptions`, `TestClose_FromErrorCallback`, `TestReplayer_ReplayStopsOnSendError`, `TestReplayer_OnErrorPanicIsRecovered` |
| pprof bypass | `TestDisabledProfilesUnreachableThroughIndex`, `TestIPAllowlistTrustProxy`, `TestPrefixNormalization`, `TestDisabledAuth`, `TestNewWithPartialAuthConfigPanics`, `TestNewHandler` |
| Reverse proxy health checks | `TestReverseProxy_HealthCheck`, `TestReverseProxy_HealthCheckDefaultTimeout`, `TestHealthCheckURLPreservesTargetPrefix` |
| Cache invalidation | `TestInvalidate_RemovesVariants`, `TestInvalidate_RootPath`, `TestInvalidate_UncachedURLIsNoop`, `TestCache_InvalidationDeletesEveryVariant` |
| Conditional requests | `TestCache_ConditionalRequests`, `TestETag_IfMatch_Matches`, `TestETag_IfMatch_DoesNotMatch`, `TestETag_IfRange_MatchingETag`, `TestETag_Range_DateIfRange` |
| Body-size interactions | `TestDefaultStack_OversizedBodyIsRejected`, `TestDefaultStack_RequestLoggerDoesNotTruncateBody`, `TestDefaultStack_IdempotencyOversizedBody`, `TestCache_BodyOverflow`, `TestTimeoutWriter_BoundsBuffer` |
| Tracing propagation | `TestTrace_IncomingTraceContextIsParent`, `TestTrace_RemoteTraceContextReachesTracer` |
| Cross-schema storage adapters | `TestStore_CrossSchemaWithCoreCodec` in `middleware/cache/redis` and `middleware/idempotency/redis` |

Every other `TEST` candidate is fixed or reclassified by the ledger:
`R-05` (`TestRouter_MethodAllowDeterministic`), `X-04` (the default workflow
runs `gotestsum ... -race`), `M16`, `H4` (`TestDisabledProbes`,
`TestDuplicateEndpointsPanic`, `TestHeadRequests`,
`TestProbeMetricsExcluded`), `P10` in compress
(`TestCompressor_SetEncoderAfterHandler`,
`TestCompressor_SetEncoderConcurrentWithHandler`) and in pprof, `S14`
(zero-value hubs, payload cloning, framing, preflight commit), `T6`, `L11`,
`Z17` (`TestNewServerSupportsHijack`), `E4` (`TestSendAfterCommit`,
`TestSendThroughMiddleware`), `X16` (compile-time interface contracts plus
WebSocket behavior), `F15` (config options tests), `F48`
(`TestStore_TokenBucket_ResetAndTTLWithRealScript`), `F67` (the failover test
creates the broadcaster, subscriber, and replayer before shutdown, and
`TestIntegration_ReplayerGap` covers trimmed history), `F108` (compress level
tests), `F124` (contrib `TestListenAndServeTLS_HandshakeAndShutdown` and the
WebTransport handshake paths), and `F126` (the `examples` CI job). `V5` is
reclassified because the proposed single contract runner does not fit the
differing store APIs.

Race runs: `go test -race ./...` in core, `go test -race ./...` in config, and
`go test -race ./middleware/cache/redis ./middleware/idempotency/redis
./sse/redis ./extensions/http3 ./extensions/webtransport` in contrib all pass.

## P2-14 quality gate evidence

| Gate | Status | Evidence |
| --- | --- | --- |
| `go mod tidy -diff` | CI | Core `test.yaml` has a `tidy` job for `.`, `examples`, and `benchmarks`; config `test.yaml` has a `tidy` job. Both pass locally. |
| Module graph | CI test | `module_graph_test.go` fails when core `go.mod` gains a `require` directive. Core still has no dependencies. |
| Stricter lint set | CI | Core, config, and contrib `.golangci.yml` enable `bodyclose`, `copyloopvar`, `errorlint`, `gosec`, `misspell`, `nilerr`, `unconvert`, and `unparam` on top of the standard set. All modules pass. Triage is inline: gosec test-client and intentional-path warnings use `//nolint` with a reason, and the response-validation `%v` is marked as intentional. |
| govulncheck | CI | Core runs it for the core module, `examples`, and `benchmarks`; config runs it for config; contrib has a module-matrix `govulncheck.yaml`. |
| Benchmark allocation gates | CI test | `perf_gate_test.go` covers route introspection, the data plane, and now `Router.ServeHTTP`. The benchmark suite was re-run at 6 counts and the README table was refreshed. |
| slog handler tests | tests | `TestHandlerRecords` covers records, levels, fields, and grouped attrs; `TestFromContextLoggerHandlesAttrs`, `TestServer_DefaultMiddlewaresUseConfiguredLogger`, and `TestServer_LoggerIsolation` cover request-context propagation and per-server isolation. |
| apidiff against the previous v2 release | Release gate | Owner: maintainer. Run on the second v2 release, when a previous v2 tag exists. |
| Consumer migration through the public proxy | Release gate | Owner: maintainer. Requires published v2.0.0 tags for core, config, and one contrib leaf, so it cannot pass before the release. |
| Clean external security review | Release gate | Owner: maintainer. Re-check encoded-slash path filtering, HMAC canonicalization, and JWT handling before v2.0.0. |
| Contrib `go mod tidy -diff` | Release gate | Owner: maintainer. Fails before v2.0.0 because the module requirements resolve through the proxy at a tag that does not exist yet. |
| Full matrix with `GOWORK=off` | Release gate | Owner: maintainer. Run every core, config, contrib, example, and app module from a clean clone after v2.0.0 is published. |
