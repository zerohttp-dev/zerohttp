// Package fixture builds the zerohttp test server used by the security
// testkit MVP. It exposes deliberately fixed test routes under /tests/* and
// must never be deployed as a production service.
package fixture

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/cache"
	"go.zerohttp.dev/zerohttp/v2/middleware/circuitbreaker"
	"go.zerohttp.dev/zerohttp/v2/middleware/jwtauth"
	"go.zerohttp.dev/zerohttp/v2/middleware/value"
	"go.zerohttp.dev/zerohttp/v2/sse"
)

// DefaultAddr is the loopback address the fixture listens on by default.
const DefaultAddr = "127.0.0.1:8099"

// Fixed HS256 fixtures. The secret is an obvious fake; the tokens are signed
// with it and embedded in cases, so the values must stay in sync with the
// claims listed here.
const (
	jwtSecret = "secprobe-jwt-signing-secret-0123456789abcdef"

	jwtValidToken = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJhdWQiOiJzZWNwcm9iZS10ZXN0cyIsImV4cCI6NDEwMjQ0NDgwMCwiaXNzIjoic2VjcHJvYmUiLCJzdWIiOiJhbGljZSJ9.vXZtK0pFdx7E7eNY0R2IA_oppdTDIh81R6ho2HNFQLI"

	jwtExpiredToken = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJhdWQiOiJzZWNwcm9iZS10ZXN0cyIsImV4cCI6OTQ2Njg0ODAwLCJpc3MiOiJzZWNwcm9iZSIsInN1YiI6ImFsaWNlIn0.yjLG5SXMpnjtOAD2nX2pDY6wQEclOe3xQD6pYbqDqfA"

	jwtWrongSignatureToken = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJhdWQiOiJzZWNwcm9iZS10ZXN0cyIsImV4cCI6NDEwMjQ0NDgwMCwiaXNzIjoic2VjcHJvYmUiLCJzdWIiOiJhbGljZSJ9.IxPz7xkNovjzgHhx0ZJfJIwuq-HcA_Qdo_MPNe7dGMA"

	jwtWrongIssuerToken = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJhdWQiOiJzZWNwcm9iZS10ZXN0cyIsImV4cCI6NDEwMjQ0NDgwMCwiaXNzIjoiZXZpbCIsInN1YiI6ImFsaWNlIn0.nrXKa38GEvP-oJlTx5drIg67mLnVTpXAPdkplv951SE"

	jwtWrongAudienceToken = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJhdWQiOiJvdGhlciIsImV4cCI6NDEwMjQ0NDgwMCwiaXNzIjoic2VjcHJvYmUiLCJzdWIiOiJhbGljZSJ9.BFtUPRWAAwBaPMlE6qQaRwKGYp-2PjtRYHFd6aKEX9w"

	jwtRefreshToken = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJhdWQiOiJzZWNwcm9iZS10ZXN0cyIsImV4cCI6NDEwMjQ0NDgwMCwiaXNzIjoic2VjcHJvYmUiLCJzdWIiOiJhbGljZSIsInR5cGUiOiJyZWZyZXNoIn0.iL3vPLDb9r61qsOB8-r2O6EjW7H09PQ4ZqYo3eplyRI"

	jwtAlgNoneToken = "eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0.eyJhdWQiOiJzZWNwcm9iZS10ZXN0cyIsImV4cCI6NDEwMjQ0NDgwMCwiaXNzIjoic2VjcHJvYmUiLCJzdWIiOiJhbGljZSJ9."

	jwtNoExpirationToken = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJhdWQiOiJzZWNwcm9iZS10ZXN0cyIsImlzcyI6InNlY3Byb2JlIiwic3ViIjoiYWxpY2UifQ.W2pvXaNwhU-xdqGp0jlCbQCDkpZE2UY60DEHf9AwCTU"

	jwtNotYetValidToken = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJhdWQiOiJzZWNwcm9iZS10ZXN0cyIsImV4cCI6NDEwMjQ0NDgwMCwiaXNzIjoic2VjcHJvYmUiLCJuYmYiOjQxMDI0NDQ4MDAsInN1YiI6ImFsaWNlIn0.6cKYuJJpYkiZ04lLzY5orytkLcAZajyRISr-8uAPr8U"

	jwtScopeToken = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJhdWQiOiJzZWNwcm9iZS10ZXN0cyIsImV4cCI6NDEwMjQ0NDgwMCwiaXNzIjoic2VjcHJvYmUiLCJzY29wZSI6InJlYWQiLCJzdWIiOiJhbGljZSJ9.evywRtq4hrrjN6ZQ3X_WXczy8CzLdUhxl-1ttSAhNh4"

	// The audience-list token carries aud as an array with the expected value.
	jwtAudienceListToken = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJhdWQiOlsib3RoZXIiLCJzZWNwcm9iZS10ZXN0cyJdLCJleHAiOjQxMDI0NDQ4MDAsImlzcyI6InNlY3Byb2JlIiwic3ViIjoiYWxpY2UifQ.YZDUuakG5xfJ1UGzSf_tYjx68DO34gNoDeH6brkhGLU"

	// The audience-miss token carries a list that lacks the expected value.
	jwtAudienceMissToken = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJhdWQiOlsib3RoZXIiLCJzZWNvbmQiXSwiZXhwIjo0MTAyNDQ0ODAwLCJpc3MiOiJzZWNwcm9iZSIsInN1YiI6ImFsaWNlIn0.MAm2F1iEjFCJhSVNTr9ZN9ZEp9D-_aGjCmupyDS74_s"

	// The exp-string token has a valid signature but expires as a JSON string.
	jwtExpStringToken = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJhdWQiOiJzZWNwcm9iZS10ZXN0cyIsImV4cCI6IjQxMDI0NDQ4MDAiLCJpc3MiOiJzZWNwcm9iZSIsInN1YiI6ImFsaWNlIn0.IUCqIoFXjCUjig5BKka4h4sHWhBLXUNxKUZwQUJANPs"

	// The nbf-string token has a valid signature but nbf as a JSON string.
	jwtNbfStringToken = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJhdWQiOiJzZWNwcm9iZS10ZXN0cyIsImV4cCI6NDEwMjQ0NDgwMCwiaXNzIjoic2VjcHJvYmUiLCJuYmYiOiIxIiwic3ViIjoiYWxpY2UifQ.JkJqeJRs9gxyhQJlFMBDWD0ZpCjw6yvGcjXA9-4Tz88"
)

// Fixed fixtures for the Tier 1 authentication and request-security
// middlewares. All secrets are obvious fakes.
const (
	csrfHMACKey     = "secprobe-csrf-hmac-key-0123456789abcdef"
	csrfStaticToken = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWZF6BbL_VdQxDe5yUcLOGOWlbdlt2ULeorJxW-FacunHA"

	signedURLSecret    = "secprobe-signedurl-secret-0123456789abcdef"
	signedURLOldSecret = "secprobe-signedurl-old-secret-0123456789ab"

	hmacSecret    = "secprobe-hmac-secret-key-0123456789abcdef"
	hmacOldSecret = "secprobe-hmac-old-secret-0123456789abcdef"
)

// Typed context keys for the value middleware routes.
var (
	valueVersionKey = value.NewKey[string]("secprobe.version")
	valueCallKey    = value.NewKey[int]("secprobe.call")
	valuePointerKey = value.NewKey[*string]("secprobe.pointer")
)

// MiddlewareGroups lists the disableable groups exposed by the fixture.
// Framing cases are raw protocol behavior and ordering routes attach their
// middleware unconditionally, so neither is included.
var MiddlewareGroups = []string{
	"cors", "securityheaders", "cache", "requestbodysize", "host", "realip",
	"jwtauth", "idempotency", "csrf", "signedurl", "basicauth", "apikeyauth",
	"hmacauth", "ratelimit", "timeout", "contentencoding", "contenttype",
	"mediatype", "compress", "trailingslash", "etag", "nocache", "requestid",
	"recover", "setheader", "value", "digest", "mtls", "contentcharset",
	"deprecation", "prefer", "reverseproxy", "circuitbreaker",
	"requestlogger", "servertiming", "bulkhead", "loadshed", "tracer",
	"versioning", "sse", "pprof", "openapi", "multipart", "cookies", "defaults",
	"metrics",
}

// Options configures the fixture.
type Options struct {
	// Addr is the HTTP listen address used by Start. It has no effect when the
	// server is used as an http.Handler in tests.
	Addr string

	// DisabledGroups skips the named middleware, which is how the negative
	// control proves that cases catch their own bugs.
	DisabledGroups []string

	// Profiles lists the transport profiles this process serves, reported by
	// /tests/meta. Empty means ["http"].
	Profiles []string
}

// State holds the mutable fixture state that /tests/meta/reset clears.
type State struct {
	store        *resetStore
	variantStore *resetStore

	idemStore *resetIdempotencyStore
	idemCalls counter

	hitCalls               counter
	noStoreCalls           counter
	invalidCalls           counter
	cookieCalls            counter
	varyCalls              counter
	conditionalCalls       counter
	invalidateCalls        counter
	privateCalls           counter
	varyStarCalls          counter
	cookieDefaultCalls     counter
	headCalls              counter
	onlyIfCachedCalls      counter
	requestBypassCalls     counter
	invalidateStatusCalls  counter
	privateAllowedCalls    counter
	authCalls              counter
	authAllowedCalls       counter
	modifiedSinceCalls     counter
	bypassHeaderCalls      counter
	status404Calls         counter
	maxBodyCalls           counter
	excludedCalls          counter
	varyMultiCalls         counter
	invalidateVariantCalls counter
	noCacheResponseCalls   counter
	smaxAgePrecedenceCalls counter
	smaxAgeZeroCalls       counter
	expiresFutureCalls     counter
	expiresPastCalls       counter
	csrfCalls              counter
	jwtStore               *resettableJWTStore
	jwtTokenConfig         jwtauth.Config
	signedURLCalls         counter
	basicAuthCalls         counter
	apiKeyCalls            counter
	hmacCalls              counter
	rateLimitCalls         counter
	timeoutCalls           counter
	encodingCalls          counter
	mediaTypeCalls         counter
	compressCalls          counter
	slashCalls             counter
	etagCalls              counter
	noCacheCalls           counter
	requestIDCalls         counter
	setHeaderCalls         counter
	valueCalls             counter
	recoverCalls           counter
	rateStores             []*resetRateStore
	disabledGroups         []string
	disabledGroupSet       map[string]bool
	profiles               []string
	nonceMu                sync.Mutex
	lastNonce              string
	logSink                *requestLogSink
	breakerResets          []breakerReset
	cacheSWRCalls          counter
	cacheSIECalls          counter
	cacheWindowCalls       counter
	traceSink              *traceSink
	clock                  *testClock
	metricsMu              sync.Mutex
	metricsLanes           map[string]*metricsLane
	routePattern           func(*http.Request) (string, bool)
}

type breakerReset struct {
	breaker *circuitbreaker.Breaker
	keys    []string
}

type counter struct {
	n atomic.Int64
}

func (c *counter) next() int64 { return c.n.Add(1) }
func (c *counter) reset()      { c.n.Store(0) }

// New builds the fixture server. Every call returns an independent server with
// its own cache store and counters.
func New(opts Options) *zh.Server {
	addr := opts.Addr
	if addr == "" {
		addr = DefaultAddr
	}

	profiles := append([]string(nil), opts.Profiles...)
	if len(profiles) == 0 {
		profiles = []string{"http"}
	}
	state := &State{
		store:            newResetStore(),
		variantStore:     newResetStoreWithOptions(cache.MemoryStoreOptions{MaxEntries: cache.DefaultMaxEntries, MaxVariantsPerBaseKey: 1}),
		idemStore:        newResetIdempotencyStore(),
		disabledGroups:   append([]string(nil), opts.DisabledGroups...),
		disabledGroupSet: make(map[string]bool, len(opts.DisabledGroups)),
		profiles:         profiles,
	}
	state.jwtStore = newResettableJWTStore([]byte(jwtSecret), jwtauth.HS256Config{
		Issuer:           "secprobe",
		Audience:         "secprobe-tests",
		ValidateIssuer:   true,
		ValidateAudience: true,
	})
	state.jwtTokenConfig = jwtauth.Config{
		Store:           state.jwtStore,
		CookieOnly:      true,
		AccessTokenTTL:  time.Hour,
		RefreshTokenTTL: 24 * time.Hour,
		Cookie: jwtauth.CookieConfig{
			Enabled:     true,
			Name:        "access_token",
			Path:        "/",
			RefreshName: "refresh_token",
			RefreshPath: "/tests/jwtauth",
		},
	}
	for _, group := range opts.DisabledGroups {
		state.disabledGroupSet[strings.ToLower(strings.TrimSpace(group))] = true
	}

	state.logSink = &requestLogSink{}
	state.traceSink = &traceSink{}
	state.clock = newTestClock()
	app := zh.New(zh.Config{
		HTTP:                      zh.HTTPConfig{Addr: addr},
		DisableBuiltinMiddlewares: true,
		Logger:                    slog.New(&requestLogHandler{sink: state.logSink}),
		StaticCacheControl: func(_ string, fallback bool) string {
			if fallback {
				return "no-cache"
			}
			return "public, max-age=60"
		},
		StaticContentTypes: map[string]string{
			".probe": "application/x-secprobe",
		},
		Extensions: zh.ExtensionsConfig{
			SSEProvider: sse.NewDefaultProvider(),
		},
	})
	state.register(app)
	return app
}

// register wires every fixture route.
func (s *State) register(app *zh.Server) {
	s.registerCore(app)
	s.registerCache(app)
	s.registerAuth(app)
	s.registerTraffic(app)
	s.registerContent(app)
	s.registerObservability(app)
	s.registerConcurrency(app)
	s.registerDefaults(app)
	s.registerVersioning(app)
	s.registerSSE(app)
	s.registerPProf(app)
	s.registerOpenAPI(app)
	s.registerMultipart(app)
	s.registerCookies(app)
	s.registerComposition(app)
	s.registerStatic(app)
	s.registerPagination(app)
	s.registerMetrics(app)
	s.registerBinding(app)
	app.GET("/tests/meta", http.HandlerFunc(s.meta))
	app.GET("/tests/meta/goroutines", http.HandlerFunc(s.goroutines))
	app.POST("/tests/meta/reset", http.HandlerFunc(s.reset))
}

// middleware returns mw unless the group is disabled for the negative control.
func (s *State) middleware(group string, mw zh.MiddlewareFunc) zh.MiddlewareFunc {
	if s.groupDisabled(group) {
		return func(next http.Handler) http.Handler { return next }
	}
	return mw
}

// groupDisabled reports whether a group was disabled at startup.
func (s *State) groupDisabled(group string) bool {
	return s.disabledGroupSet[strings.ToLower(strings.TrimSpace(group))]
}

func (s *State) ok(w http.ResponseWriter, _ *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *State) meta(w http.ResponseWriter, _ *http.Request) {
	disabled := s.disabledGroups
	if disabled == nil {
		disabled = []string{}
	}
	capabilities := append([]string(nil), MiddlewareGroups...)
	capabilities = append(capabilities, "binding", "framing", "ordering", "pagination", "static")
	s.writeJSON(w, http.StatusOK, map[string]any{
		"contract":         1,
		"name":             "zerohttp",
		"framework":        "zerohttp",
		"frameworkVersion": "v2",
		"adapterVersion":   "0.7.0",
		"capabilities":     capabilities,
		"transports":       []string{"http", "raw", "upgrade"},
		"profiles":         s.profiles,
		"errorFormat":      "problem+json",
		"groups":           MiddlewareGroups,
		"disabled":         disabled,
	})
}

// goroutines reports how many goroutines are running, optionally counting
// only stacks that contain the match query parameter. Leak cases use a narrow
// match so idle HTTP connection goroutines do not affect the result.
func (s *State) goroutines(w http.ResponseWriter, r *http.Request) {
	match := r.URL.Query().Get("match")
	runtime.GC()

	size := 1 << 20
	var stack []byte
	for {
		stack = make([]byte, size)
		n := runtime.Stack(stack, true)
		if n < len(stack) {
			stack = stack[:n]
			break
		}
		size *= 2
	}

	total := 0
	matched := 0
	for _, block := range strings.Split(string(stack), "\n\n") {
		if strings.TrimSpace(block) == "" {
			continue
		}
		total++
		if match != "" && strings.Contains(block, match) {
			matched++
		}
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"total":   total,
		"matched": matched,
	})
}

func (s *State) reset(w http.ResponseWriter, _ *http.Request) {
	s.store.Reset()
	s.variantStore.Reset()
	s.logSink.reset()
	s.traceSink.reset()
	s.clock.Reset()
	for _, entry := range s.breakerResets {
		for _, key := range entry.keys {
			entry.breaker.Reset(key)
		}
	}
	s.hitCalls.reset()
	s.noStoreCalls.reset()
	s.invalidCalls.reset()
	s.cookieCalls.reset()
	s.varyCalls.reset()
	s.conditionalCalls.reset()
	s.invalidateCalls.reset()
	s.privateCalls.reset()
	s.varyStarCalls.reset()
	s.cookieDefaultCalls.reset()
	s.headCalls.reset()
	s.onlyIfCachedCalls.reset()
	s.requestBypassCalls.reset()
	s.invalidateStatusCalls.reset()
	s.privateAllowedCalls.reset()
	s.authCalls.reset()
	s.authAllowedCalls.reset()
	s.modifiedSinceCalls.reset()
	s.bypassHeaderCalls.reset()
	s.status404Calls.reset()
	s.maxBodyCalls.reset()
	s.excludedCalls.reset()
	s.varyMultiCalls.reset()
	s.invalidateVariantCalls.reset()
	s.noCacheResponseCalls.reset()
	s.smaxAgePrecedenceCalls.reset()
	s.smaxAgeZeroCalls.reset()
	s.expiresFutureCalls.reset()
	s.expiresPastCalls.reset()
	s.cacheSWRCalls.reset()
	s.cacheSIECalls.reset()
	s.cacheWindowCalls.reset()
	s.csrfCalls.reset()
	s.signedURLCalls.reset()
	s.basicAuthCalls.reset()
	s.apiKeyCalls.reset()
	s.hmacCalls.reset()
	s.rateLimitCalls.reset()
	s.timeoutCalls.reset()
	s.encodingCalls.reset()
	s.mediaTypeCalls.reset()
	s.compressCalls.reset()
	s.slashCalls.reset()
	s.etagCalls.reset()
	s.noCacheCalls.reset()
	s.requestIDCalls.reset()
	s.setHeaderCalls.reset()
	s.valueCalls.reset()
	s.recoverCalls.reset()
	for _, store := range s.rateStores {
		store.Reset()
	}
	s.idemCalls.reset()
	s.idemStore.Reset()
	s.jwtStore.Reset()
	s.nonceMu.Lock()
	s.lastNonce = ""
	s.nonceMu.Unlock()
	s.metricsMu.Lock()
	s.metricsLanes = nil
	s.metricsMu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (s *State) writeJSON(w http.ResponseWriter, status int, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
