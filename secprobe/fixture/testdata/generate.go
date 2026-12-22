//go:build ignore

// Command generate creates the published test certificates and CRLs for the
// fixture. Everything it writes is an obvious fake for loopback tests and must
// never be used for anything else.
//
// Run from this directory:
//
//	go run generate.go
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"time"
)

func main() {
	now := time.Now()
	notBefore := now.Add(-time.Hour)
	notAfter := now.AddDate(10, 0, 0)

	caKey := newKey()
	caTemplate := &x509.Certificate{
		SerialNumber:          newSerial(),
		Subject:               pkix.Name{CommonName: "Secprobe Test CA"},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign |
			x509.KeyUsageCRLSign |
			x509.KeyUsageDigitalSignature,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	must(err)
	caCert, err := x509.ParseCertificate(caDER)
	must(err)

	serverKey := newKey()
	serverTemplate := &x509.Certificate{
		SerialNumber: newSerial(),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	}
	serverDER, err := x509.CreateCertificate(rand.Reader, serverTemplate, caCert, &serverKey.PublicKey, caKey)
	must(err)

	clientKey := newKey()
	clientTemplate := &x509.Certificate{
		SerialNumber: newSerial(),
		Subject:      pkix.Name{CommonName: "secprobe-client"},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	clientDER, err := x509.CreateCertificate(rand.Reader, clientTemplate, caCert, &clientKey.PublicKey, caKey)
	must(err)
	clientCert, err := x509.ParseCertificate(clientDER)
	must(err)

	writeCertificate("ca.pem", caDER)
	writeKey("ca-key.pem", caKey)
	writeCertificate("server.pem", serverDER)
	writeKey("server-key.pem", serverKey)
	writeCertificate("client.pem", clientDER)
	writeKey("client-key.pem", clientKey)

	// The valid CRLs live as long as the CA. A short next-update turns the
	// fixture into a time bomb: the mTLS cases start failing on the next day.
	// crl-expired.pem is deliberately outside its validity window.
	writeCRL("crl-empty.pem", 1, now.Add(-time.Hour), notAfter, caCert, caKey, nil)
	writeCRL("crl-revoked.pem", 2, now.Add(-time.Hour), notAfter, caCert, caKey,
		[]x509.RevocationListEntry{{
			SerialNumber:   clientCert.SerialNumber,
			RevocationTime: now.Add(-time.Hour),
		}})
	writeCRL("crl-expired.pem", 3, now.Add(-48*time.Hour), now.Add(-24*time.Hour), caCert, caKey, nil)

	fmt.Println("wrote certificates and CRLs")
}

func newKey() *ecdsa.PrivateKey {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(err)
	return key
}

func newSerial() *big.Int {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, limit)
	must(err)
	return serial
}

func writeCertificate(name string, der []byte) {
	writePEM(name, "CERTIFICATE", der)
}

func writeKey(name string, key *ecdsa.PrivateKey) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	must(err)
	writePEM(name, "PRIVATE KEY", der)
}

func writeCRL(name string, number int64, thisUpdate, nextUpdate time.Time, caCert *x509.Certificate, caKey *ecdsa.PrivateKey, entries []x509.RevocationListEntry) {
	template := &x509.RevocationList{
		Number:                    big.NewInt(number),
		ThisUpdate:                thisUpdate,
		NextUpdate:                nextUpdate,
		RevokedCertificateEntries: entries,
	}
	der, err := x509.CreateRevocationList(rand.Reader, template, caCert, caKey)
	must(err)
	writePEM(name, "X509 CRL", der)
}

func writePEM(name, blockType string, der []byte) {
	file, err := os.Create(name)
	must(err)
	defer file.Close()
	must(pem.Encode(file, &pem.Block{Type: blockType, Bytes: der}))
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
