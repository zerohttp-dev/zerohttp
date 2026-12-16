// Package securityheaders provides security header middleware.
//
// Sets recommended security headers by default including:
//   - Content-Security-Policy
//   - X-Content-Type-Options
//   - X-Frame-Options
//   - Strict-Transport-Security (HSTS)
//   - Referrer-Policy
//   - Permissions-Policy
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/securityheaders"
//
//	// Use defaults (recommended security headers)
//	app.Use(securityheaders.New())
//
//	// Custom CSP
//	app.Use(securityheaders.New(securityheaders.Config{
//	    ContentSecurityPolicy: "default-src 'self'; script-src 'self' 'unsafe-inline'",
//	    StrictTransportSecurity: securityheaders.StrictTransportSecurity{
//	        MaxAge: 31536000,
//	    },
//	}))
//
// # CSP Builder
//
// Customize the default policy without copying the full directive string:
//
//	app.Use(securityheaders.New(securityheaders.Config{
//	    ContentSecurityPolicy: securityheaders.DefaultCSP().
//	        Add(securityheaders.DirectiveImgSrc, "https://cdn.example.com").
//	        Add(securityheaders.DirectiveScriptSrc, "https://cdn.example.com").
//	        String(),
//	}))
//
// Named directive methods replace a directive's sources, while Add appends to
// an existing directive. Start from an empty policy with NewCSP. Directive
// names and source expressions are exported as constants such as
// DirectiveImgSrc and CSPSelf, so policies can be built without string
// literals:
//
//	policy := securityheaders.NewCSP().
//	    DefaultSrc(securityheaders.CSPSelf).
//	    ScriptSrc(securityheaders.CSPSelf, securityheaders.CSPUnsafeInline).
//	    String()
//
// # CSP Nonces
//
// Enable nonce generation for inline scripts:
//
//	app.Use(securityheaders.New(securityheaders.Config{
//	    ContentSecurityPolicy:             securityheaders.NewCSP().
//	        ScriptSrc(securityheaders.CSPNonceSource).
//	        String(),
//	    ContentSecurityPolicyNonceEnabled: true,
//	}))
//
//	// Access nonce in handler:
//	nonce := r.Context().Value(securityheaders.CSPNonceContextKey)
package securityheaders
