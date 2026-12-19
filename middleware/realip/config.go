package realip

import (
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

// IPExtractor defines a function to extract the real client IP.
type IPExtractor func(*http.Request) string

// Config allows customization of real IP extraction
type Config struct {
	// TrustedProxies is a list of IP addresses or CIDR ranges of the proxies
	// in front of the server. Forwarding headers (X-Forwarded-For, X-Real-IP,
	// X-Forwarded, Forwarded) are only honored when the request's immediate
	// peer (r.RemoteAddr) is one of these proxies.
	//
	// Each trusted proxy must overwrite X-Real-IP and X-Forwarded rather than
	// pass client-supplied values through. X-Forwarded-For and Forwarded are
	// walked from right to left, and every line of a repeated header is joined
	// first, so entries a proxy appends on a separate line cannot be hidden by
	// a client-supplied first line. If the proxy sets only X-Real-IP and passes
	// a client-supplied X-Forwarded-For through, set TrustedHeader to
	// "X-Real-IP" so the client cannot choose the address.
	//
	// When empty, forwarding headers are ignored and the client IP is taken
	// from r.RemoteAddr. Set this whenever the server runs behind a load
	// balancer or reverse proxy.
	//
	// Example: []string{"10.0.0.0/8", "172.16.0.0/12", "127.0.0.1", "::1"}
	//
	// Default: [] (no proxies trusted)
	TrustedProxies []string

	// TrustedHeader selects which forwarding header is trusted when the
	// request's immediate peer is one of TrustedProxies. Accepted values are
	// "X-Forwarded-For", "X-Real-IP", "X-Forwarded", and "Forwarded".
	//
	// Set this when the proxy does not append to X-Forwarded-For. For example,
	// a proxy that sets X-Real-IP and passes a client-supplied X-Forwarded-For
	// through would let the client choose the address under the default
	// heuristic. When empty, the extractor checks X-Forwarded-For, X-Real-IP,
	// X-Forwarded, and Forwarded in that order.
	//
	// Default: "" (legacy header order)
	TrustedHeader string

	// IPExtractor function to extract real client IP.
	// When set, it takes precedence over TrustedProxies.
	// Default: nil (uses TrustedProxies, or r.RemoteAddr when none are set)
	IPExtractor IPExtractor
}

// DefaultConfig returns the default values for real IP configuration.
// By default no proxies are trusted, so the client IP is taken from
// r.RemoteAddr and forwarding headers supplied by clients are ignored.
func DefaultConfig() Config {
	return Config{}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.TrustedProxies != nil {
		d.TrustedProxies = slices.Clone(c.TrustedProxies)
	}
	if c.TrustedHeader != "" {
		d.TrustedHeader = c.TrustedHeader
	}
	if c.IPExtractor != nil {
		d.IPExtractor = c.IPExtractor
	}
	return d
}

// DefaultIPExtractor extracts the real client IP from various headers without
// checking whether the request came from a trusted proxy.
//
// It is unsafe when the server is reachable directly by clients, because any
// client can forge these headers. Prefer Config.TrustedProxies or
// NewTrustedProxiesExtractor. DefaultIPExtractor remains available for
// deployments where the server is only reachable through a trusted proxy.
func DefaultIPExtractor(r *http.Request) string {
	// Check X-Forwarded-For header first (most common). Every header line is
	// joined because a proxy may append a separate line.
	if xff := joinedHeader(r, httpx.HeaderXForwardedFor); xff != "" {
		for part := range strings.SplitSeq(xff, ",") {
			if ip := parseIP(part); ip != "" {
				return ip
			}
		}
	}

	// Check X-Real-IP header (used by Nginx and some proxies)
	if ip := lastHeaderIP(r.Header.Values(httpx.HeaderXRealIP)); ip != "" {
		return ip
	}

	// Check X-Forwarded header (less common)
	if xf := joinedHeader(r, httpx.HeaderXForwarded); xf != "" {
		if ip := firstIP(xf); ip != "" {
			return ip
		}
	}

	// Check Forwarded header (RFC 7239 standard)
	if forwarded := joinedHeader(r, httpx.HeaderForwarded); forwarded != "" {
		if ip := forwardedIP(forwarded); ip != "" {
			return ip
		}
	}

	// Fallback to RemoteAddr
	return RemoteAddrIPExtractor(r)
}

// NewTrustedProxiesExtractor returns an IPExtractor that only honors forwarding
// headers when the request's immediate peer is in trustedProxies.
//
// For X-Forwarded-For it walks the list from right to left and returns the
// first address that is not itself a trusted proxy. This prevents clients from
// spoofing the leftmost entry. Invalid proxy entries cause a panic so
// misconfiguration fails fast at startup.
func NewTrustedProxiesExtractor(trustedProxies []string) IPExtractor {
	return newTrustedProxiesExtractor(trustedProxies, "")
}

// newTrustedProxiesExtractor is NewTrustedProxiesExtractor with an explicit
// trusted header. An empty header keeps the legacy order.
func newTrustedProxiesExtractor(trustedProxies []string, trustedHeader string) IPExtractor {
	trusted := make([]*net.IPNet, 0, len(trustedProxies))
	for _, entry := range trustedProxies {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if _, network, err := net.ParseCIDR(entry); err == nil {
			trusted = append(trusted, network)
			continue
		}
		ip := net.ParseIP(entry)
		if ip == nil {
			panic("realip: invalid trusted proxy " + strconv.Quote(entry))
		}
		bits := 32
		if ip.To4() == nil {
			bits = 128
		}
		trusted = append(trusted, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
	}

	header := strings.TrimSpace(trustedHeader)
	switch {
	case header == "",
		strings.EqualFold(header, httpx.HeaderXForwardedFor),
		strings.EqualFold(header, httpx.HeaderXRealIP),
		strings.EqualFold(header, httpx.HeaderXForwarded),
		strings.EqualFold(header, httpx.HeaderForwarded):
	default:
		panic("realip: invalid trusted header " + strconv.Quote(trustedHeader))
	}

	isTrusted := func(ip net.IP) bool {
		for _, network := range trusted {
			if network.Contains(ip) {
				return true
			}
		}
		return false
	}

	return func(r *http.Request) string {
		peer := RemoteAddrIPExtractor(r)
		peerIP := net.ParseIP(peer)
		if peerIP == nil || !isTrusted(peerIP) {
			// The immediate peer is not a trusted proxy, so forwarding headers
			// cannot be trusted.
			return peer
		}

		switch {
		case strings.EqualFold(header, httpx.HeaderXForwardedFor):
			return trustedForwardedFor(joinedHeader(r, httpx.HeaderXForwardedFor), isTrusted, peer)
		case strings.EqualFold(header, httpx.HeaderXRealIP):
			if ip := lastHeaderIP(r.Header.Values(httpx.HeaderXRealIP)); ip != "" {
				return ip
			}
			return peer
		case strings.EqualFold(header, httpx.HeaderXForwarded):
			if ip := firstIP(joinedHeader(r, httpx.HeaderXForwarded)); ip != "" {
				return ip
			}
			return peer
		case strings.EqualFold(header, httpx.HeaderForwarded):
			if ip := trustedForwardedIP(joinedHeader(r, httpx.HeaderForwarded), isTrusted); ip != "" {
				return ip
			}
			return peer
		}

		// Legacy order. X-Forwarded-For values from every header line are
		// joined before the right-to-left walk, because proxies such as
		// HAProxy append a separate line and Header.Get would read only the
		// client-supplied first line.
		if xff := joinedHeader(r, httpx.HeaderXForwardedFor); xff != "" {
			if ip := trustedForwardedFor(xff, isTrusted, ""); ip != "" {
				return ip
			}
		}

		if ip := lastHeaderIP(r.Header.Values(httpx.HeaderXRealIP)); ip != "" {
			return ip
		}

		if xf := joinedHeader(r, httpx.HeaderXForwarded); xf != "" {
			if ip := firstIP(xf); ip != "" {
				return ip
			}
		}

		if forwarded := joinedHeader(r, httpx.HeaderForwarded); forwarded != "" {
			if ip := trustedForwardedIP(forwarded, isTrusted); ip != "" {
				return ip
			}
		}

		return peer
	}
}

// joinedHeader joins every line of a repeated header. A proxy that appends a
// separate X-Forwarded-For line would otherwise be invisible to Header.Get,
// which returns only the first line.
func joinedHeader(r *http.Request, name string) string {
	return strings.Join(r.Header.Values(name), ",")
}

// firstIP returns the first valid IP in a comma-separated forwarding header.
func firstIP(header string) string {
	for part := range strings.SplitSeq(header, ",") {
		if ip := parseIP(part); ip != "" {
			return ip
		}
	}
	return ""
}

// lastHeaderIP returns the last valid IP value of a repeated header. The
// proxy closest to the server appends its value, so the last line is the most
// trustworthy when a proxy appends rather than overwrites.
func lastHeaderIP(values []string) string {
	for _, value := range slices.Backward(values) {
		if ip := parseIP(value); ip != "" {
			return ip
		}
	}
	return ""
}

// trustedForwardedFor walks X-Forwarded-For from right to left and returns the
// first address that is not itself a trusted proxy. When every hop is trusted,
// it returns fallback if set, otherwise the leftmost address.
func trustedForwardedFor(header string, isTrusted func(net.IP) bool, fallback string) string {
	parts := strings.Split(header, ",")
	for _, part := range slices.Backward(parts) {
		ip := parseIP(part)
		if ip == "" {
			continue
		}
		if !isTrusted(net.ParseIP(ip)) {
			return ip
		}
	}
	if fallback != "" {
		return fallback
	}
	for _, part := range parts {
		if ip := parseIP(part); ip != "" {
			return ip
		}
	}
	return ""
}

// Common IP extractors

// RemoteAddrIPExtractor just uses r.RemoteAddr (no proxy headers)
func RemoteAddrIPExtractor(r *http.Request) string {
	if ip, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return ip
	}
	return strings.Trim(r.RemoteAddr, "[]")
}

// XForwardedForIPExtractor only checks X-Forwarded-For header.
// It trusts the header without checking the peer and is therefore spoofable
// when clients can reach the server directly.
func XForwardedForIPExtractor(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		for part := range strings.SplitSeq(xff, ",") {
			if ip := parseIP(part); ip != "" {
				return ip
			}
		}
	}
	return RemoteAddrIPExtractor(r)
}

// XRealIPExtractor only checks X-Real-IP header (Nginx style).
// It trusts the header without checking the peer and is therefore spoofable
// when clients can reach the server directly.
func XRealIPExtractor(r *http.Request) string {
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		if ip := parseIP(xri); ip != "" {
			return ip
		}
	}
	return RemoteAddrIPExtractor(r)
}

// parseIP validates value as an IP address and returns its canonical form.
// It accepts optional quotes, an optional port, and IPv6 brackets.
// It returns an empty string when value is not a valid IP.
func parseIP(value string) string {
	value = strings.TrimSpace(value)
	value = strings.Trim(value, `"`)
	if value == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(value); err == nil {
		value = host
	}
	value = strings.TrimPrefix(value, "[")
	value = strings.TrimSuffix(value, "]")
	ip := net.ParseIP(value)
	if ip == nil {
		return ""
	}
	return ip.String()
}

// trustedForwardedIP walks an RFC 7239 Forwarded header from right to left,
// returning the first for= address that is not itself a trusted proxy. The
// rightmost entries are appended by the proxies closest to us, so a client
// cannot spoof them. When every hop is a trusted proxy, it falls back to the
// leftmost valid for= value.
func trustedForwardedIP(header string, isTrusted func(net.IP) bool) string {
	elements := strings.Split(header, ",")
	for _, element := range slices.Backward(elements) {
		for part := range strings.SplitSeq(element, ";") {
			part = strings.TrimSpace(part)
			value, ok := forwardedFor(part)
			if !ok {
				continue
			}
			ip := parseIP(value)
			if ip == "" {
				continue
			}
			if !isTrusted(net.ParseIP(ip)) {
				return ip
			}
		}
	}

	for _, element := range elements {
		for part := range strings.SplitSeq(element, ";") {
			part = strings.TrimSpace(part)
			value, ok := forwardedFor(part)
			if !ok {
				continue
			}
			if ip := parseIP(value); ip != "" {
				return ip
			}
		}
	}
	return ""
}

// forwardedFor returns the value of a "for" parameter from one forwarded-pair.
// RFC 7239 makes parameter names case-insensitive, so proxies may send For=,
// FOR=, or any other casing.
func forwardedFor(part string) (string, bool) {
	name, value, ok := strings.Cut(part, "=")
	if !ok || !strings.EqualFold(name, "for") {
		return "", false
	}
	return value, true
}

// forwardedIP extracts the first valid "for=" value from an RFC 7239
// Forwarded header.
func forwardedIP(header string) string {
	for element := range strings.SplitSeq(header, ",") {
		for part := range strings.SplitSeq(element, ";") {
			part = strings.TrimSpace(part)
			value, ok := forwardedFor(part)
			if !ok {
				continue
			}
			if ip := parseIP(value); ip != "" {
				return ip
			}
		}
	}
	return ""
}
