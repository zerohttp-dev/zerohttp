package etag

import (
	"context"
	"crypto/md5" //nolint:gosec // MD5 ETags are an explicit opt-in algorithm
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"hash/fnv"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/internal/conditional"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/metrics"
)

var (
	// hashPool pools hash instances to reduce allocations
	fnvHashPool = sync.Pool{
		New: func() any {
			return fnv.New64a()
		},
	}

	md5HashPool = sync.Pool{
		New: func() any {
			return md5.New() //nolint:gosec // MD5 ETags are an explicit opt-in algorithm
		},
	}
)

// etagResponseWriter wraps http.ResponseWriter to capture response body for New generation
type etagResponseWriter struct {
	*rwutil.ResponseBuffer
	config            Config
	hash              hash.Hash
	skipETag          bool
	isHeadRequest     bool
	ifNoneMatch       string
	ifMatch           string
	ifModifiedSince   string
	ifUnmodifiedSince string
	ifRange           string
	rangeHeader       string
	contentEncoding   string
	staticETag        string
	owner             *mwutil.ETagOwner
	headCapture       *mwutil.HeadBodyCapture
	discardBody       bool
	reg               metrics.Registry
	ctx               context.Context
	etagGenerated     bool
	finalized         bool
	mu                sync.Mutex // protects buffer and state fields
}

// newETagResponseWriter creates a new etagResponseWriter
func newETagResponseWriter(w http.ResponseWriter, cfg Config, r *http.Request, reg metrics.Registry) *etagResponseWriter {
	owner, _ := mwutil.ETagOwnerFromContext(r.Context())
	return &etagResponseWriter{
		ResponseBuffer:    rwutil.NewResponseBuffer(w, *cfg.MaxBufferSize),
		config:            cfg,
		isHeadRequest:     r.Method == http.MethodHead,
		ifNoneMatch:       r.Header.Get(httpx.HeaderIfNoneMatch),
		ifMatch:           r.Header.Get(httpx.HeaderIfMatch),
		ifModifiedSince:   singleDateHeader(r.Header, httpx.HeaderIfModifiedSince),
		ifUnmodifiedSince: singleDateHeader(r.Header, httpx.HeaderIfUnmodifiedSince),
		ifRange:           r.Header.Get(httpx.HeaderIfRange),
		rangeHeader:       r.Header.Get(httpx.HeaderRange),
		owner:             owner,
		headCapture:       mwutil.HeadBodyCaptureFromContext(r.Context()),
		reg:               reg,
		ctx:               r.Context(),
	}
}

// disableHeadCapture stops inner middleware from delivering HEAD body bytes
// once this writer can no longer use them for validation.
func (ew *etagResponseWriter) disableHeadCapture() {
	ew.headCapture.SetActive(false)
}

// singleDateHeader returns a date conditional header only when it appears as
// one field line. RFC 9110 requires ignoring duplicate or list-valued date
// conditionals.
func singleDateHeader(h http.Header, name string) string {
	return conditional.DateValue(h.Values(name))
}

// release returns the hash to its pool
func (ew *etagResponseWriter) release() {
	if ew.hash != nil {
		ew.hash.Reset()
		switch ew.config.Algorithm {
		case FNV:
			fnvHashPool.Put(ew.hash)
		case MD5:
			md5HashPool.Put(ew.hash)
		}
	}
}

// writeHeaderLocked captures the status code and checks if New generation should be skipped.
// Caller must hold ew.mu.
func (ew *etagResponseWriter) writeHeaderLocked(status int) {
	if rwutil.IsInformational(status) {
		ew.ResponseBuffer.WriteHeader(status)
		return
	}
	if ew.HasWritten {
		return
	}
	ew.ResponseBuffer.WriteHeader(status)
	if ew.staticETag == "" && ew.owner != nil {
		ew.staticETag = ew.owner.TakeStaticValidator()
	}

	if _, skip := ew.config.SkipStatusCodes[status]; skip {
		ew.skipETag = true
	}

	if ew.ResponseWriter.Header().Get(httpx.HeaderETag) != "" && ew.staticETag == "" {
		ew.skipETag = true
	}

	cacheControl := ew.ResponseWriter.Header().Get(httpx.HeaderCacheControl)
	if strings.Contains(cacheControl, httpx.CacheControlNoStore) {
		ew.skipETag = true
	}

	contentType := ew.ResponseWriter.Header().Get(httpx.HeaderContentType)
	if contentType != "" {
		// Strip charset suffix
		if idx := strings.Index(contentType, ";"); idx != -1 {
			contentType = strings.TrimSpace(contentType[:idx])
		}
		if _, skip := ew.config.SkipContentTypes[contentType]; skip {
			ew.skipETag = true
		}
	}

	if strings.Contains(ew.ResponseWriter.Header().Get(httpx.HeaderTransferEncoding), httpx.TransferEncodingChunked) {
		ew.skipETag = true
	}

	ew.contentEncoding = ew.ResponseWriter.Header().Get(httpx.HeaderContentEncoding)

	if !ew.skipETag && status == http.StatusOK && ew.staticETag != "" {
		ew.streamStaticLocked()
		return
	}

	if ew.skipETag {
		ew.disableHeadCapture()
		if code := ew.datePreconditionStatus(); code != 0 {
			ew.commitPrecondition(code, "")
			return
		}
		if !ew.HeaderWritten {
			ew.CommitHeader()
			ew.Buffering = false
		}
	}
}

// streamStaticLocked commits a static file response with a validator known
// from the file metadata. Identity and unencoded HEAD responses share the
// file validator; encoded responses derive a distinct validator from the file
// validator and content coding so GET and HEAD agree without buffering.
// Caller must hold ew.mu.
func (ew *etagResponseWriter) streamStaticLocked() {
	ew.disableHeadCapture()
	etag := ew.staticETagForCoding()
	ew.etagGenerated = true
	if code := ew.preconditionStatus(etag); code != 0 {
		ew.commitPrecondition(code, etag)
		return
	}

	ew.ResponseWriter.Header().Set(httpx.HeaderETag, etag)
	if ew.ResponseWriter.Header().Get(httpx.HeaderAcceptRanges) == "" {
		ew.ResponseWriter.Header().Set(httpx.HeaderAcceptRanges, "bytes")
	}
	ew.skipETag = true
	ew.finalized = true
	ew.Buffering = false
	ew.CommitHeader()
	ew.recordMetrics(http.StatusOK)
}

// WriteHeader captures the status code and checks if New generation should be skipped
func (ew *etagResponseWriter) WriteHeader(status int) {
	ew.mu.Lock()
	defer ew.mu.Unlock()
	ew.writeHeaderLocked(status)
}

// writeLocked captures the response body for New generation.
// Caller must hold ew.mu.
var errBodyDiscarded = errors.New("etag: response body discarded after precondition")

func (ew *etagResponseWriter) writeLocked(p []byte) (int, error) {
	if ew.discardBody {
		// Stop body-producing handlers such as ServeContent from reading the
		// complete representation after a 304 or 412 has been decided.
		return 0, errBodyDiscarded
	}
	if ew.Buffering && !ew.skipETag && ew.MaxBodySize > 0 &&
		int64(ew.Buf.Len()+len(p)) > ew.MaxBodySize {
		if code := ew.datePreconditionStatus(); code != 0 {
			ew.commitPrecondition(code, "")
			return len(p), nil
		}
		if ew.isHeadRequest {
			// A HEAD response must never write the overflowed body to the
			// client, and the partial representation cannot produce a validator.
			ew.skipETag = true
			ew.disableHeadCapture()
			ew.Buf.Reset()
			ew.Buffering = false
			if !ew.HeaderWritten {
				ew.CommitHeader()
			}
			return len(p), nil
		}
	}
	if ew.skipETag {
		ew.Buffering = false
		ew.disableHeadCapture()
		if ew.isHeadRequest {
			return len(p), nil
		}
	}
	n, err := ew.ResponseBuffer.Write(p)
	if !ew.Buffering {
		// ResponseBuffer switches to pass-through once MaxBufferSize is
		// exceeded; the partial representation cannot produce a validator.
		ew.skipETag = true
		ew.disableHeadCapture()
	}
	return n, err
}

// Write captures the response body for New generation
func (ew *etagResponseWriter) Write(p []byte) (int, error) {
	ew.mu.Lock()

	if !ew.HasWritten {
		ew.writeHeaderLocked(http.StatusOK)
	}

	n, err := ew.writeLocked(p)
	ew.mu.Unlock()
	return n, err
}

// ReadFrom implements io.ReaderFrom by routing through Write so buffered and
// skipETag flows behave the same as direct writes.
func (ew *etagResponseWriter) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{ew}, r)
}

// generateETag generates the New from the buffered content.
// Content-encoding aware: includes encoding in the hash to prevent cache
// poisoning. A bodyless HEAD response cannot provide a content validator, so
// it gets a weak validator derived from the response metadata instead.
func (ew *etagResponseWriter) generateETag() string {
	hasBody := ew.Buf.Len() > 0
	if !hasBody && !ew.isHeadRequest {
		return ""
	}

	if ew.config.Algorithm == FNV {
		ew.hash = fnvHashPool.Get().(hash.Hash64)
	} else {
		ew.hash = md5HashPool.Get().(hash.Hash)
	}

	ew.hash.Reset()

	weak := ew.config.Weak != nil && *ew.config.Weak
	if hasBody {
		_, _ = ew.hash.Write(ew.Buf.Bytes())

		// Include content encoding in the hash for content-encoding aware ETags
		// This prevents cache poisoning where the same ETag is returned for
		// both compressed and uncompressed content
		if ew.contentEncoding != "" {
			_, _ = ew.hash.Write([]byte(ew.contentEncoding))
		}
	} else {
		// HEAD handlers that do not write the GET body cannot produce a
		// content validator. Metadata is only an approximation, so the result
		// is always weak.
		weak = true
		ew.hashMetadata()
	}

	return ew.formatHash(weak)
}

// staticETagForCoding returns the validator for a static response. Identity
// responses use the file validator; encoded responses derive a distinct
// validator from it and the content coding so GET and HEAD agree.
func (ew *etagResponseWriter) staticETagForCoding() string {
	if ew.contentEncoding == "" {
		return ew.applyWeak(ew.staticETag)
	}
	return mwutil.StaticCodingETag(ew.staticETag, ew.contentEncoding, string(ew.config.Algorithm))
}

// formatHash encodes the current hash in the configured ETag format.
func (ew *etagResponseWriter) formatHash(weak bool) string {
	var hashStr string
	if ew.config.Algorithm == FNV {
		hashStr = strconv.FormatUint(ew.hash.(hash.Hash64).Sum64(), 16)
	} else {
		hashStr = hex.EncodeToString(ew.hash.Sum(nil))
	}
	if weak {
		return `W/"` + hashStr + `"`
	}
	return `"` + hashStr + `"`
}

// hashMetadata feeds the representation metadata into the current hash.
func (ew *etagResponseWriter) hashMetadata() {
	h := ew.Header()
	for _, part := range []string{
		strconv.Itoa(ew.Status),
		h.Get(httpx.HeaderContentType),
		h.Get(httpx.HeaderContentLength),
		h.Get(httpx.HeaderLastModified),
		h.Get(httpx.HeaderContentEncoding),
	} {
		_, _ = ew.hash.Write([]byte(part))
		_, _ = ew.hash.Write([]byte{0})
	}
}

// lastModified returns the parsed Last-Modified response header when present.
func (ew *etagResponseWriter) lastModified() (time.Time, bool) {
	value := ew.Header().Get(httpx.HeaderLastModified)
	if value == "" {
		return time.Time{}, false
	}
	t, err := http.ParseTime(value)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// applyWeak applies the configured weak-validator setting to a tag.
func (ew *etagResponseWriter) applyWeak(tag string) string {
	if ew.config.Weak != nil && *ew.config.Weak && !strings.HasPrefix(tag, "W/") {
		return "W/" + tag
	}
	return tag
}

// evaluatePreconditions reports whether conditional evaluation applies to
// the response. Error and redirect responses keep their status and body.
func (ew *etagResponseWriter) evaluatePreconditions() bool {
	status := ew.Status
	return status >= http.StatusOK && status < http.StatusMultipleChoices &&
		status != http.StatusNoContent && status != http.StatusResetContent &&
		status != http.StatusPartialContent
}

// preconditionStatus evaluates entity-tag and date preconditions in RFC 9110
// precedence order and returns 0 to proceed, 304, or 412.
func (ew *etagResponseWriter) preconditionStatus(etag string) int {
	if !ew.evaluatePreconditions() {
		return 0
	}
	if ew.ifMatch != "" {
		if ew.ifMatch != "*" && !conditional.StrongMatch(ew.ifMatch, etag) {
			return http.StatusPreconditionFailed
		}
	} else if ew.ifUnmodifiedSince != "" {
		if since, err := http.ParseTime(ew.ifUnmodifiedSince); err == nil {
			if lm, ok := ew.lastModified(); ok && lm.After(since) {
				return http.StatusPreconditionFailed
			}
		}
	}

	if ew.ifNoneMatch != "" {
		if conditional.ETagMatches(ew.ifNoneMatch, etag) {
			return http.StatusNotModified
		}
	} else if ew.ifModifiedSince != "" {
		if since, err := http.ParseTime(ew.ifModifiedSince); err == nil {
			if lm, ok := ew.lastModified(); ok && !lm.After(since) {
				return http.StatusNotModified
			}
		}
	}
	return 0
}

// datePreconditionStatus evaluates date preconditions when no entity-tag
// validator is available, honoring entity-tag precedence.
func (ew *etagResponseWriter) datePreconditionStatus() int {
	if !ew.evaluatePreconditions() {
		return 0
	}
	if ew.ifMatch == "" && ew.ifUnmodifiedSince != "" {
		if since, err := http.ParseTime(ew.ifUnmodifiedSince); err == nil {
			if lm, ok := ew.lastModified(); ok && lm.After(since) {
				return http.StatusPreconditionFailed
			}
		}
	}
	if ew.ifNoneMatch == "" && ew.ifModifiedSince != "" {
		if since, err := http.ParseTime(ew.ifModifiedSince); err == nil {
			if lm, ok := ew.lastModified(); ok && !lm.After(since) {
				return http.StatusNotModified
			}
		}
	}
	return 0
}

// ifRangeSatisfied reports whether the If-Range validator allows serving the
// requested range. An entity tag must match strongly. A date must be equal to
// or later than the response's Last-Modified date.
func (ew *etagResponseWriter) ifRangeSatisfied(etag string) bool {
	if ew.ifRange == "" {
		return true
	}
	if strings.HasPrefix(ew.ifRange, "W/") {
		return false
	}
	if strings.HasPrefix(ew.ifRange, `"`) {
		return conditional.StrongMatch(ew.ifRange, etag)
	}

	ifRangeTime, err := http.ParseTime(ew.ifRange)
	if err != nil {
		return false
	}
	lastModified, err := http.ParseTime(ew.ResponseWriter.Header().Get(httpx.HeaderLastModified))
	if err != nil {
		return false
	}
	return !lastModified.After(ifRangeTime)
}

// Flush implements http.Flusher. Streaming cannot produce a content validator
// for the complete representation, so a flush commits the response without an
// ETag instead of hashing only the bytes seen so far.
func (ew *etagResponseWriter) Flush() {
	ew.mu.Lock()
	if !ew.HeaderWritten {
		if !ew.HasWritten {
			ew.ResponseBuffer.WriteHeader(http.StatusOK)
		}
		if code := ew.datePreconditionStatus(); code != 0 {
			ew.commitPrecondition(code, "")
		} else {
			ew.skipETag = true
			ew.disableHeadCapture()
			ew.finalized = true
			if ew.isHeadRequest {
				ew.Buf.Reset()
			}
			ew.Commit()
		}
	}
	ew.mu.Unlock()

	if f, ok := ew.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// finalizeLocked processes the buffered response, generates New, and writes the response.
// Caller must hold ew.mu.
func (ew *etagResponseWriter) finalizeLocked() {
	if ew.skipETag || ew.finalized {
		ew.disableHeadCapture()
		return
	}
	ew.finalized = true
	defer ew.disableHeadCapture()

	if ew.staticETag == "" && ew.owner != nil {
		ew.staticETag = ew.owner.TakeStaticValidator()
	}

	// Refresh content encoding from the actual response headers.
	// This is needed because downstream middleware (e.g., Compress) may have
	// set Content-Encoding after we initially captured it in writeHeaderLocked.
	ew.contentEncoding = ew.ResponseWriter.Header().Get(httpx.HeaderContentEncoding)

	etag := ""
	if ew.staticETag != "" {
		etag = ew.staticETagForCoding()
	} else {
		etag = ew.generateETag()
	}

	if etag != "" {
		ew.etagGenerated = true

		if code := ew.preconditionStatus(etag); code != 0 {
			ew.commitPrecondition(code, etag)
			return
		}

		ew.ResponseWriter.Header().Set(httpx.HeaderETag, etag)
	} else if code := ew.datePreconditionStatus(); code != 0 {
		ew.commitPrecondition(code, "")
		return
	}

	if ew.Status == http.StatusOK && ew.Buf.Len() > 0 &&
		ew.ResponseWriter.Header().Get(httpx.HeaderAcceptRanges) == "" {
		ew.ResponseWriter.Header().Set(httpx.HeaderAcceptRanges, "bytes")
	}

	if etag != "" && ew.applyRange(etag) {
		return
	}

	if ew.isHeadRequest {
		ew.Buf.Reset()
	}
	ew.Commit()
	ew.recordMetrics(ew.Status)
}

// commitPrecondition turns the buffered response into a 304 or 412 response.
// Caller must hold ew.mu.
func (ew *etagResponseWriter) commitPrecondition(code int, etag string) {
	if etag != "" {
		ew.ResponseWriter.Header().Set(httpx.HeaderETag, etag)
	}
	ew.disableHeadCapture()
	switch code {
	case http.StatusPreconditionFailed:
		// The 412 response has no body, so representation headers from the
		// handler's buffered response must not survive.
		clearPreconditionHeaders(ew.Header())
	case http.StatusNotModified:
		ew.clearNotModifiedHeaders()
	}
	ew.Buf.Reset()
	ew.Status = code
	ew.discardBody = true
	ew.skipETag = true
	ew.finalized = true
	ew.Buffering = false
	if !ew.HeaderWritten {
		ew.CommitHeader()
	}
	ew.recordMetrics(code)
}

// finalize processes the buffered response, generates New, and writes the response
func (ew *etagResponseWriter) finalize() {
	ew.mu.Lock()
	defer ew.mu.Unlock()
	ew.finalizeLocked()
}

func clearPreconditionHeaders(h http.Header) {
	h.Del(httpx.HeaderContentType)
	h.Del(httpx.HeaderContentLength)
	h.Del(httpx.HeaderContentEncoding)
}

// clearNotModifiedHeaders removes representation framing from a 304 while
// retaining Content-Type when an outer compression middleware still needs it
// to classify the response and add Vary.
func (ew *etagResponseWriter) clearNotModifiedHeaders() {
	h := ew.Header()
	h.Del(httpx.HeaderContentLength)
	h.Del(httpx.HeaderContentEncoding)
	if !mwutil.CompressionActive(ew.ctx) {
		h.Del(httpx.HeaderContentType)
	}
}

// recordMetrics records New metrics
func (ew *etagResponseWriter) recordMetrics(status int) {
	if ew.reg == nil {
		return
	}

	if ew.etagGenerated {
		metrics.CounterInc(ew.ctx, ew.reg.Counter("etag_generated_total"))
	}

	result := "miss"
	if status == http.StatusNotModified {
		result = "hit"
	}
	metrics.CounterInc(ew.ctx, ew.reg.Counter("etag_requests_total", "result").WithLabelValues(result))
}

// applyRange serves a single byte range when one was requested and If-Range
// allows the range to be applied. It reports whether the response is complete.
func (ew *etagResponseWriter) applyRange(etag string) bool {
	if ew.rangeHeader == "" || ew.Buf.Len() == 0 || ew.Status != http.StatusOK {
		return false
	}
	if ew.ResponseWriter.Header().Get(httpx.HeaderContentEncoding) != "" {
		// Byte ranges describe the identity representation and cannot slice
		// already encoded bytes.
		return false
	}
	if !ew.ifRangeSatisfied(etag) {
		return false
	}

	unit, spec, ok := strings.Cut(strings.TrimSpace(ew.rangeHeader), "=")
	if !ok || !strings.EqualFold(strings.TrimSpace(unit), "bytes") {
		return false
	}
	spec = strings.TrimSpace(spec)
	if spec == "" || strings.Contains(spec, ",") {
		// Multiple ranges are not supported; a full 200 response is allowed.
		return false
	}

	size := ew.Buf.Len()
	start, end, valid, satisfiable := parseByteRange(spec, size)
	if !valid {
		// Malformed ranges are ignored and the full representation is sent.
		return false
	}
	if !satisfiable {
		ew.ResponseWriter.Header().Set(httpx.HeaderContentRange, fmt.Sprintf("bytes */%d", size))
		ew.ResponseWriter.Header().Del(httpx.HeaderContentLength)
		ew.Buf.Reset()
		if !ew.HeaderWritten {
			ew.Status = http.StatusRequestedRangeNotSatisfiable
			ew.CommitHeader()
		}
		ew.recordMetrics(http.StatusRequestedRangeNotSatisfiable)
		return true
	}

	ew.ResponseWriter.Header().Set(httpx.HeaderContentRange, fmt.Sprintf("bytes %d-%d/%d", start, end, size))
	ew.ResponseWriter.Header().Set(httpx.HeaderContentLength, strconv.Itoa(end-start+1))
	if !ew.isHeadRequest {
		slice := ew.Buf.Bytes()[start : end+1]
		ew.Buf.Reset()
		_, _ = ew.Buf.Write(slice)
	} else {
		ew.Buf.Reset()
	}
	if !ew.HeaderWritten {
		ew.Status = http.StatusPartialContent
	}
	ew.Commit()
	ew.recordMetrics(http.StatusPartialContent)
	return true
}

// parseByteRange parses one byte-range-spec. valid is false when the syntax is
// malformed and the range should be ignored. satisfiable is false when the
// range is syntactically valid but cannot be served.
func parseByteRange(spec string, size int) (start, end int, valid, satisfiable bool) {
	first, last, ok := strings.Cut(spec, "-")
	if !ok {
		return 0, 0, false, false
	}
	first = strings.TrimSpace(first)
	last = strings.TrimSpace(last)

	if first == "" {
		suffix, err := strconv.Atoi(last)
		if err != nil || suffix < 0 {
			return 0, 0, false, false
		}
		if suffix == 0 || size == 0 {
			return 0, 0, true, false
		}
		if suffix >= size {
			return 0, size - 1, true, true
		}
		return size - suffix, size - 1, true, true
	}

	firstPos, err := strconv.Atoi(first)
	if err != nil || firstPos < 0 {
		return 0, 0, false, false
	}
	if last == "" {
		if size == 0 || firstPos >= size {
			return 0, 0, true, false
		}
		return firstPos, size - 1, true, true
	}

	lastPos, err := strconv.Atoi(last)
	if err != nil || lastPos < 0 {
		return 0, 0, false, false
	}
	if size == 0 || firstPos >= size || lastPos < firstPos {
		return 0, 0, true, false
	}
	if lastPos >= size {
		lastPos = size - 1
	}
	return firstPos, lastPos, true, true
}
