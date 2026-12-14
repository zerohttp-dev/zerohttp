package mtls

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net/http"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func newNamedTestCA(t *testing.T, commonName string) *testCA {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	zhtest.AssertNoError(t, err)

	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: commonName},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	zhtest.AssertNoError(t, err)
	cert, err := x509.ParseCertificate(der)
	zhtest.AssertNoError(t, err)

	return &testCA{cert: cert, key: key}
}

func newIntermediateCA(t *testing.T, root *testCA) *x509.Certificate {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	zhtest.AssertNoError(t, err)

	template := &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		Subject:               pkix.Name{CommonName: "Intermediate CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, root.cert, key.Public(), root.key)
	zhtest.AssertNoError(t, err)
	cert, err := x509.ParseCertificate(der)
	zhtest.AssertNoError(t, err)
	return cert
}

func testRequestWithVerifiedChain(peers, chain []*x509.Certificate) *http.Request {
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	req.TLS = &tls.ConnectionState{PeerCertificates: peers}
	if chain != nil {
		req.TLS.VerifiedChains = [][]*x509.Certificate{chain}
	}
	return req
}

func TestMTLS_RevokedIntermediateRejected(t *testing.T) {
	root := newNamedTestCA(t, "Root CA")
	intermediate := newIntermediateCA(t, root)
	crl := root.crl(t, time.Now().Add(time.Hour), intermediate.SerialNumber.Int64())

	leaf := testClientCertFromCA(intermediate, 9)
	handler := &certHandler{}
	req := testRequestWithVerifiedChain(
		[]*x509.Certificate{leaf, intermediate},
		[]*x509.Certificate{leaf, intermediate, root.cert},
	)

	w := zhtest.TestMiddlewareWithHandler(New(Config{
		CRL:        crl,
		CRLIssuers: root.issuers(),
	}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusForbidden)
	zhtest.AssertWith(t, w).ProblemDetailDetail("client certificate revoked")
	zhtest.AssertFalse(t, handler.called)
}

func TestMTLS_CRLSerialDoesNotMatchAnotherIssuer(t *testing.T) {
	caA := newNamedTestCA(t, "CA A")
	caB := newNamedTestCA(t, "CA B")
	crl := caA.crl(t, time.Now().Add(time.Hour), 7)

	// The leaf has the same serial as the revocation entry, but was issued by
	// a different CA.
	leaf := testClientCertFromCA(caB.cert, 7)
	handler := &certHandler{}
	req := testRequestWithVerifiedChain(
		[]*x509.Certificate{leaf},
		[]*x509.Certificate{leaf, caB.cert},
	)

	w := zhtest.TestMiddlewareWithHandler(New(Config{
		CRL:        crl,
		CRLIssuers: caA.issuers(),
	}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK)
	zhtest.AssertTrue(t, handler.called)
}
