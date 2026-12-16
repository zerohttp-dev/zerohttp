package securityheaders

import (
	"fmt"
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func ExampleNewCSP() {
	policy := NewCSP().
		DefaultSrc(CSPSelf).
		ScriptSrc(CSPSelf, "https://cdn.example.com").
		StyleSrc(CSPSelf, CSPUnsafeInline)

	fmt.Println(policy.String())
	// Output: default-src 'self'; script-src 'self' https://cdn.example.com; style-src 'self' 'unsafe-inline';
}

const defaultCSPForTest = "default-src 'none'; script-src 'self'; connect-src 'self'; img-src 'self'; style-src 'self'; base-uri 'none'; object-src 'none'; frame-src 'none'; worker-src 'none'; frame-ancestors 'none'; form-action 'self';"

func TestCSPDirectiveConstants(t *testing.T) {
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"DirectiveChildSrc", DirectiveChildSrc, "child-src"},
		{"DirectiveConnectSrc", DirectiveConnectSrc, "connect-src"},
		{"DirectiveDefaultSrc", DirectiveDefaultSrc, "default-src"},
		{"DirectiveFontSrc", DirectiveFontSrc, "font-src"},
		{"DirectiveFrameSrc", DirectiveFrameSrc, "frame-src"},
		{"DirectiveImgSrc", DirectiveImgSrc, "img-src"},
		{"DirectiveManifestSrc", DirectiveManifestSrc, "manifest-src"},
		{"DirectiveMediaSrc", DirectiveMediaSrc, "media-src"},
		{"DirectiveObjectSrc", DirectiveObjectSrc, "object-src"},
		{"DirectiveScriptSrc", DirectiveScriptSrc, "script-src"},
		{"DirectiveScriptSrcAttr", DirectiveScriptSrcAttr, "script-src-attr"},
		{"DirectiveScriptSrcElem", DirectiveScriptSrcElem, "script-src-elem"},
		{"DirectiveStyleSrc", DirectiveStyleSrc, "style-src"},
		{"DirectiveStyleSrcAttr", DirectiveStyleSrcAttr, "style-src-attr"},
		{"DirectiveStyleSrcElem", DirectiveStyleSrcElem, "style-src-elem"},
		{"DirectiveWorkerSrc", DirectiveWorkerSrc, "worker-src"},
		{"DirectiveBaseURI", DirectiveBaseURI, "base-uri"},
		{"DirectiveSandbox", DirectiveSandbox, "sandbox"},
		{"DirectiveFormAction", DirectiveFormAction, "form-action"},
		{"DirectiveFrameAncestors", DirectiveFrameAncestors, "frame-ancestors"},
		{"DirectiveReportURI", DirectiveReportURI, "report-uri"},
		{"DirectiveReportTo", DirectiveReportTo, "report-to"},
		{"DirectiveUpgradeInsecureRequests", DirectiveUpgradeInsecureRequests, "upgrade-insecure-requests"},
		{"DirectiveBlockAllMixedContent", DirectiveBlockAllMixedContent, "block-all-mixed-content"},
		{"DirectiveRequireTrustedTypesFor", DirectiveRequireTrustedTypesFor, "require-trusted-types-for"},
		{"DirectiveTrustedTypes", DirectiveTrustedTypes, "trusted-types"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, tt.got)
		})
	}
}

func TestDefaultCSP(t *testing.T) {
	zhtest.AssertEqual(t, DefaultConfig().ContentSecurityPolicy, DefaultCSP().String())
	zhtest.AssertEqual(t, defaultCSPForTest, DefaultCSP().String())

	// Each call returns an independent builder.
	customized := DefaultCSP().Add(DirectiveImgSrc, "https://cdn.example.com")
	zhtest.AssertNotEqual(t, defaultCSPForTest, customized.String())
	zhtest.AssertEqual(t, defaultCSPForTest, DefaultCSP().String())
}

func TestCanonicalCSPsource(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{"'SELF'", "'self'"},
		{"'None'", "'none'"},
		{"'UNSAFE-EVAL'", "'unsafe-eval'"},
		{"HTTPS:", "https:"},
		{"WSS:", "wss:"},
		{"https://Example.com/App.js", "https://Example.com/App.js"},
		{"'nonce-AbC'", "'nonce-AbC'"},
		{"'sha256-AbC'", "'sha256-AbC'"},
	}

	for _, tt := range tests {
		t.Run(tt.source, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, canonicalCSPsource(tt.source))
		})
	}
}

func TestCSPKeywordSourcesRecognized(t *testing.T) {
	keywords := []string{
		CSPSelf,
		CSPNone,
		CSPUnsafeInline,
		CSPUnsafeEval,
		CSPUnsafeHashes,
		CSPStrictDynamic,
		CSPReportSample,
		CSPWasmUnsafeEval,
		CSPTrustedTypesEval,
		CSPInlineSpeculationRules,
		CSPReportSHA256,
		CSPReportSHA384,
		CSPReportSHA512,
		CSPUnsafeAllowRedirects,
		CSPUnsafeWebTransportHashes,
		CSPTrustedTypesScript,
		CSPTrustedTypesAllowDuplicates,
	}
	for _, keyword := range keywords {
		zhtest.AssertTrue(t, isCSPKeywordSource(keyword))
	}

	zhtest.AssertFalse(t, isCSPKeywordSource("'nonce-abc'"))
	zhtest.AssertFalse(t, isCSPKeywordSource("https://example.com"))
}

func TestIsCSPSchemeSource(t *testing.T) {
	tests := []struct {
		source string
		want   bool
	}{
		{"https:", true},
		{"HTTPS:", true},
		{"wss:", true},
		{"data:", true},
		{"mediasource:", true},
		{"x:", true},
		{"x+y:", true},
		{"x-y:", true},
		{"x.y:", true},
		{"http://example.com", false},
		{"example.com:443", false},
		{":", false},
		{"1http:", false},
		{"ht_tp:", false},
		{"http://x:", false},
	}

	for _, tt := range tests {
		t.Run(tt.source, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, isCSPSchemeSource(tt.source))
		})
	}
}

func TestCSPSourceConstants(t *testing.T) {
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"CSPSelf", CSPSelf, "'self'"},
		{"CSPNone", CSPNone, "'none'"},
		{"CSPUnsafeInline", CSPUnsafeInline, "'unsafe-inline'"},
		{"CSPUnsafeEval", CSPUnsafeEval, "'unsafe-eval'"},
		{"CSPUnsafeHashes", CSPUnsafeHashes, "'unsafe-hashes'"},
		{"CSPStrictDynamic", CSPStrictDynamic, "'strict-dynamic'"},
		{"CSPReportSample", CSPReportSample, "'report-sample'"},
		{"CSPWasmUnsafeEval", CSPWasmUnsafeEval, "'wasm-unsafe-eval'"},
		{"CSPTrustedTypesEval", CSPTrustedTypesEval, "'trusted-types-eval'"},
		{"CSPInlineSpeculationRules", CSPInlineSpeculationRules, "'inline-speculation-rules'"},
		{"CSPReportSHA256", CSPReportSHA256, "'report-sha256'"},
		{"CSPReportSHA384", CSPReportSHA384, "'report-sha384'"},
		{"CSPReportSHA512", CSPReportSHA512, "'report-sha512'"},
		{"CSPUnsafeAllowRedirects", CSPUnsafeAllowRedirects, "'unsafe-allow-redirects'"},
		{"CSPUnsafeWebTransportHashes", CSPUnsafeWebTransportHashes, "'unsafe-webtransport-hashes'"},
		{"CSPWildcard", CSPWildcard, "*"},
		{"CSPSchemeHTTP", CSPSchemeHTTP, "http:"},
		{"CSPSchemeHTTPS", CSPSchemeHTTPS, "https:"},
		{"CSPSchemeWS", CSPSchemeWS, "ws:"},
		{"CSPSchemeWSS", CSPSchemeWSS, "wss:"},
		{"CSPSchemeData", CSPSchemeData, "data:"},
		{"CSPSchemeBlob", CSPSchemeBlob, "blob:"},
		{"CSPSchemeFilesystem", CSPSchemeFilesystem, "filesystem:"},
		{"CSPSchemeMediaSource", CSPSchemeMediaSource, "mediasource:"},
		{"CSPTrustedTypesScript", CSPTrustedTypesScript, "'script'"},
		{"CSPTrustedTypesAllowDuplicates", CSPTrustedTypesAllowDuplicates, "'allow-duplicates'"},
		{"CSPNonceSource", CSPNonceSource, "'nonce-{{nonce}}'"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, tt.got)
		})
	}
}

func TestCSPBuilder_ZeroValue(t *testing.T) {
	var b CSPBuilder
	zhtest.AssertEqual(t, "", b.String())

	b.ScriptSrc(CSPSelf)
	zhtest.AssertEqual(t, "script-src 'self';", b.String())
}

func TestCSPBuilder_String(t *testing.T) {
	tests := []struct {
		name  string
		build func() *CSPBuilder
		want  string
	}{
		{
			name:  "empty builder",
			build: NewCSP,
			want:  "",
		},
		{
			name:  "default policy",
			build: DefaultCSP,
			want:  defaultCSPForTest,
		},
		{
			name:  "valueless directive",
			build: func() *CSPBuilder { return NewCSP().UpgradeInsecureRequests() },
			want:  "upgrade-insecure-requests;",
		},
		{
			name:  "directive replacement",
			build: func() *CSPBuilder { return NewCSP().ScriptSrc(CSPSelf).ScriptSrc(CSPNone) },
			want:  "script-src 'none';",
		},
		{
			name: "replacement keeps position",
			build: func() *CSPBuilder {
				return NewCSP().DefaultSrc(CSPSelf).ImgSrc(CSPSelf).DefaultSrc(CSPNone)
			},
			want: "default-src 'none'; img-src 'self';",
		},
		{
			name:  "none dropped with other sources",
			build: func() *CSPBuilder { return NewCSP().ScriptSrc(CSPNone, CSPSelf) },
			want:  "script-src 'self';",
		},
		{
			name: "duplicate and empty sources removed",
			build: func() *CSPBuilder {
				return NewCSP().ScriptSrc(" "+CSPSelf+" ", CSPSelf, "", "https://cdn.example.com")
			},
			want: "script-src 'self' https://cdn.example.com;",
		},
		{
			name:  "no sources",
			build: func() *CSPBuilder { return NewCSP().ImgSrc("", "  ") },
			want:  "img-src;",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, tt.build().String())
		})
	}
}

func TestCSPBuilder_Add(t *testing.T) {
	tests := []struct {
		name  string
		build func() *CSPBuilder
		want  string
	}{
		{
			name: "appends to existing directive",
			build: func() *CSPBuilder {
				return NewCSP().DefaultSrc(CSPSelf).ImgSrc(CSPSelf).Add(DirectiveImgSrc, "https://cdn.example.com")
			},
			want: "default-src 'self'; img-src 'self' https://cdn.example.com;",
		},
		{
			name: "creates missing directive",
			build: func() *CSPBuilder {
				return NewCSP().DefaultSrc(CSPSelf).Add(DirectiveScriptSrc, CSPSelf)
			},
			want: "default-src 'self'; script-src 'self';",
		},
		{
			name: "ignores duplicate sources",
			build: func() *CSPBuilder {
				return NewCSP().ScriptSrc(CSPSelf).Add(DirectiveScriptSrc, CSPSelf, "https://cdn.example.com")
			},
			want: "script-src 'self' https://cdn.example.com;",
		},
		{
			name: "adding a source replaces none",
			build: func() *CSPBuilder {
				return NewCSP().FrameSrc(CSPNone).Add(DirectiveFrameSrc, "https://example.com")
			},
			want: "frame-src https://example.com;",
		},
		{
			name: "adding none to a populated directive is ignored",
			build: func() *CSPBuilder {
				return NewCSP().ScriptSrc(CSPSelf).Add(DirectiveScriptSrc, CSPNone)
			},
			want: "script-src 'self';",
		},
		{
			name: "empty add is a no-op",
			build: func() *CSPBuilder {
				b := NewCSP().ScriptSrc(CSPSelf)
				return b.Add(DirectiveScriptSrc).Add(DirectiveScriptSrc, " ")
			},
			want: "script-src 'self';",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, tt.build().String())
		})
	}
}

func TestCSPBuilder_Remove(t *testing.T) {
	b := NewCSP().DefaultSrc(CSPSelf).ImgSrc(CSPSelf).ScriptSrc(CSPSelf)
	b.Remove(DirectiveImgSrc)

	zhtest.AssertFalse(t, b.Has(DirectiveImgSrc))
	zhtest.AssertEqual(t, "default-src 'self'; script-src 'self';", b.String())

	// Removing a directive must keep the index valid for later additions.
	b.ImgSrc("https://example.com")
	zhtest.AssertEqual(t, "default-src 'self'; script-src 'self'; img-src https://example.com;", b.String())

	b.Remove(DirectiveMediaSrc)
	zhtest.AssertEqual(t, "default-src 'self'; script-src 'self'; img-src https://example.com;", b.String())
}

func TestCSPBuilder_RemoveSource(t *testing.T) {
	b := NewCSP().ScriptSrc(CSPSelf, "https://cdn.example.com", CSPUnsafeInline)
	b.RemoveSource(DirectiveScriptSrc, "https://cdn.example.com")
	zhtest.AssertEqual(t, "script-src 'self' 'unsafe-inline';", b.String())

	b.RemoveSource(DirectiveScriptSrc, CSPSelf).RemoveSource(DirectiveScriptSrc, CSPUnsafeInline)
	zhtest.AssertFalse(t, b.Has(DirectiveScriptSrc))
	zhtest.AssertEqual(t, "", b.String())

	b.RemoveSource(DirectiveMediaSrc, CSPSelf)
	zhtest.AssertEqual(t, "", b.String())
}

func TestCSPBuilder_HasAndSources(t *testing.T) {
	b := NewCSP().ScriptSrc(CSPSelf, CSPNonceSource)

	zhtest.AssertTrue(t, b.Has(DirectiveScriptSrc))
	zhtest.AssertTrue(t, b.Has("SCRIPT-SRC"))
	zhtest.AssertFalse(t, b.Has(DirectiveImgSrc))

	zhtest.AssertEqual(t, []string{CSPSelf, CSPNonceSource}, b.Sources("Script-Src"))
	zhtest.AssertNil(t, b.Sources(DirectiveImgSrc))

	sources := b.Sources(DirectiveScriptSrc)
	sources[0] = "changed"
	zhtest.AssertEqual(t, CSPSelf, b.Sources(DirectiveScriptSrc)[0])
}

func TestCSPBuilder_DirectiveNamesAreCaseInsensitive(t *testing.T) {
	b := NewCSP().Directive("SCRIPT-SRC", CSPSelf)
	b.Add("script-SRC", "https://cdn.example.com")

	zhtest.AssertEqual(t, "script-src 'self' https://cdn.example.com;", b.String())
}

func TestCSPBuilder_Clone(t *testing.T) {
	original := DefaultCSP()
	clone := original.Clone()
	clone.Add(DirectiveImgSrc, "https://cdn.example.com").Remove(DirectiveFrameSrc)

	zhtest.AssertEqual(t, defaultCSPForTest, original.String())
	zhtest.AssertNotEqual(t, original.String(), clone.String())
	zhtest.AssertTrue(t, clone.Has(DirectiveImgSrc))
	zhtest.AssertFalse(t, clone.Has(DirectiveFrameSrc))

	var zero CSPBuilder
	zeroClone := zero.Clone()
	zeroClone.ScriptSrc(CSPSelf)
	zhtest.AssertEqual(t, "", zero.String())
	zhtest.AssertEqual(t, "script-src 'self';", zeroClone.String())
}

func TestCSPBuilder_InvalidInputPanics(t *testing.T) {
	tests := []struct {
		name    string
		fn      func()
		message string
	}{
		{"empty directive name", func() { NewCSP().Directive("") }, "must not be empty"},
		{"whitespace directive name", func() { NewCSP().Directive("   ") }, "must not be empty"},
		{"directive name with space", func() { NewCSP().Directive("script src") }, "invalid CSP directive name"},
		{"directive name with punctuation", func() { NewCSP().Directive("script_src") }, "invalid CSP directive name"},
		{"add invalid directive name", func() { NewCSP().Add("script.src", CSPSelf) }, "invalid CSP directive name"},
		{"semicolon in source", func() { NewCSP().ScriptSrc(CSPSelf + "; img-src *") }, "invalid CSP source"},
		{"newline in source", func() { NewCSP().Directive(DirectiveScriptSrc, CSPSelf+"\nInjected: true") }, "invalid CSP source"},
		{"carriage return in source", func() { NewCSP().Add(DirectiveScriptSrc, CSPSelf+"\rInjected: true") }, "invalid CSP source"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertPanicContains(t, tt.fn, tt.message)
		})
	}
}

func TestCSPBuilder_LookupsIgnoreInvalidNames(t *testing.T) {
	b := NewCSP().ScriptSrc(CSPSelf)

	zhtest.AssertFalse(t, b.Has("bad name"))
	zhtest.AssertNil(t, b.Sources("bad name"))
	zhtest.AssertEqual(t, "script-src 'self';", b.Remove("bad name").String())
	zhtest.AssertEqual(t, "script-src 'self';", b.RemoveSource("bad name", CSPSelf).String())
}

func TestCSPBuilder_DirectiveMethods(t *testing.T) {
	tests := []struct {
		name  string
		build func(*CSPBuilder) *CSPBuilder
		want  string
	}{
		{"ChildSrc", func(b *CSPBuilder) *CSPBuilder { return b.ChildSrc(CSPSelf) }, "child-src 'self';"},
		{"ConnectSrc", func(b *CSPBuilder) *CSPBuilder { return b.ConnectSrc(CSPSelf) }, "connect-src 'self';"},
		{"DefaultSrc", func(b *CSPBuilder) *CSPBuilder { return b.DefaultSrc(CSPSelf) }, "default-src 'self';"},
		{"FontSrc", func(b *CSPBuilder) *CSPBuilder { return b.FontSrc(CSPSelf) }, "font-src 'self';"},
		{"FrameSrc", func(b *CSPBuilder) *CSPBuilder { return b.FrameSrc(CSPSelf) }, "frame-src 'self';"},
		{"ImgSrc", func(b *CSPBuilder) *CSPBuilder { return b.ImgSrc(CSPSelf) }, "img-src 'self';"},
		{"ManifestSrc", func(b *CSPBuilder) *CSPBuilder { return b.ManifestSrc(CSPSelf) }, "manifest-src 'self';"},
		{"MediaSrc", func(b *CSPBuilder) *CSPBuilder { return b.MediaSrc(CSPSelf) }, "media-src 'self';"},
		{"ObjectSrc", func(b *CSPBuilder) *CSPBuilder { return b.ObjectSrc(CSPSelf) }, "object-src 'self';"},
		{"ScriptSrc", func(b *CSPBuilder) *CSPBuilder { return b.ScriptSrc(CSPSelf) }, "script-src 'self';"},
		{"ScriptSrcAttr", func(b *CSPBuilder) *CSPBuilder { return b.ScriptSrcAttr(CSPSelf) }, "script-src-attr 'self';"},
		{"ScriptSrcElem", func(b *CSPBuilder) *CSPBuilder { return b.ScriptSrcElem(CSPSelf) }, "script-src-elem 'self';"},
		{"StyleSrc", func(b *CSPBuilder) *CSPBuilder { return b.StyleSrc(CSPSelf) }, "style-src 'self';"},
		{"StyleSrcAttr", func(b *CSPBuilder) *CSPBuilder { return b.StyleSrcAttr(CSPSelf) }, "style-src-attr 'self';"},
		{"StyleSrcElem", func(b *CSPBuilder) *CSPBuilder { return b.StyleSrcElem(CSPSelf) }, "style-src-elem 'self';"},
		{"WorkerSrc", func(b *CSPBuilder) *CSPBuilder { return b.WorkerSrc(CSPSelf) }, "worker-src 'self';"},
		{"BaseURI", func(b *CSPBuilder) *CSPBuilder { return b.BaseURI(CSPSelf) }, "base-uri 'self';"},
		{"Sandbox", func(b *CSPBuilder) *CSPBuilder { return b.Sandbox("allow-scripts", "allow-forms") }, "sandbox allow-scripts allow-forms;"},
		{"FormAction", func(b *CSPBuilder) *CSPBuilder { return b.FormAction(CSPSelf) }, "form-action 'self';"},
		{"FrameAncestors", func(b *CSPBuilder) *CSPBuilder { return b.FrameAncestors(CSPNone) }, "frame-ancestors 'none';"},
		{"ReportURI", func(b *CSPBuilder) *CSPBuilder { return b.ReportURI("/csp-report") }, "report-uri /csp-report;"},
		{"ReportTo", func(b *CSPBuilder) *CSPBuilder { return b.ReportTo("csp-endpoint") }, "report-to csp-endpoint;"},
		{"UpgradeInsecureRequests", func(b *CSPBuilder) *CSPBuilder { return b.UpgradeInsecureRequests() }, "upgrade-insecure-requests;"},
		{"BlockAllMixedContent", func(b *CSPBuilder) *CSPBuilder { return b.BlockAllMixedContent() }, "block-all-mixed-content;"},
		{"RequireTrustedTypesFor", func(b *CSPBuilder) *CSPBuilder { return b.RequireTrustedTypesFor(CSPTrustedTypesScript) }, "require-trusted-types-for 'script';"},
		{"TrustedTypes", func(b *CSPBuilder) *CSPBuilder { return b.TrustedTypes(CSPNone) }, "trusted-types 'none';"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, tt.build(NewCSP()).String())
		})
	}
}

func TestCSPBuilder_NonceSource(t *testing.T) {
	policy := NewCSP().
		DefaultSrc(CSPSelf).
		ScriptSrc(CSPNonceSource, CSPStrictDynamic).
		String()
	zhtest.AssertEqual(t, "default-src 'self'; script-src 'nonce-{{nonce}}' 'strict-dynamic';", policy)

	middleware := New(Config{
		ContentSecurityPolicy:             policy,
		ContentSecurityPolicyNonceEnabled: true,
	})

	var nonce string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nonce = GetCSPNonce(r)
		w.WriteHeader(http.StatusOK)
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(middleware, handler, req)

	zhtest.AssertNotEmpty(t, nonce)
	zhtest.AssertWith(t, w).HeaderContains(
		httpx.HeaderContentSecurityPolicy,
		"script-src 'nonce-"+nonce+"' 'strict-dynamic'",
	)
}

func TestCSPBuilder_UsedByMiddleware(t *testing.T) {
	policy := DefaultCSP().Add(DirectiveImgSrc, "https://cdn.example.com").String()
	middleware := New(Config{ContentSecurityPolicy: policy})

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(middleware, handler, req)

	zhtest.AssertWith(t, w).
		HeaderContains(httpx.HeaderContentSecurityPolicy, "img-src 'self' https://cdn.example.com").
		HeaderContains(httpx.HeaderContentSecurityPolicy, "frame-ancestors 'none'").
		HeaderContains(httpx.HeaderContentSecurityPolicy, "default-src 'none'")
}

func TestCSPBuilder_NilReceiver(t *testing.T) {
	var b *CSPBuilder

	zhtest.AssertEqual(t, "", b.String())
	zhtest.AssertNil(t, b.Clone())
	zhtest.AssertFalse(t, b.Has(DirectiveScriptSrc))
	zhtest.AssertNil(t, b.Sources(DirectiveScriptSrc))
	zhtest.AssertNil(t, b.Remove(DirectiveScriptSrc))
	zhtest.AssertNil(t, b.RemoveSource(DirectiveScriptSrc, CSPSelf))
}

func TestCSPBuilder_ZeroValueOperations(t *testing.T) {
	var b CSPBuilder

	zhtest.AssertFalse(t, b.Has(DirectiveScriptSrc))
	zhtest.AssertNil(t, b.Sources(DirectiveScriptSrc))
	zhtest.AssertEqual(t, "", b.String())

	b.Remove(DirectiveScriptSrc)
	b.RemoveSource(DirectiveScriptSrc, CSPSelf)
	zhtest.AssertEqual(t, "", b.String())

	// Add lazily initializes the index on a zero-value builder.
	b.Add(DirectiveScriptSrc, CSPSelf)
	zhtest.AssertEqual(t, "script-src 'self';", b.String())
}

func TestCSPBuilder_DirectiveWithNoSources(t *testing.T) {
	b := NewCSP().ScriptSrc(CSPSelf, CSPUnsafeInline)
	b.Directive(DirectiveScriptSrc)

	zhtest.AssertTrue(t, b.Has(DirectiveScriptSrc))
	zhtest.AssertEqual(t, []string{}, b.Sources(DirectiveScriptSrc))
	zhtest.AssertEqual(t, "script-src;", b.String())

	var zero CSPBuilder
	zero.Directive(DirectiveUpgradeInsecureRequests)
	zhtest.AssertEqual(t, "upgrade-insecure-requests;", zero.String())
}

func TestCSPBuilder_AddWithoutSourcesDoesNotCreateDirective(t *testing.T) {
	var b CSPBuilder
	b.Add(DirectiveScriptSrc)
	b.Add(DirectiveScriptSrc, "", " ")

	zhtest.AssertFalse(t, b.Has(DirectiveScriptSrc))
	zhtest.AssertEqual(t, "", b.String())
}

func TestCSPBuilder_RemoveSourceEdgeCases(t *testing.T) {
	b := NewCSP().ScriptSrc(CSPSelf, CSPUnsafeInline)
	b.RemoveSource("SCRIPT-SRC", " "+CSPSelf+" ")
	zhtest.AssertEqual(t, "script-src 'unsafe-inline';", b.String())

	b.RemoveSource(DirectiveScriptSrc, "not-present")
	zhtest.AssertEqual(t, "script-src 'unsafe-inline';", b.String())

	// Keyword sources are matched case-insensitively.
	b.RemoveSource(DirectiveScriptSrc, "'UNSAFE-INLINE'")
	zhtest.AssertFalse(t, b.Has(DirectiveScriptSrc))

	// Other sources are matched exactly, including path case.
	c := NewCSP().ScriptSrc("https://example.com/App.js")
	c.RemoveSource(DirectiveScriptSrc, "https://example.com/app.js")
	zhtest.AssertEqual(t, "script-src https://example.com/App.js;", c.String())
	c.RemoveSource(DirectiveScriptSrc, "https://example.com/App.js")
	zhtest.AssertFalse(t, c.Has(DirectiveScriptSrc))

	// Removing a source from a valueless directive removes the directive.
	d := NewCSP().UpgradeInsecureRequests()
	d.RemoveSource(DirectiveUpgradeInsecureRequests, CSPSelf)
	zhtest.AssertFalse(t, d.Has(DirectiveUpgradeInsecureRequests))
	zhtest.AssertEqual(t, "", d.String())
}

func TestCSPBuilder_RemoveKeepsIndexConsistent(t *testing.T) {
	b := NewCSP().
		DefaultSrc(CSPSelf).
		ImgSrc(CSPSelf).
		ScriptSrc(CSPSelf).
		FontSrc(CSPSelf)

	b.Remove("IMG-SRC").Remove(DirectiveFontSrc)
	b.ScriptSrc(CSPNone)
	b.Add(DirectiveImgSrc, CSPSelf)

	zhtest.AssertEqual(t, "default-src 'self'; script-src 'none'; img-src 'self';", b.String())
}

func TestCSPBuilder_KeywordCaseCanonicalized(t *testing.T) {
	b := NewCSP().ScriptSrc("'NONE'", "'SELF'")
	zhtest.AssertEqual(t, "script-src 'self';", b.String())
	zhtest.AssertEqual(t, []string{CSPSelf}, b.Sources(DirectiveScriptSrc))

	// Adding a differently-cased 'none' to a populated directive is ignored.
	b.Add(DirectiveScriptSrc, "'None'")
	zhtest.AssertEqual(t, "script-src 'self';", b.String())

	// Repeated 'none' values collapse to one.
	c := NewCSP().ScriptSrc(CSPNone, "'NONE'")
	zhtest.AssertEqual(t, "script-src 'none';", c.String())

	// A differently-cased 'none' alone is normalized to the keyword.
	d := NewCSP().ScriptSrc("'NONE'")
	zhtest.AssertEqual(t, "script-src 'none';", d.String())
}

func TestCSPBuilder_SchemeCaseCanonicalized(t *testing.T) {
	b := NewCSP().ConnectSrc("WSS:")
	zhtest.AssertEqual(t, "connect-src wss:;", b.String())

	b.RemoveSource(DirectiveConnectSrc, "WSS:")
	zhtest.AssertFalse(t, b.Has(DirectiveConnectSrc))
}

func TestCSPBuilder_CloneIndependence(t *testing.T) {
	original := NewCSP().ScriptSrc(CSPSelf)
	clone := original.Clone()

	original.Add(DirectiveScriptSrc, CSPUnsafeInline)
	clone.Add(DirectiveScriptSrc, CSPUnsafeEval)

	zhtest.AssertEqual(t, []string{CSPSelf, CSPUnsafeInline}, original.Sources(DirectiveScriptSrc))
	zhtest.AssertEqual(t, []string{CSPSelf, CSPUnsafeEval}, clone.Sources(DirectiveScriptSrc))

	clone.Remove(DirectiveScriptSrc)
	zhtest.AssertTrue(t, original.Has(DirectiveScriptSrc))
	zhtest.AssertFalse(t, clone.Has(DirectiveScriptSrc))
}
