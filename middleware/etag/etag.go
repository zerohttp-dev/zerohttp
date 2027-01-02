package etag

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/internal/conditional"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/metrics"
)

// New creates an ETag middleware with the provided configuration
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("etag.New", cfg); ok {
		c = user.withDefaults()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "etag")

	if c.MaxBufferSize != nil && *c.MaxBufferSize < 0 {
		panic("etag: MaxBufferSize must not be negative")
	}

	if c.Algorithm != FNV && c.Algorithm != MD5 {
		c.Algorithm = DefaultConfig().Algorithm
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			if c.ExcludedFunc != nil && c.ExcludedFunc(r) {
				next.ServeHTTP(w, r)
				return
			}

			// Only GET and HEAD are buffered and validated here. A conditional
			// write cannot be checked against the representation it is about to
			// replace, so unsafe methods must enforce If-Match in the handler
			// before mutating state.
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				next.ServeHTTP(w, r)
				return
			}

			// A precomputed validator is known before the handler runs, so the
			// response can stream and conditional requests can be answered
			// without calling the handler or buffering the body.
			configuredWeak := c.Weak != nil && *c.Weak
			forcedWeak := mwutil.CompressionActive(r.Context()) && r.Header.Get(httpx.HeaderRange) == ""
			weak := configuredWeak || forcedWeak
			ownerConfig := mwutil.ETagOwnerConfig{
				MaxBufferSize:    *c.MaxBufferSize,
				SkipStatusCodes:  c.SkipStatusCodes,
				SkipContentTypes: c.SkipContentTypes,
				Algorithm:        string(c.Algorithm),
				Weak:             configuredWeak,
				ForcedWeak:       forcedWeak,
			}
			if c.Validator != nil {
				if tag, ok := c.Validator(r); ok {
					if forcedWeak && !strings.HasPrefix(tag, "W/") {
						tag = "W/" + tag
					}
					precomputed := ownerConfig
					precomputed.Precomputed = true
					r = r.WithContext(mwutil.WithETagOwner(r.Context(), mwutil.NewETagOwner(precomputed)))
					for _, name := range c.Vary {
						addVary(w.Header(), name)
					}
					if applyPrecomputed(w, r, tag, reg) {
						return
					}
					metrics.CounterInc(r.Context(), reg.Counter("etag_requests_total", "result").WithLabelValues("miss"))
					next.ServeHTTP(w, r)
					return
				}
			}

			owner := mwutil.NewETagOwner(ownerConfig)
			r = r.WithContext(mwutil.WithETagOwner(r.Context(), owner))
			capture := mwutil.NewHeadBodyCapture()
			capture.SetActive(r.Method == http.MethodHead)
			r = r.WithContext(mwutil.WithHeadBodyCapture(r.Context(), capture))
			ewConfig := c
			if weak {
				ewConfig.Weak = new(true)
			}
			ew := newETagResponseWriter(w, ewConfig, r, reg)
			defer ew.release()

			next.ServeHTTP(ew, r)

			ew.finalize()
		})
	}
}

// applyPrecomputed sets a precomputed validator and evaluates the request's
// preconditions against it. It reports whether the response is complete.
func applyPrecomputed(w http.ResponseWriter, r *http.Request, tag string, reg metrics.Registry) bool {
	w.Header().Set(httpx.HeaderETag, tag)

	// If-Match uses the strong comparison required by RFC 9110, so a weak tag
	// never satisfies it. If-Match: * matches any existing representation.
	if ifMatch := r.Header.Get(httpx.HeaderIfMatch); ifMatch != "" && ifMatch != "*" &&
		!conditional.StrongMatch(ifMatch, tag) {
		metrics.CounterInc(r.Context(), reg.Counter("etag_requests_total", "result").WithLabelValues("miss"))
		w.WriteHeader(http.StatusPreconditionFailed)
		return true
	}

	// If-Unmodified-Since takes precedence over If-None-Match when no
	// If-Match is present, but the response date is not known before the
	// handler runs. Leave those requests to the handler or static ServeContent
	// so a stale date can produce 412 instead of a premature 304.
	unmodifiedSinceApplies := r.Header.Get(httpx.HeaderIfMatch) == "" &&
		conditional.DateValue(r.Header.Values(httpx.HeaderIfUnmodifiedSince)) != ""
	if !unmodifiedSinceApplies &&
		conditional.ETagMatches(r.Header.Get(httpx.HeaderIfNoneMatch), tag) {
		metrics.CounterInc(r.Context(), reg.Counter("etag_requests_total", "result").WithLabelValues("hit"))
		w.WriteHeader(http.StatusNotModified)
		return true
	}

	return false
}

// addVary adds name to the Vary header unless an equivalent field name is
// already present.
func addVary(h http.Header, name string) {
	if name == "" {
		return
	}
	for _, value := range h.Values(httpx.HeaderVary) {
		for existing := range strings.SplitSeq(value, ",") {
			if strings.EqualFold(strings.TrimSpace(existing), name) {
				return
			}
		}
	}
	h.Add(httpx.HeaderVary, name)
}

// GenerateFromFile generates an etag for a file based on its modification time and size.
// This is much more efficient than hashing the file content, especially for large files.
// The format is: W/"mtime-size" (weak etag) or "mtime-size" (strong etag)
// Example: W/"1709999999-1024"
//
// Usage:
//
//	file, _ := os.Open("largefile.zip")
//	stat, _ := file.Stat()
//	etag := etag.GenerateFromFile(stat.ModTime().Unix(), stat.Size(), true) // weak ETag
//	w.Header().Set(httpx.HeaderETag, etag)
func GenerateFromFile(modTime int64, size int64, weak bool) string {
	tag := strconv.FormatInt(modTime, 10) + "-" + strconv.FormatInt(size, 10)
	if weak {
		return `W/"` + tag + `"`
	}
	return `"` + tag + `"`
}

// GenerateFromFileInfo generates an etag from fs.FileInfo or os.FileInfo.
// This helper handles both interface types properly.
//
// Usage:
//
//	file, _ := os.Open("largefile.zip")
//	stat, _ := file.Stat()
//	etag := etag.GenerateFromFileInfo(stat, true)
//	w.Header().Set(httpx.HeaderETag, etag)
func GenerateFromFileInfo(info interface {
	ModTime() time.Time
	Size() int64
}, weak bool,
) string {
	return GenerateFromFile(info.ModTime().Unix(), info.Size(), weak)
}

// Parse extracts the hash value from an etag, handling weak ETags
// Returns the hash value and a boolean indicating if it was a weak etag
// Example: Parse(`W/"abc123"`) returns ("abc123", true)
// Example: Parse(`"abc123"`) returns ("abc123", false)
func Parse(etag string) (string, bool) {
	if strings.HasPrefix(etag, `W/"`) && strings.HasSuffix(etag, `"`) {
		return etag[3 : len(etag)-1], true
	}
	if strings.HasPrefix(etag, `"`) && strings.HasSuffix(etag, `"`) {
		return etag[1 : len(etag)-1], false
	}
	return etag, false
}

// ServeContentWithETag serves content with automatic etag support.
// It handles If-None-Match and If-Range headers properly.
// Similar to http.ServeContent but with our etag generation logic.
func ServeContentWithETag(w http.ResponseWriter, r *http.Request, modTime int64, content io.ReadSeeker) {
	if content == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	var size int64
	if seeker, ok := content.(io.Seeker); ok {
		end, err := seeker.Seek(0, io.SeekEnd)
		if err == nil {
			size = end
			_, _ = seeker.Seek(0, io.SeekStart)
		}
	}

	etag := GenerateFromFile(modTime, size, true)

	if ifNoneMatch := r.Header.Get(httpx.HeaderIfNoneMatch); ifNoneMatch != "" {
		if Matches(ifNoneMatch, etag) {
			w.Header().Set(httpx.HeaderETag, etag)
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}

	w.Header().Set(httpx.HeaderETag, etag)

	// Serve content using http.ServeContent which handles Range requests
	// We need to convert int64 modTime to time.Time
	http.ServeContent(w, r, "", time.Unix(modTime, 0), content)
}

// Matches checks if the provided etag matches any in the If-None-Match header
func Matches(ifNoneMatch, etag string) bool {
	return conditional.ETagMatches(ifNoneMatch, etag)
}
