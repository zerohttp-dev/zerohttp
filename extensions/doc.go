// Package extensions provides optional interfaces for extending zerohttp functionality.
//
// These extensions allow you to plug in third-party implementations for features
// that require external dependencies, maintaining zerohttp's core zero-dependency
// philosophy while enabling advanced use cases.
//
// # Available Extensions
//
//   - [go.zerohttp.dev/zerohttp/v2/extensions/autocert] - Automatic TLS certificate
//     management (Let's Encrypt) via golang.org/x/crypto/acme/autocert
//
//   - [go.zerohttp.dev/zerohttp/v2/extensions/http3] - HTTP/3 support via
//     github.com/quic-go/quic-go/http3
//
//   - [go.zerohttp.dev/zerohttp/v2/extensions/webtransport] - WebTransport support
//     via github.com/quic-go/webtransport-go
//
//   - [go.zerohttp.dev/zerohttp/v2/extensions/websocket] - WebSocket support
//     via github.com/gorilla/websocket
//
// # Usage
//
// Extensions are configured via Config options:
//
//	import (
//	    zh "go.zerohttp.dev/zerohttp/v2"
//	    "go.zerohttp.dev/zerohttp/v2/extensions/autocert"
//	    "go.zerohttp.dev/zerohttp/v2/extensions/http3"
//	)
//
//	// HTTP/3 with autocert. The injected server must implement the optional
//	// autocert.ServerWithAutocert capability; quic-go's http3.Server needs an
//	// adapter for this.
//	var mgr autocert.Manager = myManager
//	app := zh.New(zh.Config{
//	    Extensions: zh.ExtensionsConfig{
//	        AutocertManager: mgr,
//	        HTTP3Server:     myHTTP3Adapter{server: quicServer},
//	    },
//	})
//
// Each extension package defines interfaces that third-party libraries can
// implement to integrate with zerohttp.
//
// # Optional Capabilities
//
// Optional capabilities use one pattern. The package that owns a capability
// defines a small interface for it, and the extension interfaces compose that
// capability with their required base interface:
//
//   - autocert.ServerWithAutocert: start a QUIC server with autocert.
//   - autocert.TLSConfigServer: let zerohttp manage a QUIC server's TLS config.
//   - ServerWithShutdown: drain open work before closing.
//
// Capabilities are injected through ExtensionsConfig fields. zerohttp checks
// optional interfaces with a type assertion at startup, so an adapter only
// implements the capabilities it supports.
package extensions
