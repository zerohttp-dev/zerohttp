// This file provides HTTP/3 server support. See [Server.Start].

package zerohttp

import (
	"crypto/tls"
	"fmt"
	"net/http"
	"reflect"

	"go.zerohttp.dev/zerohttp/v2/extensions/autocert"
	"go.zerohttp.dev/zerohttp/v2/extensions/http3"
	"go.zerohttp.dev/zerohttp/v2/extensions/webtransport"
)

// applyHTTP3TLSConfig copies the TLS options from the server's TLSConfig to
// the HTTP/3 and WebTransport servers' TLS configs. Without it those servers
// would enforce different TLS settings than the HTTPS server: they build their
// own tls.Config, so MinVersion, CurvePreferences, SessionTicketsDisabled and
// the rest would silently not apply to HTTP/3 traffic.
//
// Servers that do not expose their TLS config are left untouched. Start rejects
// those servers when TLS options are configured, or when AutoTLS cannot reach
// them through the ServerWithAutocert capability; see validateQUICTLSConfig.
func (s *Server) applyHTTP3TLSConfig(manager autocert.Manager) {
	var base *tls.Config
	if s.tlsServer != nil {
		base = s.tlsServer.TLSConfig
	}
	if s.http3Server != nil {
		if applier, ok := s.http3Server.(autocert.TLSConfigServer); ok {
			applyQUICTLSConfig(base, s.tlsOptions, applier, manager)
		}
	}
	if s.webTransportServer != nil {
		if applier, ok := s.webTransportServer.(autocert.TLSConfigServer); ok {
			applyQUICTLSConfig(base, s.tlsOptions, applier, manager)
		}
	}
}

// validateQUICTLSConfig fails startup when a configured QUIC server cannot
// receive the TLS options or the AutoTLS certificate hook. A server without the
// optional TLSConfigServer capability keeps its own TLS config, so applying
// options silently would let HTTPS enforce settings such as mTLS while HTTP/3
// does not.
func (s *Server) validateQUICTLSConfig(autoTLS bool) error {
	applyOptions := hasQUICTLSConfigOptions(s.tlsOptions) || hasTLSSecurityOptions(s.tlsServer)

	for _, quic := range []struct {
		name   string
		server any
	}{
		{"HTTP/3", s.http3Server},
		{"WebTransport", s.webTransportServer},
	} {
		if quic.server == nil {
			continue
		}
		if _, ok := quic.server.(autocert.TLSConfigServer); ok {
			continue
		}
		if applyOptions {
			return fmt.Errorf(
				"%s server does not implement autocert.TLSConfigServer, so the configured TLS options (including mTLS) cannot be applied to %s traffic; wrap the server in an adapter that implements GetTLSConfig and SetTLSConfig, or remove the TLS options",
				quic.name, quic.name)
		}
		if autoTLS {
			if _, ok := quic.server.(autocert.ServerWithAutocert); ok {
				continue
			}
			return fmt.Errorf(
				"%s server does not implement autocert.TLSConfigServer or autocert.ServerWithAutocert, so AutoTLS cannot provide certificates to %s; use an adapter that implements one of them",
				quic.name, quic.name)
		}
	}
	return nil
}

// hasQUICTLSConfigOptions reports whether TLS options that must be propagated
// to QUIC servers are configured. NextProtos is excluded because QUIC keeps its
// own "h3" ALPN entry.
func hasQUICTLSConfigOptions(cfg TLSConfig) bool {
	return cfg.MinVersion != 0 ||
		cfg.MaxVersion != 0 ||
		cfg.CipherSuites != nil ||
		cfg.CurvePreferences != nil ||
		cfg.SessionTicketsDisabled ||
		cfg.ClientAuth != tls.NoClientCert ||
		cfg.ClientCAs != nil
}

// hasTLSSecurityOptions reports whether the HTTPS server's own tls.Config
// carries settings that QUIC must receive. This catches the
// DefaultTLSServer-as-a-base pattern, where callers set client authentication
// or verification hooks directly on TLS.Server.TLSConfig.
func hasTLSSecurityOptions(srv *http.Server) bool {
	if srv == nil || srv.TLSConfig == nil {
		return false
	}
	tc := srv.TLSConfig
	return tc.ClientAuth != tls.NoClientCert ||
		tc.ClientCAs != nil ||
		tc.VerifyPeerCertificate != nil ||
		tc.VerifyConnection != nil ||
		tc.GetConfigForClient != nil ||
		tc.SessionTicketsDisabled ||
		len(tc.Certificates) > 0 ||
		tc.GetCertificate != nil
}

// sharesHTTP3Server reports whether the configured HTTP/3 and WebTransport
// extensions wrap the same underlying HTTP/3 server. Adapters expose that
// server through optional interfaces; without them zerohttp cannot tell the
// servers apart and starts both.
func (s *Server) sharesHTTP3Server() bool {
	if s.http3Server == nil || s.webTransportServer == nil {
		return false
	}
	h3Adapter, ok := s.http3Server.(http3.ServerWithUnderlying)
	if !ok {
		return false
	}
	wtAdapter, ok := s.webTransportServer.(webtransport.ServerWithHTTP3)
	if !ok {
		return false
	}
	a, b := h3Adapter.UnderlyingServer(), wtAdapter.HTTP3Server()
	av, bv := reflect.ValueOf(a), reflect.ValueOf(b)
	if !av.IsValid() || !bv.IsValid() || av.Kind() != reflect.Pointer || bv.Kind() != reflect.Pointer {
		return false
	}
	return av.Type() == bv.Type() && av.Pointer() == bv.Pointer()
}
