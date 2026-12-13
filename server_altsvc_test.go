package zerohttp

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestBuildAltSvcHeader(t *testing.T) {
	tests := []struct {
		name       string
		configured bool
		cfg        HTTP3AltSvcConfig
		addr       string
		want       string
	}{
		{
			name: "not configured",
			addr: "localhost:8443",
		},
		{
			name:       "disabled",
			configured: true,
			cfg:        HTTP3AltSvcConfig{Enabled: new(false)},
			addr:       "localhost:8443",
		},
		{
			name:       "derived port",
			configured: true,
			addr:       "localhost:8443",
			want:       `h3=":8443"; ma=86400`,
		},
		{
			name:       "empty address",
			configured: true,
			want:       `h3=":443"; ma=86400`,
		},
		{
			name:       "address without port",
			configured: true,
			addr:       "localhost",
			want:       `h3=":443"; ma=86400`,
		},
		{
			name:       "explicit port",
			configured: true,
			cfg:        HTTP3AltSvcConfig{Port: "9443"},
			addr:       "localhost:8443",
			want:       `h3=":9443"; ma=86400`,
		},
		{
			name:       "explicit port with colon",
			configured: true,
			cfg:        HTTP3AltSvcConfig{Port: ":9443"},
			addr:       "localhost:8443",
			want:       `h3=":9443"; ma=86400`,
		},
		{
			name:       "custom max age",
			configured: true,
			cfg:        HTTP3AltSvcConfig{MaxAge: time.Hour},
			addr:       "localhost:8443",
			want:       `h3=":8443"; ma=3600`,
		},
		{
			name:       "sub second max age",
			configured: true,
			cfg:        HTTP3AltSvcConfig{MaxAge: 500 * time.Millisecond},
			addr:       "localhost:8443",
			want:       `h3=":8443"; ma=1`,
		},
		{
			name:       "negative max age",
			configured: true,
			cfg:        HTTP3AltSvcConfig{MaxAge: -time.Hour},
			addr:       "localhost:8443",
			want:       `h3=":8443"; ma=86400`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, buildAltSvcHeader(tt.configured, tt.cfg, tt.addr))
		})
	}
}

func TestServer_AltSvcOnHTTPS(t *testing.T) {
	s := New(Config{
		TLS: TLSConfig{
			Addr:     "localhost:8443",
			CertFile: "cert.pem",
			KeyFile:  "key.pem",
		},
		Extensions: ExtensionsConfig{
			HTTP3Server: &mockHTTP3Server{},
		},
	})

	rec := httptest.NewRecorder()
	s.tlsServer.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertEqual(t, `h3=":8443"; ma=86400`, rec.Header().Get(httpx.HeaderAltSvc))

	// Plain HTTP does not advertise HTTP/3.
	rec = httptest.NewRecorder()
	s.server.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderAltSvc))
}

func TestServer_AltSvcDisabled(t *testing.T) {
	s := New(Config{
		TLS: TLSConfig{
			Addr:     "localhost:8443",
			CertFile: "cert.pem",
			KeyFile:  "key.pem",
		},
		Extensions: ExtensionsConfig{
			HTTP3Server: &mockHTTP3Server{},
			HTTP3AltSvc: HTTP3AltSvcConfig{Enabled: new(false)},
		},
	})

	rec := httptest.NewRecorder()
	s.tlsServer.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderAltSvc))
}

func TestServer_AltSvcCustomConfig(t *testing.T) {
	s := New(Config{
		TLS: TLSConfig{
			Addr:     "localhost:8443",
			CertFile: "cert.pem",
			KeyFile:  "key.pem",
		},
		Extensions: ExtensionsConfig{
			HTTP3Server: &mockHTTP3Server{},
			HTTP3AltSvc: HTTP3AltSvcConfig{
				Port:   "9443",
				MaxAge: time.Hour,
			},
		},
	})

	rec := httptest.NewRecorder()
	s.tlsServer.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertEqual(t, `h3=":9443"; ma=3600`, rec.Header().Get(httpx.HeaderAltSvc))
}

func TestServer_AltSvcWithWebTransportOnly(t *testing.T) {
	s := New(Config{
		TLS: TLSConfig{
			Addr:     "localhost:8443",
			CertFile: "cert.pem",
			KeyFile:  "key.pem",
		},
		Extensions: ExtensionsConfig{
			WebTransportServer: &mockWebTransportServer{},
		},
	})

	rec := httptest.NewRecorder()
	s.tlsServer.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertEqual(t, `h3=":8443"; ma=86400`, rec.Header().Get(httpx.HeaderAltSvc))
}

func TestServer_AltSvcWithoutHTTP3Server(t *testing.T) {
	s := New(Config{
		TLS: TLSConfig{
			Addr:     "localhost:8443",
			CertFile: "cert.pem",
			KeyFile:  "key.pem",
		},
	})

	rec := httptest.NewRecorder()
	s.tlsServer.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderAltSvc))
}

func TestServer_AltSvcUsesBoundTLSPort(t *testing.T) {
	certFile, keyFile := writeTestCertFiles(t)
	h3Server := newBlockingHTTP3Server()

	s := New(Config{
		HTTP: HTTPConfig{Enabled: new(false)},
		TLS: TLSConfig{
			Addr:     "127.0.0.1:0",
			CertFile: certFile,
			KeyFile:  keyFile,
		},
		Extensions: ExtensionsConfig{HTTP3Server: h3Server},
	})

	done := make(chan error, 1)
	go func() { done <- s.Start(context.Background()) }()

	waitUntil(t, func() bool {
		return s.ListenerTLSAddr() != nil && h3Server.wasStarted()
	})

	addr := s.ListenerTLSAddr().String()
	_, port, err := net.SplitHostPort(addr)
	zhtest.AssertNoError(t, err)

	client := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // test client
	}}
	resp, err := client.Get("https://" + addr + "/")
	zhtest.AssertNoError(t, err)
	_ = resp.Body.Close()

	zhtest.AssertEqual(t, `h3=":`+port+`"; ma=86400`, resp.Header.Get(httpx.HeaderAltSvc))

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	zhtest.AssertNoError(t, s.Shutdown(ctx))

	select {
	case err := <-done:
		zhtest.AssertNoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for Start to return")
	}
}

func TestServer_AltSvcHandlerOverride(t *testing.T) {
	s := New(Config{
		TLS: TLSConfig{
			Addr:     "localhost:8443",
			CertFile: "cert.pem",
			KeyFile:  "key.pem",
		},
		Extensions: ExtensionsConfig{
			HTTP3Server: &mockHTTP3Server{},
		},
	})

	s.GET("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderAltSvc, `h3=":443"; ma=60`)
	}))

	rec := httptest.NewRecorder()
	s.tlsServer.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertEqual(t, `h3=":443"; ma=60`, rec.Header().Get(httpx.HeaderAltSvc))
}
