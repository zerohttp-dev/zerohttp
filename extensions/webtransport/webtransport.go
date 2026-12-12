package webtransport

import (
	"go.zerohttp.dev/zerohttp/v2/extensions"
	"go.zerohttp.dev/zerohttp/v2/extensions/autocert"
)

// Server is the interface that WebTransport servers must implement
// to be used with zerohttp. Users can inject their own WebTransport implementation
// (e.g., github.com/quic-go/webtransport-go).
type Server interface {
	// ListenAndServe starts the WebTransport server using its TLS config.
	// Use this instead of ListenAndServeTLS when the certificate is loaded in
	// memory, for example from a secret manager.
	ListenAndServe() error

	// ListenAndServeTLS starts the WebTransport server with the provided certificate and key.
	// Certificate files are in PEM format.
	ListenAndServeTLS(certFile, keyFile string) error

	// Close immediately closes the WebTransport server, terminating open sessions.
	Close() error
}

// ServerWithShutdown is an optional interface for WebTransport servers that
// can drain open sessions before closing. It composes the shared
// [extensions.ServerWithShutdown] capability with [Server]. Start prefers
// Shutdown during a graceful server shutdown and falls back to Close when the
// server does not implement it or when the shutdown context expires.
type ServerWithShutdown interface {
	Server
	extensions.ServerWithShutdown
}

// ServerWithAutocert is an optional interface for WebTransport servers that support
// automatic certificate management via autocert.Manager. It composes the
// shared [autocert.ServerWithAutocert] capability with [Server].
//
// webtransport-go's Server has no ListenAndServeTLSWithAutocert method, so use
// an adapter that implements this interface for AutoTLS.
type ServerWithAutocert interface {
	Server
	autocert.ServerWithAutocert
}

// ServerWithTLSConfig is an optional interface for WebTransport servers whose
// *tls.Config zerohttp manages. When an injected server implements it,
// zerohttp applies the TLSConfig options (versions, curves, session tickets,
// NextProtos excluded) so WebTransport uses the same TLS settings as HTTPS,
// and provides the autocert GetCertificate when it creates the config.
type ServerWithTLSConfig interface {
	Server
	autocert.TLSConfigServer
}
