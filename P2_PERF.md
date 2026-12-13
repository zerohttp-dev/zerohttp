# P2 performance verification

Measurements for the `PERF` candidates in `P2_CATALOG.md`, plus the static and
request logger hotspots named in `P2_CHECKLIST.md`. Each row records the removed
behavior, the current behavior, and the benchmark or test that demonstrates it.

Measurements were taken on darwin/arm64 (Apple M2 Pro) with Go 1.27.5 using
`go test -run '^$' -bench <name> -benchmem -count=1`. Microbenchmarks vary by
machine, toolchain, and load. Treat the numbers as before/after evidence on one
machine, not as absolute claims; use `benchstat` with repeated runs for
comparisons.

## Core

| ID | Before | After | Measurement |
|---|---|---|---|
| F-06 static | Every static request opened/stat'ed twice and copied the whole `Config` to read the cache policy. | One `Open` plus one `Stat` per file. `StaticCacheControl` and `StaticDirectoryListings` are snapshotted at registration. `configHolder.get` returns `*Config`. | `BenchmarkStatic_EmbeddedFSVsDirectory`: 1266 ns/op, 1672 B/op, 27 allocs/op from an embedded FS. `BenchmarkConfigRead`: pointer 2.16 ns/op, 0 B/op, 0 allocs/op; full copy 170.1 ns/op, 1408 B/op, 1 alloc/op. |
| H-05 Alt-Svc | Every HTTPS response took the server lock to read the Alt-Svc value. | `altSvcHeader` is an `atomic.Pointer[string]`; responses load it without the server lock. | `BenchmarkAltSvcHeaderRead`: atomic 1.95 ns/op; `RWMutex` baseline 7.70 ns/op. |
| R-10 route matching | `RoutePattern` was described as O(routes) with allocations per call. | Reclassified: routed requests resolve from `r.Pattern` in constant time; the mux scan remains only for unmatched and OPTIONS requests, which already require a full match. | `BenchmarkRoutePattern`: routed 148.6, 160.6, and 172.0 ns/op for 1, 100, and 1000 routes; unresolved 135.2, 145.5, and 147.0 ns/op. Both paths stay at 160 B/op and 2 allocs/op. |
| E-02 HEAD buffering | A HEAD response buffered the entire body in memory before it was discarded. | HEAD writes go to net/http and are discarded; no response body is retained. | `BenchmarkHEADResponse`: GET 374.2 ns/op, 1632 B/op, 8 allocs/op; HEAD 384.4 ns/op, 1632 B/op, 8 allocs/op. HEAD adds no body buffer. |
| I-03 OriginalPath | Every call reparsed `RequestURI` with `url.ParseRequestURI`. | Origin-form targets without escapes use `strings.Cut` and `url.PathUnescape`, which return the input unchanged. | `BenchmarkOriginalPathFastPath`: origin form 24.40 ns/op, 0 B/op, 0 allocs/op; escaped 56.57 ns/op, 16 B/op, 1 alloc/op; `url.ParseRequestURI` baseline 78.96 ns/op, 144 B/op, 1 alloc/op. |
| C12 singleflight | The singleflight slot was held until the leader's client write completed, so waiters blocked behind a slow client. | `fetch` and `doRevalidate` store and return before the leader writes; the slot is released before `Finalize`. | `TestCache_SingleflightLeaderWriteDoesNotBlockWaiters` blocks the leader's write and completes a waiter. |
| C16 body-size option | Zero or negative `MaxBodySize` meant unbounded. | A negative value panics in `New`; zero selects the 10 MB default. | `TestNewNegativeMaxBodySizePanics`. |
| RB2 early rejection | An oversized request body was read before it was rejected. | A declared `Content-Length` above `MaxBytes` returns 413 before any body read, sets `Connection: close`, and skips the handler. | `TestRequestBodySize_RejectsOversizedContentLength`. |
| RP10 reverse proxy | Minor selection and cleanup work ran on paths that did not use the selected algorithm. | Weights run only for round-robin, random, and least-connections. Active connections are tracked only for least-connections. Health checks share one client and transport, and `Close` stops and waits. | `BenchmarkReverseProxy_LoadBalancers`: round-robin 46813 ns/op, random 45706 ns/op, least-connections 46131 ns/op; about 44.8 KB and 91 allocs/op for each. |
| Request logger body | The logger copied the whole request body into an unbounded buffer. | `requestBodyRecorder` tees only the bytes the handler reads into a buffer capped by `MaxBodySize`. | `BenchmarkRequestLogger_BodyCapturing` covers 100 B, 1 KB, and 10 KB bodies with `MaxBodySize: 1024`. |

## Middleware backends

| ID | Before | After | Measurement |
|---|---|---|---|
| R8 cache eviction | Eviction scanned the maps under the store lock, and all algorithm maps were allocated. | `entryTable` carries an LRU list beside each map, so eviction is O(1) under the lock. `NewMemoryStore` allocates only the selected algorithm's map. | `BenchmarkCache_StoreSet`: 67.22 ns/op, 4 B/op, 1 alloc/op. `TestNewMemoryStore_AllocatesOnlySelectedAlgorithm`. |
| CB6 circuit eviction | Eviction scanned the ordered key list and could evict an open circuit. | A FIFO tracks idle closed circuits only; open, half-open, and in-use circuits are never evicted. | `BenchmarkCircuitBreaker_GetCircuit`: 24.0 to 24.3 ns/op, 0 B/op, 0 allocs/op up to 100 keys. `TestCircuitBreaker_EvictionNeverDropsLiveCircuits`. |
| P8 encoder lifecycle | HEAD responses leaked pooled encoders, and an unused encoder retained the ResponseWriter. | Pooled encoders are returned through `cleanup` even for HEAD. `Close` runs only for the encoder that wrote, and HEAD never installs one. | `BenchmarkCompress_PoolEfficiency`: pooling 3897 ns/op, 1527 B/op, 17 allocs/op; no pooling 23565 ns/op, 1081270 B/op, 59 allocs/op. |
| E7 buffer pooling | The body-buffer pool `etagBufferPool` was dead in production (only a benchmark used it), and the ledger wrongly claimed digest used it. | The FNV/MD5 hash instances still come from `fnvHashPool`/`md5HashPool` for every ETag generation. The body buffer is owned by the shared `rwutil.ResponseBuffer`; the dead pool and its microbenchmark were removed in P2-8. | `BenchmarkETag_PooledVsNew`: 1 KB FNV pooled 0 B/op and 0 allocs/op versus new 8 B/op and 1 alloc/op; MD5 pooled 16 B/op and 1 alloc/op versus new 112 B/op and 2 allocs/op. |
| IN8 metrics cardinality | The registry had no cardinality guard, so client-controlled labels grew memory without bound. | `RegistryConfig.MaxCardinality` bounds unique label combinations per metric, default 1000. | `BenchmarkCounter_LabelCardinality`: 33.79, 36.92, 36.94, and 37.31 ns/op at 1, 10, 100, and 1000 distinct label sets; 24 B/op and 2 allocs/op. |

## Contrib

| ID | Before | After | Measurement |
|---|---|---|---|
| F40 ratelimit client | The `Client` interface required seven Redis command methods the store never called. | The interface requires only `Eval`; the other backends list only the methods they call. | Static interface count: 7 methods to 1. |
| F55 SSE Pub/Sub reader | The reader performed local fan-out synchronously and could block on a slow write for `ceil(N/64)*WriteTimeout`. | The reader only enqueues into a bounded `MessageQueueSize` channel (default 256); a separate dispatcher fans out. Overflow drops and is reported. | `TestBroadcast_QueueOverflowDropsWithoutBlockingReader`. |
| F56 SSE replay page | A page was 32 entries times up to 1 MiB, about 32 MiB transient per reconnecting client. | Pages are capped by a 4 MiB byte budget derived from `MaxEventBytes`, down to one entry for large events. | `TestReplayer_PageSize`; worst-case page 32 MiB to 4 MiB. |
| F57 SSE delivery | Every inbound and outbound event took the broadcaster mutex, scanned the full held map, and updated the replay gauge. | An atomic held-connection count skips the mutex, map scan, and gauge update when no connection is catching up. | Structural: zero held connections take one atomic load. No portable benchmark for the Redis reader. |
| F79 JWT parsing | Every request parsed the JWS twice. | Reclassified: `kid` must be read before key selection, and jwx v3 verifies only encoded tokens. Both parses are bounded by token size and preserve `KeySelector`. | Token-sized input; no unbounded work. |
| F99 OTel shutdown | The shutdown closure reused the construction context and swallowed provider errors. | `NewHTTP`/`NewGRPC` return `func(context.Context) error`; the caller supplies the shutdown context and receives the error. | API shape; no runtime metric. |
| F100 OTel configuration | Setup exposed only an insecure flag and host:port. | `otlp.Config` exposes endpoint URL, TLS, headers, sampler, resource detectors, batch limits, and the global-provider opt-in. | API shape; no runtime metric. |
| F102 OTel imports | The adapter imported the SDK and both OTLP exporters, so every `New` caller pulled gRPC and protobuf. | The adapter imports only the OpenTelemetry API and trace packages; exporters live in `middleware/tracer/otel/otlp`. | Static module graph: SDK and exporter dependencies removed from the base adapter. |
| F106 compression writers | A new writer with large buffers was allocated per response. | Brotli and Zstd writers implement `Reset(io.Writer)` and are pooled by the middleware. | `BenchmarkCompress_PoolEfficiency`; `TestEncoder_Resettable` in both adapters. |

## Allocation gates

`perf_gate_test.go` runs `testing.AllocsPerRun` gates in the unit suite:

| Area | Gate | Steady state |
|---|---|---|
| `RoutePattern` matched | 4 allocs | 2 |
| `RoutePattern` resolve | 4 allocs | 2 |
| `RoutePatternPath` | 4 allocs | 2 |
| `RouteHandler` | 1 alloc | 0 |
| `RouteMiddleware` | 2 allocs | 0 |
| `Routes` with 51 routes | 4 allocs | 2 |
| `Param` | 1 alloc | 0 |
| `OriginalPath` | 1 alloc | 0 |
| `Bind.JSON` | 32 allocs | 11 |
| `Render.JSON` | 32 allocs | 11 |

The gates cover the context-bound data plane (`Param`, `OriginalPath`,
binding, rendering) and route introspection (`RoutePattern`, `RouteHandler`,
`RouteMiddleware`, `Routes`). A per-call copy, reparse, or new allocation fails
the unit suite instead of waiting for a benchmark review.
