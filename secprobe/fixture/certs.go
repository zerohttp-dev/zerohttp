package fixture

import (
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/pem"
	"fmt"
)

// The test certificates are obvious fakes for loopback fixtures. They are
// published with the repository and must never be used for anything else.

//go:embed testdata/ca.pem
var testCAPEM []byte

//go:embed testdata/server.pem
var testServerCertificatePEM []byte

//go:embed testdata/server-key.pem
var testServerKeyPEM []byte

//go:embed testdata/crl-empty.pem
var testCRLEmptyPEM []byte

//go:embed testdata/crl-revoked.pem
var testCRLRevokedPEM []byte

//go:embed testdata/crl-expired.pem
var testCRLExpiredPEM []byte

// TestServerCertificate returns the fixture's TLS server certificate.
func TestServerCertificate() (tls.Certificate, error) {
	certificate, err := tls.X509KeyPair(testServerCertificatePEM, testServerKeyPEM)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("fixture server certificate: %w", err)
	}
	return certificate, nil
}

// TestClientCAPool returns the CA pool used to verify client certificates for
// the mtls profile.
func TestClientCAPool() (*x509.CertPool, error) {
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(testCAPEM) {
		return nil, fmt.Errorf("fixture CA: no certificates")
	}
	return pool, nil
}

// TestCA returns the parsed fixture CA certificate.
func TestCA() (*x509.Certificate, error) {
	block, _ := pem.Decode(testCAPEM)
	if block == nil {
		return nil, fmt.Errorf("fixture CA: no PEM block")
	}
	certificate, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("fixture CA: %w", err)
	}
	return certificate, nil
}

// TestCRL returns one of the published revocation lists by name: "empty",
// "revoked", or "expired".
func TestCRL(name string) ([]byte, error) {
	switch name {
	case "empty":
		return testCRLEmptyPEM, nil
	case "revoked":
		return testCRLRevokedPEM, nil
	case "expired":
		return testCRLExpiredPEM, nil
	default:
		return nil, fmt.Errorf("fixture CRL: unknown list %q", name)
	}
}
