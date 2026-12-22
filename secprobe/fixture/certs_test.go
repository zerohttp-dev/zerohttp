package fixture

import (
	"crypto/x509"
	"encoding/pem"
	"testing"
	"time"
)

// TestPublishedCRLsHaveUsableValidity catches fixture CRLs that expire and
// turn the mTLS corpus into a scheduled CI failure. The generator must keep
// the valid CRLs alive for as long as the test CA.
func TestPublishedCRLsHaveUsableValidity(t *testing.T) {
	now := time.Now()

	for _, name := range []string{"empty", "revoked"} {
		crl := parseTestCRL(t, name)
		if !crl.NextUpdate.After(now) {
			t.Errorf("%s CRL expired at %s", name, crl.NextUpdate)
		}
		if crl.ThisUpdate.After(now) {
			t.Errorf("%s CRL is not valid yet: thisUpdate %s", name, crl.ThisUpdate)
		}
	}

	expired := parseTestCRL(t, "expired")
	if expired.NextUpdate.After(now) {
		t.Errorf("expired CRL nextUpdate %s is not in the past", expired.NextUpdate)
	}
}

func parseTestCRL(t *testing.T, name string) *x509.RevocationList {
	t.Helper()

	data, err := TestCRL(name)
	if err != nil {
		t.Fatalf("TestCRL(%q): %v", name, err)
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "X509 CRL" {
		t.Fatalf("TestCRL(%q): no X509 CRL PEM block", name)
	}
	crl, err := x509.ParseRevocationList(block.Bytes)
	if err != nil {
		t.Fatalf("TestCRL(%q): parse: %v", name, err)
	}
	return crl
}
