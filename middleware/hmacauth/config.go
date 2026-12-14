package hmacauth

import (
	"net/http"
	"slices"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

// HashAlgorithm represents the supported HMAC hash algorithms
type HashAlgorithm string

const (
	SHA256 HashAlgorithm = "SHA256"
	SHA384 HashAlgorithm = "SHA384"
	SHA512 HashAlgorithm = "SHA512"
)

// DefaultMaxPresignLifetime is the default upper bound on how far in the
// future a presigned URL may expire.
const DefaultMaxPresignLifetime = 7 * 24 * time.Hour

// valid reports whether a is a supported HMAC hash algorithm.
func (a HashAlgorithm) valid() bool {
	switch a {
	case SHA256, SHA384, SHA512:
		return true
	default:
		return false
	}
}

// Config configures HMAC request signing authentication
type Config struct {
	// CredentialStore retrieves the secret key(s) for a given access key ID.
	// Returns a slice of valid secrets - multiple secrets enable key rotation.
	// During rotation, both old and new keys can be valid simultaneously.
	// Return nil or empty slice if access key ID is not found.
	// REQUIRED.
	CredentialStore func(accessKeyID string) []string

	// Algorithm is the HMAC hash algorithm to use.
	// Default: SHA256
	Algorithm HashAlgorithm

	// MaxSkew is the maximum allowed time difference between request timestamp
	// and server time. Used for replay attack protection.
	//
	// The timestamp window is the only built-in replay protection: a request
	// captured and replayed within MaxSkew + ClockSkewGrace is accepted. When
	// replays must be rejected, keep the window small and add a shared nonce
	// store at the application layer.
	// Default: 5 minutes
	MaxSkew time.Duration

	// ClockSkewGrace adds extra tolerance for clock skew between client and server.
	// Default: 1 minute
	ClockSkewGrace time.Duration

	// RequiredHeaders are headers that must be present and included in signature.
	// Default: ["host", "x-timestamp"]
	RequiredHeaders []string

	// OptionalHeaders are headers that must be covered by the signature when
	// the request includes them. A request that sends one of these headers
	// without listing it in SignedHeaders is rejected. Set to an empty slice to
	// disable the check.
	// Default: ["content-type"]
	OptionalHeaders []string

	// ExcludedPaths are paths that skip HMAC validation.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where HMAC validation is explicitly applied.
	// If set, HMAC validation will only occur for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, HMAC validation applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string

	// ErrorHandler is called when HMAC validation fails.
	// Default: Returns 401 Unauthorized with RFC 9457 Problem Details
	ErrorHandler http.HandlerFunc

	// AuthHeaderName is the header containing the authorization.
	// Default: "Authorization"
	AuthHeaderName string

	// TimestampHeader is the header containing the request timestamp.
	// Must be ISO8601 format (e.g., 2026-03-07T12:00:00Z).
	// Default: "X-Timestamp"
	TimestampHeader string

	// VersionHeader is the request header that selects a negotiated API
	// version, matching versioning.Config.Header. A header-authenticated
	// request that carries it must list it in SignedHeaders; the Signer does
	// so automatically, and the verifier rejects a request that selects a
	// version without covering it, so a proxy cannot switch the negotiated
	// version without invalidating the signature. The Accept header is bound
	// the same way by the Signer. Presigned URLs do not bind either selector.
	// An empty value uses the default.
	// Default: "API-Version"
	VersionHeader string

	// AllowUnsignedPayload allows requests without body signature for streaming.
	// When true, body hash is set to "UNSIGNED-PAYLOAD" and not verified.
	// Default: false
	AllowUnsignedPayload bool

	// AllowPresignedURLs allows authentication via query string parameters.
	// When true, the middleware will check for HMAC parameters in the URL query
	// (X-HMAC-Algorithm, X-HMAC-Credential, X-HMAC-SignedHeaders, X-HMAC-Signature)
	// as an alternative to the Authorization header. This is useful for pre-signed URLs.
	// After successful validation the four parameters are removed from
	// r.URL.RawQuery, which re-encodes the remaining query.
	// Default: false
	AllowPresignedURLs bool

	// MaxPresignLifetime bounds how far in the future a presigned URL may
	// expire. A URL whose expiry is beyond this limit is rejected, so a
	// presigned URL cannot be issued with an effectively permanent lifetime.
	// The check uses the remaining lifetime at verification time. Zero uses
	// the default; a negative value panics.
	// Default: 7 days
	MaxPresignLifetime time.Duration

	// AuditLogger is called for every HMAC authentication attempt.
	// Use this for logging auth successes and failures to a security log.
	// Default: nil (no audit logging)
	AuditLogger AuditLogger

	// MaxBodySize is the maximum body size in bytes that will be read for computing
	// the body hash. Requests with bodies larger than this will be rejected with
	// 413 Payload Too Large unless AllowUnsignedPayload is true. A zero value
	// uses the default; a negative value panics.
	//
	// The body must be buffered to verify its hash before the request is
	// authenticated, so this limit also bounds the per-request pre-auth memory.
	// Set it to the smallest size the API accepts.
	// Default: 10MB
	MaxBodySize int64

	// PreAuthMaxBodySize is the maximum body size in bytes that is buffered
	// before the request signature is verified. The signature covers the body
	// hash for this scheme, so the body must be read before the signature can
	// be checked. This cap bounds the memory an unauthenticated caller can force
	// the middleware to allocate, even when it knows a valid access key ID.
	//
	// It is applied together with MaxBodySize: the effective limit is the
	// smaller of the two. Raise it (for example, to MaxBodySize) when signed
	// requests can legitimately carry large bodies. AllowUnsignedPayload
	// requests are not buffered before authentication and are unaffected.
	// A zero value uses the default; a negative value panics.
	// Default: 1MB
	PreAuthMaxBodySize int64
}

// AuditLogger is called for each authentication attempt.
// The success parameter indicates whether authentication passed or failed.
// The errType parameter describes the type of failure (empty string on success).
type AuditLogger func(accessKeyID string, timestamp time.Time, success bool, errType string)

// DefaultConfig returns sensible defaults
func DefaultConfig() Config {
	return Config{
		CredentialStore:      nil, // Must be set by user
		Algorithm:            SHA256,
		MaxSkew:              5 * time.Minute,
		ClockSkewGrace:       1 * time.Minute,
		RequiredHeaders:      []string{"host", "x-timestamp"},
		OptionalHeaders:      []string{"content-type"},
		ExcludedPaths:        []string{},
		IncludedPaths:        []string{},
		ErrorHandler:         nil,
		AuthHeaderName:       httpx.HeaderAuthorization,
		TimestampHeader:      httpx.HeaderXTimestamp,
		VersionHeader:        DefaultVersionHeader,
		AllowUnsignedPayload: false,
		MaxBodySize:          10 * 1024 * 1024, // 10MB default
		PreAuthMaxBodySize:   1 * 1024 * 1024,  // 1MB default
		MaxPresignLifetime:   DefaultMaxPresignLifetime,
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.CredentialStore != nil {
		d.CredentialStore = c.CredentialStore
	}
	if c.Algorithm != "" {
		d.Algorithm = c.Algorithm
	}
	if c.MaxSkew != 0 {
		d.MaxSkew = c.MaxSkew
	}
	if c.ClockSkewGrace != 0 {
		d.ClockSkewGrace = c.ClockSkewGrace
	}
	if c.RequiredHeaders != nil {
		d.RequiredHeaders = slices.Clone(c.RequiredHeaders)
	}
	if c.OptionalHeaders != nil {
		d.OptionalHeaders = slices.Clone(c.OptionalHeaders)
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	if c.ErrorHandler != nil {
		d.ErrorHandler = c.ErrorHandler
	}
	if c.AuthHeaderName != "" {
		d.AuthHeaderName = c.AuthHeaderName
	}
	if c.TimestampHeader != "" {
		d.TimestampHeader = c.TimestampHeader
	}
	if c.VersionHeader != "" {
		d.VersionHeader = c.VersionHeader
	}
	if c.AllowUnsignedPayload {
		d.AllowUnsignedPayload = true
	}
	if c.AllowPresignedURLs {
		d.AllowPresignedURLs = true
	}
	if c.AuditLogger != nil {
		d.AuditLogger = c.AuditLogger
	}
	if c.MaxBodySize != 0 {
		d.MaxBodySize = c.MaxBodySize
	}
	if c.PreAuthMaxBodySize != 0 {
		d.PreAuthMaxBodySize = c.PreAuthMaxBodySize
	}
	if c.MaxPresignLifetime != 0 {
		d.MaxPresignLifetime = c.MaxPresignLifetime
	}
	return d
}
