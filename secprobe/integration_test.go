package testkit_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"go.zerohttp.dev/secprobe/fixture"
	"go.zerohttp.dev/secprobe/runner"
)

func TestMVPFixtureCases(t *testing.T) {
	server := httptest.NewServer(fixture.New(fixture.Options{}))
	defer server.Close()

	results, err := runner.Run(context.Background(), runner.Options{
		BaseURL:  server.URL,
		CasesDir: "cases",
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, result := range results {
		if result.Passed() {
			continue
		}
		if result.Err != nil {
			t.Errorf("%s: %v", result.Case.ID, result.Err)
		}
		for _, failure := range result.Failures {
			t.Errorf("%s: %s", result.Case.ID, failure)
		}
	}

	const wantCases = 718
	if len(results) != wantCases {
		t.Fatalf("ran %d cases, want %d", len(results), wantCases)
	}
}

// TestNegativeControl disables one middleware group at a time and proves that
// every non-exempt case guarding the group fails. Unrelated groups must keep
// passing.
func TestNegativeControl(t *testing.T) {
	for _, group := range fixture.MiddlewareGroups {
		t.Run(group, func(t *testing.T) {
			server := httptest.NewServer(fixture.New(fixture.Options{
				DisabledGroups: []string{group},
			}))
			defer server.Close()

			results, err := runner.Run(context.Background(), runner.Options{
				BaseURL:  server.URL,
				CasesDir: "cases",
			})
			if err != nil {
				t.Fatal(err)
			}

			result := runner.SummarizeNegative(group, results)
			if result.RunErr != nil {
				t.Fatal(result.RunErr)
			}
			if result.SkippedResult() {
				t.Skip(result.SkipReason)
			}
			if result.OutsideFailures > 0 {
				t.Errorf("cases failed while %s was disabled: %v", group, result.OutsideFailureIDs)
			}
			if result.GuardPasses > 0 {
				t.Errorf("guarding cases still passed while %s was disabled: %v", group, result.UnexpectedPasses)
			}
			if result.GuardFailures == 0 {
				t.Fatalf("disabling %s produced no guarding-case failures", group)
			}
		})
	}
}

func TestTLSProfile(t *testing.T) {
	certificate, err := fixture.TestServerCertificate()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(fixture.New(fixture.Options{
		Profiles: []string{"tls"},
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{certificate}}
	server.StartTLS()
	defer server.Close()

	port := server.Listener.Addr().(*net.TCPAddr).Port
	dir := t.TempDir()
	copyTestFile(t, filepath.Join("fixture", "testdata", "ca.pem"), filepath.Join(dir, "ca.pem"))
	manifest := loadTestManifest(t, dir, `{
  "contractVersion": 1,
  "name": "zerohttp",
  "capabilities": ["framing"],
  "disableEnv": "SECPROBE_DISABLE",
  "profiles": {
    "tls": {"portOffset": 1, "caFile": "ca.pem"}
  }
}`)
	casesDir := writeTestCases(t, "tls", `{
  "version": 1,
  "id": "framing-tls-meta-001",
  "name": "tls meta",
  "group": "framing",
  "severity": "low",
  "references": ["RFC 8446"],
  "profiles": ["tls"],
  "endpoint": "/tests/meta",
  "request": {"method": "GET"},
  "expect": {"status": 200}
}`)

	results, err := runner.Run(context.Background(), runner.Options{
		BaseURL:  fmt.Sprintf("http://127.0.0.1:%d", port-1),
		CasesDir: casesDir,
		Manifest: manifest,
		Profile:  "tls",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || !results[0].Passed() {
		t.Fatalf("tls profile results = %+v", results)
	}
}

func TestMTLSProfile(t *testing.T) {
	certificate, err := fixture.TestServerCertificate()
	if err != nil {
		t.Fatal(err)
	}
	clientCAs, err := fixture.TestClientCAPool()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(fixture.New(fixture.Options{
		Profiles: []string{"mtls"},
	}))
	server.TLS = &tls.Config{
		Certificates: []tls.Certificate{certificate},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    clientCAs,
	}
	server.StartTLS()
	defer server.Close()

	port := server.Listener.Addr().(*net.TCPAddr).Port
	dir := t.TempDir()
	for _, name := range []string{"ca.pem", "client.pem", "client-key.pem"} {
		copyTestFile(t, filepath.Join("fixture", "testdata", name), filepath.Join(dir, name))
	}
	manifest := loadTestManifest(t, dir, `{
  "contractVersion": 1,
  "name": "zerohttp",
  "capabilities": ["framing"],
  "disableEnv": "SECPROBE_DISABLE",
  "profiles": {
    "mtls": {
      "portOffset": 2,
      "caFile": "ca.pem",
      "clientCertificateFile": "client.pem",
      "clientKeyFile": "client-key.pem"
    }
  }
}`)
	casesDir := writeTestCases(t, "mtls", `{
  "version": 1,
  "id": "framing-mtls-meta-001",
  "name": "mtls meta",
  "group": "framing",
  "severity": "low",
  "references": ["RFC 8446"],
  "profiles": ["mtls"],
  "endpoint": "/tests/meta",
  "request": {"method": "GET"},
  "expect": {"status": 200}
}`)

	results, err := runner.Run(context.Background(), runner.Options{
		BaseURL:  fmt.Sprintf("http://127.0.0.1:%d", port-2),
		CasesDir: casesDir,
		Manifest: manifest,
		Profile:  "mtls",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || !results[0].Passed() {
		t.Fatalf("mtls profile results = %+v", results)
	}

	// A client that trusts the server but presents no certificate must be
	// rejected during the handshake.
	roots := x509.NewCertPool()
	caPEM, err := os.ReadFile(filepath.Join(dir, "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	if !roots.AppendCertsFromPEM(caPEM) {
		t.Fatal("bad CA")
	}
	client := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: roots},
	}}
	if _, err := client.Get(fmt.Sprintf("https://127.0.0.1:%d/tests/meta", port)); err == nil {
		t.Fatal("request without a client certificate succeeded")
	}
}

func loadTestManifest(t *testing.T, dir, body string) *runner.Manifest {
	t.Helper()
	path := filepath.Join(dir, "fixture.json")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest, err := runner.LoadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	return manifest
}

func writeTestCases(t *testing.T, name, body string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "case.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func copyTestFile(t *testing.T, source, target string) {
	t.Helper()
	body, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, body, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTLSProfileCorpus(t *testing.T) {
	certificate, err := fixture.TestServerCertificate()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(fixture.New(fixture.Options{
		Profiles: []string{"tls"},
	}))
	server.TLS = &tls.Config{
		Certificates: []tls.Certificate{certificate},
		NextProtos:   []string{"http/1.1"},
	}
	server.StartTLS()
	defer server.Close()

	manifest, err := runner.LoadManifest("fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	port := server.Listener.Addr().(*net.TCPAddr).Port
	results, err := runner.Run(context.Background(), runner.Options{
		BaseURL:  fmt.Sprintf("http://127.0.0.1:%d", port-1),
		CasesDir: "cases",
		Manifest: manifest,
		Profile:  "tls",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range results {
		if result.Passed() {
			continue
		}
		if result.Err != nil {
			t.Errorf("%s: %v", result.Case.ID, result.Err)
		}
		for _, failure := range result.Failures {
			t.Errorf("%s: %s", result.Case.ID, failure)
		}
	}

	const wantCases = 689
	if len(results) != wantCases {
		t.Fatalf("ran %d TLS cases, want %d", len(results), wantCases)
	}
}

// TestMTLSProfileCorpus runs the mtls-only cases against a server that
// requires and verifies the published client certificate.
func TestMTLSProfileCorpus(t *testing.T) {
	certificate, err := fixture.TestServerCertificate()
	if err != nil {
		t.Fatal(err)
	}
	clientCAs, err := fixture.TestClientCAPool()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(fixture.New(fixture.Options{
		Profiles: []string{"mtls"},
	}))
	server.TLS = &tls.Config{
		Certificates: []tls.Certificate{certificate},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    clientCAs,
		NextProtos:   []string{"http/1.1"},
	}
	server.StartTLS()
	defer server.Close()

	manifest, err := runner.LoadManifest("fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	port := server.Listener.Addr().(*net.TCPAddr).Port
	results, err := runner.Run(context.Background(), runner.Options{
		BaseURL:  fmt.Sprintf("http://127.0.0.1:%d", port-2),
		CasesDir: "cases",
		Manifest: manifest,
		Profile:  "mtls",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range results {
		if result.Passed() {
			continue
		}
		if result.Err != nil {
			t.Errorf("%s: %v", result.Case.ID, result.Err)
		}
		for _, failure := range result.Failures {
			t.Errorf("%s: %s", result.Case.ID, failure)
		}
	}

	const wantCases = 8
	if len(results) != wantCases {
		t.Fatalf("ran %d mtls cases, want %d", len(results), wantCases)
	}
}

// TestFixtureManifestInSync proves fixture.json and the running fixture report
// the same contract, name, capabilities, and transports. The manifest drives
// capability filtering and the negative control, so drift would silently skip
// or disable the wrong cases.
func TestFixtureManifestInSync(t *testing.T) {
	manifest, err := runner.LoadManifest("fixture.json")
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(fixture.New(fixture.Options{}))
	defer server.Close()

	resp, err := http.Get(server.URL + "/tests/meta")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /tests/meta: status %d", resp.StatusCode)
	}
	var meta struct {
		Contract     int      `json:"contract"`
		Name         string   `json:"name"`
		Capabilities []string `json:"capabilities"`
		Transports   []string `json:"transports"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		t.Fatal(err)
	}

	if manifest.ContractVersion != meta.Contract {
		t.Errorf("contract = %d in manifest, %d in fixture meta", manifest.ContractVersion, meta.Contract)
	}
	if manifest.Name != meta.Name {
		t.Errorf("name = %q in manifest, %q in fixture meta", manifest.Name, meta.Name)
	}
	if !sameStringSet(manifest.Capabilities, meta.Capabilities) {
		t.Errorf("capabilities differ:\nmanifest: %v\nfixture:  %v", manifest.Capabilities, meta.Capabilities)
	}
	if !sameStringSet(manifest.Transports, meta.Transports) {
		t.Errorf("transports differ:\nmanifest: %v\nfixture:  %v", manifest.Transports, meta.Transports)
	}
}

func sameStringSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	inA := make(map[string]bool, len(a))
	for _, value := range a {
		inA[value] = true
	}
	for _, value := range b {
		if !inA[value] {
			return false
		}
	}
	return true
}
