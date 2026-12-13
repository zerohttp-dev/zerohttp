// This file provides HTTP/3 server support. See [Server.Start].

package zerohttp

import (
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
// Servers that do not expose their TLS config are left untouched, and a QUIC
// server's config is only created when manager is non-nil (see
// applyQUICTLSConfig).
func (s *Server) applyHTTP3TLSConfig(manager autocert.Manager) {
	if s.http3Server != nil {
		if applier, ok := s.http3Server.(autocert.TLSConfigServer); ok {
			applyQUICTLSConfig(s.tlsOptions, applier, manager)
		}
	}
	if s.webTransportServer != nil {
		if applier, ok := s.webTransportServer.(autocert.TLSConfigServer); ok {
			applyQUICTLSConfig(s.tlsOptions, applier, manager)
		}
	}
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
