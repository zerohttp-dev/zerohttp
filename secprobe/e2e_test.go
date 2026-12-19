package testkit_test

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/xml"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"go.zerohttp.dev/secprobe/fixture"
)

// TestCLIEndToEnd builds the fixture and secprobe binaries, starts the real
// fixture with its HTTP, TLS, and mTLS listeners, runs the CLI under each
// profile, and then drives the negative control with the fixture as an external
// process. This covers the wiring that unit tests cannot: manifest-relative
// certificate paths, port offsets, JUnit output, process startup, and the
// disable environment variable.
func TestCLIEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("end-to-end test builds and starts fixture binaries")
	}
	if runtime.GOOS == "windows" {
		t.Skip("the negative control starts the fixture through sh -c")
	}
	t.Setenv("SECPROBE_ENABLE", "1")

	binDir := t.TempDir()
	fixtureBin := filepath.Join(binDir, "fixture")
	secprobeBin := filepath.Join(binDir, "secprobe")
	buildTestBinary(t, fixtureBin, "./cmd/fixture")
	buildTestBinary(t, secprobeBin, "./cmd/secprobe")

	base := freePortTriple(t)
	startFixture(t, fixtureBin, base)
	httpURL := fmt.Sprintf("http://127.0.0.1:%d", base)
	httpsURL := fmt.Sprintf("https://127.0.0.1:%d", base+1)
	mtlsURL := fmt.Sprintf("https://127.0.0.1:%d", base+2)

	waitForURL(t, &http.Client{Timeout: time.Second}, httpURL+"/tests/meta")
	waitForURL(t, tlsClient(t, false), httpsURL+"/tests/meta")
	waitForURL(t, tlsClient(t, true), mtlsURL+"/tests/meta")
	assertTLSVersionPolicy(t, fmt.Sprintf("127.0.0.1:%d", base+1))

	casesDir := t.TempDir()
	writeFile(t, filepath.Join(casesDir, "http-tls.json"), `{
  "version": 1,
  "id": "e2e-http-tls-001",
  "name": "CLI profile reaches the fixture",
  "group": "framing",
  "severity": "low",
  "references": ["RFC 9110"],
  "profiles": ["http", "tls"],
  "endpoint": "/tests/meta",
  "request": {"method": "GET"},
  "expect": {"status": 200}
}`)
	writeFile(t, filepath.Join(casesDir, "mtls.json"), `{
  "version": 1,
  "id": "e2e-mtls-001",
  "name": "CLI mTLS profile presents a client certificate",
  "group": "framing",
  "severity": "low",
  "references": ["RFC 8446"],
  "profiles": ["mtls"],
  "endpoint": "/tests/framing/header-echo",
  "request": {"method": "GET"},
  "expect": {"status": 200}
}`)

	for _, profile := range []string{"http", "tls", "mtls"} {
		report := filepath.Join(t.TempDir(), profile+".xml")
		output := runCommandCheck(t, secprobeBin,
			"run",
			"--base-url", httpURL,
			"--cases", casesDir,
			"--manifest", "fixture.json",
			"--profile", profile,
			"--junit", report,
		)
		if !strings.Contains(output, "1 passed, 0 failed, 0 skipped") {
			t.Errorf("%s profile output:\n%s", profile, output)
		}
		assertJUnitPassed(t, report, 1)
	}

	// The negative control starts its own fixture, so use a second set of free
	// ports to avoid a conflict with the fixture above.
	negativeBase := freePortTriple(t)
	negativeManifest := filepath.Join(t.TempDir(), "manifest.json")
	writeFile(t, negativeManifest, `{
  "contractVersion": 1,
  "name": "zerohttp",
  "capabilities": ["cache"],
  "disableEnv": "SECPROBE_DISABLE_MIDDLEWARE"
}`)
	serverCmd := fmt.Sprintf("%s -addr 127.0.0.1:%d", shellQuote(fixtureBin), negativeBase)
	output := runCommandCheck(t, secprobeBin,
		"negative",
		"--base-url", fmt.Sprintf("http://127.0.0.1:%d", negativeBase),
		"--cases", filepath.Join("cases", "middleware", "cache"),
		"--manifest", negativeManifest,
		"--server-cmd", serverCmd,
		"--ready-timeout", "10s",
	)
	if !strings.Contains(output, "1 groups passed, 0 failed") {
		t.Errorf("negative output:\n%s", output)
	}
}

func buildTestBinary(t *testing.T, output, pkg string) {
	t.Helper()
	cmd := exec.Command("go", "build", "-o", output, pkg)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", pkg, err, out)
	}
}

// freePortTriple reserves three consecutive loopback ports, then releases them
// for the fixture. The fixture derives its TLS and mTLS ports by adding 1 and 2
// to the HTTP port.
func freePortTriple(t *testing.T) int {
	t.Helper()
	for range 100 {
		probe, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		base := probe.Addr().(*net.TCPAddr).Port
		_ = probe.Close()
		if base > 65535-2 {
			continue
		}
		var listeners []net.Listener
		ok := true
		for offset := range 3 {
			listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", base+offset))
			if err != nil {
				ok = false
				break
			}
			listeners = append(listeners, listener)
		}
		for _, listener := range listeners {
			_ = listener.Close()
		}
		if ok {
			return base
		}
	}
	t.Fatal("could not reserve three consecutive loopback ports")
	return 0
}

func startFixture(t *testing.T, binary string, base int) {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "fixture.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "-addr", fmt.Sprintf("127.0.0.1:%d", base))
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = logFile.Close()
		if t.Failed() {
			if logs, err := os.ReadFile(logPath); err == nil {
				t.Logf("fixture log:\n%s", logs)
			}
		}
	})
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
}

func tlsClient(t *testing.T, mutual bool) *http.Client {
	t.Helper()
	ca, err := fixture.TestCA()
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	config := &tls.Config{
		MinVersion: tls.VersionTLS12,
		RootCAs:    roots,
	}
	if mutual {
		certificate, err := tls.LoadX509KeyPair(
			filepath.Join("fixture", "testdata", "client.pem"),
			filepath.Join("fixture", "testdata", "client-key.pem"),
		)
		if err != nil {
			t.Fatal(err)
		}
		config.Certificates = []tls.Certificate{certificate}
	}
	return &http.Client{
		Timeout:   time.Second,
		Transport: &http.Transport{TLSClientConfig: config},
	}
}

// assertTLSVersionPolicy verifies that the fixture's TLS listener rejects
// obsolete protocol versions, key exchange without forward secrecy, and the
// RC4 cipher, while accepting TLS 1.2 and TLS 1.3. Covers CWE-326 and
// CWE-327.
func assertTLSVersionPolicy(t *testing.T, addr string) {
	t.Helper()
	ca, err := fixture.TestCA()
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)

	handshake := func(name string, config *tls.Config, wantAccepted bool) {
		t.Helper()
		config.RootCAs = roots
		conn, err := tls.Dial("tcp", addr, config)
		if wantAccepted {
			if err != nil {
				t.Fatalf("%s handshake failed: %v", name, err)
			}
			_ = conn.Close()
			return
		}
		if err == nil {
			_ = conn.Close()
			t.Fatalf("%s handshake succeeded, want rejection", name)
		}
		// A client-side configuration error would also produce an error
		// without proving anything about the listener. Require the server to
		// have sent a TLS alert.
		if !strings.Contains(err.Error(), "remote error: tls:") {
			t.Fatalf("%s failed without a server alert: %v", name, err)
		}
	}

	handshake("TLS 1.0", &tls.Config{
		MinVersion: tls.VersionTLS10,
		MaxVersion: tls.VersionTLS10,
	}, false)
	handshake("TLS 1.1", &tls.Config{
		MinVersion: tls.VersionTLS11,
		MaxVersion: tls.VersionTLS11,
	}, false)
	handshake("TLS 1.2", &tls.Config{
		MinVersion: tls.VersionTLS12,
		MaxVersion: tls.VersionTLS12,
	}, true)
	handshake("TLS 1.3", &tls.Config{
		MinVersion: tls.VersionTLS13,
		MaxVersion: tls.VersionTLS13,
	}, true)
	handshake("TLS 1.2 RSA key exchange", &tls.Config{
		MinVersion:   tls.VersionTLS12,
		MaxVersion:   tls.VersionTLS12,
		CipherSuites: []uint16{tls.TLS_RSA_WITH_AES_128_CBC_SHA},
	}, false)
	handshake("TLS 1.2 RC4 cipher", &tls.Config{
		MinVersion:   tls.VersionTLS12,
		MaxVersion:   tls.VersionTLS12,
		CipherSuites: []uint16{tls.TLS_ECDHE_ECDSA_WITH_RC4_128_SHA},
	}, false)
}

func waitForURL(t *testing.T, client *http.Client, url string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		resp, err := client.Get(url)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
			lastErr = fmt.Errorf("status %d", resp.StatusCode)
		} else {
			lastErr = err
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("fixture not ready at %s: %v", url, lastErr)
}

func runCommandCheck(t *testing.T, binary string, args ...string) string {
	t.Helper()
	cmd := exec.Command(binary, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", binary, strings.Join(args, " "), err, out)
	}
	return string(out)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func assertJUnitPassed(t *testing.T, path string, wantTests int) {
	t.Helper()
	report, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var suite struct {
		Tests    int `xml:"tests,attr"`
		Failures int `xml:"failures,attr"`
		Errors   int `xml:"errors,attr"`
		Skipped  int `xml:"skipped,attr"`
	}
	if err := xml.Unmarshal(report, &suite); err != nil {
		t.Fatalf("unmarshal %s: %v\n%s", path, err, report)
	}
	if suite.Tests != wantTests || suite.Failures != 0 || suite.Errors != 0 || suite.Skipped != 0 {
		t.Errorf("%s: tests %d failures %d errors %d skipped %d, want %d/0/0/0",
			path, suite.Tests, suite.Failures, suite.Errors, suite.Skipped, wantTests)
	}
}
