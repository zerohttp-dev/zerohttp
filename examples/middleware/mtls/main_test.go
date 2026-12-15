package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"os"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func testApp(t *testing.T) http.Handler {
	t.Helper()
	app, err := newApp()
	if err != nil {
		t.Fatalf("newApp: %v", err)
	}
	return app
}

func loadClientCertificate(t *testing.T, path string) *x509.Certificate {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		t.Fatalf("no PEM block in %s", path)
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return cert
}

func mtlsRequest(cert *x509.Certificate) *http.Request {
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	if cert != nil {
		req.TLS = &tls.ConnectionState{
			HandshakeComplete: true,
			PeerCertificates:  []*x509.Certificate{cert},
			VerifiedChains:    [][]*x509.Certificate{{cert}},
		}
	}
	return req
}

func TestValidClientCertificate(t *testing.T) {
	cert := loadClientCertificate(t, "certs/client.pem")
	w := zhtest.Serve(testApp(t), mtlsRequest(cert))
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("common", "client").
		JSONPathEqual("serial", "1001").
		JSONPathEqual("issuer", "zerohttp mTLS Example CA").
		JSONPathEqual("message", "hello client")
}

func TestRevokedClientCertificate(t *testing.T) {
	cert := loadClientCertificate(t, "certs/revoked-client.pem")
	w := zhtest.Serve(testApp(t), mtlsRequest(cert))
	zhtest.AssertWith(t, w).
		Status(http.StatusForbidden).
		IsProblemDetail().
		ProblemDetailDetail("client certificate revoked")
}

func TestMissingClientCertificate(t *testing.T) {
	w := zhtest.Serve(testApp(t), mtlsRequest(nil))
	zhtest.AssertWith(t, w).
		Status(http.StatusForbidden).
		IsProblemDetail().
		ProblemDetailDetail("client certificate required")
}
