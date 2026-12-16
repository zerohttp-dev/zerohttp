package securityheaders

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// CSP directive name constants for use with Add, Remove, Has, and Sources.
const (
	DirectiveChildSrc                = "child-src"
	DirectiveConnectSrc              = "connect-src"
	DirectiveDefaultSrc              = "default-src"
	DirectiveFontSrc                 = "font-src"
	DirectiveFrameSrc                = "frame-src"
	DirectiveImgSrc                  = "img-src"
	DirectiveManifestSrc             = "manifest-src"
	DirectiveMediaSrc                = "media-src"
	DirectiveObjectSrc               = "object-src"
	DirectiveScriptSrc               = "script-src"
	DirectiveScriptSrcAttr           = "script-src-attr"
	DirectiveScriptSrcElem           = "script-src-elem"
	DirectiveStyleSrc                = "style-src"
	DirectiveStyleSrcAttr            = "style-src-attr"
	DirectiveStyleSrcElem            = "style-src-elem"
	DirectiveWorkerSrc               = "worker-src"
	DirectiveBaseURI                 = "base-uri"
	DirectiveSandbox                 = "sandbox"
	DirectiveFormAction              = "form-action"
	DirectiveFrameAncestors          = "frame-ancestors"
	DirectiveReportURI               = "report-uri"
	DirectiveReportTo                = "report-to"
	DirectiveUpgradeInsecureRequests = "upgrade-insecure-requests"
	DirectiveBlockAllMixedContent    = "block-all-mixed-content"
	DirectiveRequireTrustedTypesFor  = "require-trusted-types-for"
	DirectiveTrustedTypes            = "trusted-types"
)

// CSP source expression constants. Use them with CSPBuilder methods instead of
// writing quoted keywords by hand.
const (
	// Keyword sources.
	CSPSelf                   = "'self'"
	CSPNone                   = "'none'"
	CSPUnsafeInline           = "'unsafe-inline'"
	CSPUnsafeEval             = "'unsafe-eval'"
	CSPUnsafeHashes           = "'unsafe-hashes'"
	CSPStrictDynamic          = "'strict-dynamic'"
	CSPReportSample           = "'report-sample'"
	CSPWasmUnsafeEval         = "'wasm-unsafe-eval'"
	CSPTrustedTypesEval       = "'trusted-types-eval'"
	CSPInlineSpeculationRules = "'inline-speculation-rules'"

	// Reporting-only hash keywords. They do not allow scripts; the browser
	// reports hashes of external scripts through the Reporting API.
	CSPReportSHA256 = "'report-sha256'"
	CSPReportSHA384 = "'report-sha384'"
	CSPReportSHA512 = "'report-sha512'"

	// Spec keywords without broad browser support.
	CSPUnsafeAllowRedirects     = "'unsafe-allow-redirects'"
	CSPUnsafeWebTransportHashes = "'unsafe-webtransport-hashes'"

	// CSPWildcard matches any host or scheme.
	CSPWildcard = "*"

	// Scheme sources.
	CSPSchemeHTTP        = "http:"
	CSPSchemeHTTPS       = "https:"
	CSPSchemeWS          = "ws:"
	CSPSchemeWSS         = "wss:"
	CSPSchemeData        = "data:"
	CSPSchemeBlob        = "blob:"
	CSPSchemeFilesystem  = "filesystem:"
	CSPSchemeMediaSource = "mediasource:"

	// Values for RequireTrustedTypesFor and TrustedTypes.
	CSPTrustedTypesScript          = "'script'"
	CSPTrustedTypesAllowDuplicates = "'allow-duplicates'"
)

// CSPNonceSource is the source expression for a per-request nonce. It
// serializes as 'nonce-{{nonce}}' and is replaced with the generated nonce
// when ContentSecurityPolicyNonceEnabled is set.
const CSPNonceSource = "'nonce-" + CSPNoncePlaceholder + "'"

// CSPBuilder builds a Content-Security-Policy header value from directives.
//
// The zero value is an empty policy ready to use. Builders are mutable:
// methods modify the receiver and return it so calls can be chained. Do not
// copy a builder after first use; use Clone for an independent copy, or
// DefaultCSP to start from the middleware's default policy.
//
// Directive names are case-insensitive. Keyword and scheme sources are
// normalized to lowercase, so duplicates that differ only in case are ignored.
// The 'none' keyword is dropped when combined with other sources, because it
// is only valid on its own.
type CSPBuilder struct {
	directives []cspDirective
	index      map[string]int
}

type cspDirective struct {
	name    string
	sources []string
}

var _ fmt.Stringer = (*CSPBuilder)(nil)

// NewCSP returns an empty CSP builder.
func NewCSP() *CSPBuilder {
	return &CSPBuilder{}
}

// DefaultCSP returns a new CSP builder seeded with the middleware's default
// policy. Calling String on the result yields
// DefaultConfig().ContentSecurityPolicy.
func DefaultCSP() *CSPBuilder {
	return NewCSP().
		DefaultSrc(CSPNone).
		ScriptSrc(CSPSelf).
		ConnectSrc(CSPSelf).
		ImgSrc(CSPSelf).
		StyleSrc(CSPSelf).
		BaseURI(CSPNone).
		ObjectSrc(CSPNone).
		FrameSrc(CSPNone).
		WorkerSrc(CSPNone).
		FrameAncestors(CSPNone).
		FormAction(CSPSelf)
}

// Directive sets the source list for the named directive, replacing any
// existing sources and keeping the directive's position. An empty source list
// emits a valueless directive such as "upgrade-insecure-requests".
func (b *CSPBuilder) Directive(name string, sources ...string) *CSPBuilder {
	name = normalizeDirectiveName(name)
	normalized := normalizeCSPsources(sources)
	if b.index == nil {
		b.index = make(map[string]int)
	}
	if i, ok := b.index[name]; ok {
		b.directives[i].sources = normalized
		return b
	}
	b.index[name] = len(b.directives)
	b.directives = append(b.directives, cspDirective{name: name, sources: normalized})
	return b
}

// Add appends sources to the named directive, creating the directive if it
// does not exist. Duplicate sources are ignored after normalization. Adding a
// source to a directive whose only source is 'none' replaces 'none'.
func (b *CSPBuilder) Add(name string, sources ...string) *CSPBuilder {
	name = normalizeDirectiveName(name)
	normalized := normalizeCSPsources(sources)
	if len(normalized) == 0 {
		return b
	}
	if b.index == nil {
		b.index = make(map[string]int)
	}
	i, ok := b.index[name]
	if !ok {
		b.index[name] = len(b.directives)
		b.directives = append(b.directives, cspDirective{name: name, sources: normalized})
		return b
	}

	d := &b.directives[i]
	d.sources = normalizeCSPsources(append(d.sources, normalized...))
	return b
}

// Remove removes the named directive. It is a no-op when the directive is not
// present.
func (b *CSPBuilder) Remove(name string) *CSPBuilder {
	if b == nil {
		return b
	}
	name = lookupDirectiveName(name)
	i, ok := b.index[name]
	if !ok {
		return b
	}
	b.directives = slices.Delete(b.directives, i, i+1)
	delete(b.index, name)
	for n, j := range b.index {
		if j > i {
			b.index[n] = j - 1
		}
	}
	return b
}

// RemoveSource removes a source from the named directive. Keyword and scheme
// sources are compared case-insensitively; other sources must match exactly.
// If no sources remain, the directive is removed.
func (b *CSPBuilder) RemoveSource(name, source string) *CSPBuilder {
	if b == nil {
		return b
	}
	name = lookupDirectiveName(name)
	source = canonicalCSPsource(strings.TrimSpace(source))
	i, ok := b.index[name]
	if !ok {
		return b
	}
	b.directives[i].sources = slices.DeleteFunc(b.directives[i].sources, func(s string) bool {
		return s == source
	})
	if len(b.directives[i].sources) == 0 {
		return b.Remove(name)
	}
	return b
}

// Has reports whether the named directive is present.
func (b *CSPBuilder) Has(name string) bool {
	if b == nil || b.index == nil {
		return false
	}
	_, ok := b.index[lookupDirectiveName(name)]
	return ok
}

// Sources returns a copy of the source list for the named directive. It
// returns nil when the directive is not present.
func (b *CSPBuilder) Sources(name string) []string {
	if b == nil || b.index == nil {
		return nil
	}
	i, ok := b.index[lookupDirectiveName(name)]
	if !ok {
		return nil
	}
	return slices.Clone(b.directives[i].sources)
}

// Clone returns an independent copy of the builder.
func (b *CSPBuilder) Clone() *CSPBuilder {
	if b == nil {
		return nil
	}
	c := &CSPBuilder{
		directives: make([]cspDirective, len(b.directives)),
		index:      make(map[string]int, len(b.index)),
	}
	for i, d := range b.directives {
		c.directives[i] = cspDirective{name: d.name, sources: slices.Clone(d.sources)}
	}
	maps.Copy(c.index, b.index)
	return c
}

// String returns the serialized Content-Security-Policy header value.
// Directives are joined by "; " and the result ends with a semicolon.
// An empty builder returns an empty string.
func (b *CSPBuilder) String() string {
	if b == nil || len(b.directives) == 0 {
		return ""
	}
	var sb strings.Builder
	for i, d := range b.directives {
		if i > 0 {
			sb.WriteString("; ")
		}
		sb.WriteString(d.name)
		for _, source := range d.sources {
			sb.WriteByte(' ')
			sb.WriteString(source)
		}
	}
	sb.WriteByte(';')
	return sb.String()
}

// ChildSrc sets the child-src directive.
func (b *CSPBuilder) ChildSrc(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveChildSrc, sources...)
}

// ConnectSrc sets the connect-src directive.
func (b *CSPBuilder) ConnectSrc(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveConnectSrc, sources...)
}

// DefaultSrc sets the default-src directive.
func (b *CSPBuilder) DefaultSrc(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveDefaultSrc, sources...)
}

// FontSrc sets the font-src directive.
func (b *CSPBuilder) FontSrc(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveFontSrc, sources...)
}

// FrameSrc sets the frame-src directive.
func (b *CSPBuilder) FrameSrc(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveFrameSrc, sources...)
}

// ImgSrc sets the img-src directive.
func (b *CSPBuilder) ImgSrc(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveImgSrc, sources...)
}

// ManifestSrc sets the manifest-src directive.
func (b *CSPBuilder) ManifestSrc(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveManifestSrc, sources...)
}

// MediaSrc sets the media-src directive.
func (b *CSPBuilder) MediaSrc(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveMediaSrc, sources...)
}

// ObjectSrc sets the object-src directive.
func (b *CSPBuilder) ObjectSrc(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveObjectSrc, sources...)
}

// ScriptSrc sets the script-src directive.
func (b *CSPBuilder) ScriptSrc(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveScriptSrc, sources...)
}

// ScriptSrcAttr sets the script-src-attr directive.
func (b *CSPBuilder) ScriptSrcAttr(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveScriptSrcAttr, sources...)
}

// ScriptSrcElem sets the script-src-elem directive.
func (b *CSPBuilder) ScriptSrcElem(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveScriptSrcElem, sources...)
}

// StyleSrc sets the style-src directive.
func (b *CSPBuilder) StyleSrc(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveStyleSrc, sources...)
}

// StyleSrcAttr sets the style-src-attr directive.
func (b *CSPBuilder) StyleSrcAttr(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveStyleSrcAttr, sources...)
}

// StyleSrcElem sets the style-src-elem directive.
func (b *CSPBuilder) StyleSrcElem(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveStyleSrcElem, sources...)
}

// WorkerSrc sets the worker-src directive.
func (b *CSPBuilder) WorkerSrc(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveWorkerSrc, sources...)
}

// BaseURI sets the base-uri directive.
func (b *CSPBuilder) BaseURI(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveBaseURI, sources...)
}

// Sandbox sets the sandbox directive.
func (b *CSPBuilder) Sandbox(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveSandbox, sources...)
}

// FormAction sets the form-action directive.
func (b *CSPBuilder) FormAction(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveFormAction, sources...)
}

// FrameAncestors sets the frame-ancestors directive.
func (b *CSPBuilder) FrameAncestors(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveFrameAncestors, sources...)
}

// ReportURI sets the report-uri directive.
func (b *CSPBuilder) ReportURI(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveReportURI, sources...)
}

// ReportTo sets the report-to directive.
func (b *CSPBuilder) ReportTo(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveReportTo, sources...)
}

// UpgradeInsecureRequests sets the upgrade-insecure-requests directive.
func (b *CSPBuilder) UpgradeInsecureRequests() *CSPBuilder {
	return b.Directive(DirectiveUpgradeInsecureRequests)
}

// BlockAllMixedContent sets the block-all-mixed-content directive.
func (b *CSPBuilder) BlockAllMixedContent() *CSPBuilder {
	return b.Directive(DirectiveBlockAllMixedContent)
}

// RequireTrustedTypesFor sets the require-trusted-types-for directive.
func (b *CSPBuilder) RequireTrustedTypesFor(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveRequireTrustedTypesFor, sources...)
}

// TrustedTypes sets the trusted-types directive.
func (b *CSPBuilder) TrustedTypes(sources ...string) *CSPBuilder {
	return b.Directive(DirectiveTrustedTypes, sources...)
}

func lookupDirectiveName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func normalizeDirectiveName(name string) string {
	name = lookupDirectiveName(name)
	if name == "" {
		panic("securityheaders: CSP directive name must not be empty")
	}
	for _, r := range name {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			panic(fmt.Sprintf("securityheaders: invalid CSP directive name %q", name))
		}
	}
	return name
}

func normalizeCSPsources(sources []string) []string {
	normalized := make([]string, 0, len(sources))
	seen := make(map[string]struct{}, len(sources))
	for _, source := range sources {
		source = strings.TrimSpace(source)
		if source == "" {
			continue
		}
		if strings.ContainsRune(source, ';') || strings.ContainsAny(source, "\r\n") {
			panic(fmt.Sprintf("securityheaders: invalid CSP source %q", source))
		}
		source = canonicalCSPsource(source)
		if _, ok := seen[source]; ok {
			continue
		}
		seen[source] = struct{}{}
		normalized = append(normalized, source)
	}
	if len(normalized) > 1 {
		normalized = slices.DeleteFunc(normalized, func(source string) bool {
			return source == CSPNone
		})
	}
	return normalized
}

var cspKeywordSources = map[string]struct{}{
	CSPSelf:                        {},
	CSPNone:                        {},
	CSPUnsafeInline:                {},
	CSPUnsafeEval:                  {},
	CSPUnsafeHashes:                {},
	CSPStrictDynamic:               {},
	CSPReportSample:                {},
	CSPWasmUnsafeEval:              {},
	CSPTrustedTypesEval:            {},
	CSPInlineSpeculationRules:      {},
	CSPReportSHA256:                {},
	CSPReportSHA384:                {},
	CSPReportSHA512:                {},
	CSPUnsafeAllowRedirects:        {},
	CSPUnsafeWebTransportHashes:    {},
	CSPTrustedTypesScript:          {},
	CSPTrustedTypesAllowDuplicates: {},
}

func canonicalCSPsource(source string) string {
	if isCSPKeywordSource(source) || isCSPSchemeSource(source) {
		return strings.ToLower(source)
	}
	return source
}

func isCSPKeywordSource(source string) bool {
	_, ok := cspKeywordSources[strings.ToLower(source)]
	return ok
}

func isCSPSchemeSource(source string) bool {
	if len(source) < 2 || source[len(source)-1] != ':' {
		return false
	}
	scheme := source[:len(source)-1]
	if c := scheme[0]; (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
		return false
	}
	for i := 1; i < len(scheme); i++ {
		c := scheme[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') &&
			(c < '0' || c > '9') && c != '+' && c != '-' && c != '.' {
			return false
		}
	}
	return true
}
