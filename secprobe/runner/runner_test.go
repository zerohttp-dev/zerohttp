package runner

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestFixture(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /tests/meta", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"contract":1,"name":"test","capabilities":["alpha"],"disabled":[]}`)
	})
	mux.HandleFunc("POST /tests/meta/reset", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /tests/alpha/ok", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true}`)
	})
	mux.HandleFunc("GET /tests/alpha/created", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("GET /tests/alpha/forbidden", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	mux.HandleFunc("GET /tests/alpha/token", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Token", "token-header")
		w.Header().Set("Content-Type", "application/json")
		http.SetCookie(w, &http.Cookie{
			Name:     "session",
			Value:    "cookie-value",
			Path:     "/",
			Secure:   true,
			HttpOnly: true,
		})
		fmt.Fprint(w, `{"token":"json-token","nested":{"id":7},"items":["first","second"]}`)
	})
	mux.HandleFunc("GET /tests/alpha/regex", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "id=42")
	})
	mux.HandleFunc("POST /tests/alpha/use/", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"header":%q,"json":%q,"nested":%q,"second":%q,"regex":%q,"body":%q,"cookie":%q,"path":%q,"host":%q}`,
			r.Header.Get("X-Token"),
			r.Header.Get("X-Json"),
			r.Header.Get("X-Nested"),
			r.Header.Get("X-Second"),
			r.Header.Get("X-Regex"),
			string(body),
			r.Header.Get("Cookie"),
			r.URL.Path,
			r.Host,
		)
	})
	return httptest.NewServer(mux)
}

func writeCase(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func caseJSON(id, group, endpoint string, status int) string {
	return fmt.Sprintf(`{
  "version": 1,
  "id": %q,
  "name": "test case",
  "group": %q,
  "severity": "medium",
  "references": ["RFC 9110"],
  "endpoint": %q,
  "request": {"method": "GET"},
  "expect": {"status": %d}
}`, id, group, endpoint, status)
}

func TestRunSkipsMissingCapabilities(t *testing.T) {
	server := newTestFixture(t)
	defer server.Close()
	dir := t.TempDir()
	writeCase(t, dir, "supported.json", caseJSON("alpha-supported-001", "alpha", "/tests/alpha/ok", 200))
	writeCase(t, dir, "missing.json", fmt.Sprintf(`{
  "version": 1,
  "id": "alpha-missing-001",
  "name": "needs beta",
  "group": "alpha",
  "requires": ["beta"],
  "severity": "medium",
  "references": ["RFC 9110"],
  "endpoint": "/tests/alpha/ok",
  "request": {"method": "GET"},
  "expect": {"status": 200}
}`))
	writeCase(t, dir, "raw.json", `{
  "version": 1,
  "id": "alpha-raw-001",
  "name": "needs raw",
  "group": "alpha",
  "severity": "medium",
  "references": ["RFC 9112"],
  "endpoint": "/tests/meta",
  "request": {"transport": "raw", "raw": "GET /tests/meta HTTP/1.1\r\nHost: {{authority}}\r\nConnection: close\r\n\r\n"},
  "expect": {"status": 200}
}`)

	manifest := &Manifest{
		ContractVersion: 1,
		Name:            "test",
		Capabilities:    []string{"alpha"},
		Transports:      []string{"http"},
		DisableEnv:      "SECPROBE_DISABLE",
	}
	results, err := Run(context.Background(), Options{
		BaseURL:  server.URL,
		CasesDir: dir,
		Manifest: manifest,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 3 {
		t.Fatalf("got %d results, want 3", len(results))
	}
	byID := make(map[string]CaseResult)
	for _, result := range results {
		byID[result.Case.ID] = result
	}
	if !byID["alpha-supported-001"].Passed() {
		t.Fatalf("supported case failed: %v %v", byID["alpha-supported-001"].Err, byID["alpha-supported-001"].Failures)
	}
	missing := byID["alpha-missing-001"]
	if !missing.Skipped || !strings.Contains(missing.SkipReason, "beta") {
		t.Fatalf("missing case = %+v, want skipped for beta", missing)
	}
	raw := byID["alpha-raw-001"]
	if !raw.Skipped || !strings.Contains(raw.SkipReason, "raw") {
		t.Fatalf("raw case = %+v, want skipped for raw", raw)
	}
}

func TestLoadAllowsOpenGroupsAndRequires(t *testing.T) {
	dir := t.TempDir()
	writeCase(t, dir, "custom.json", `{
  "version": 1,
  "id": "custom-group-001",
  "name": "custom group",
  "group": "custom-group",
  "requires": ["custom-group.feature"],
  "severity": "low",
  "references": ["RFC 9110"],
  "endpoint": "/tests/custom/ok",
  "request": {"method": "GET"},
  "expect": {"status": 200}
}`)
	cases, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 1 || cases[0].Group != "custom-group" {
		t.Fatalf("unexpected cases: %+v", cases)
	}
	requires := cases[0].RequiredCapabilities()
	if len(requires) != 1 || requires[0] != "custom-group.feature" {
		t.Fatalf("requires = %v", requires)
	}
}

func TestLoadRejectsInvalidRequires(t *testing.T) {
	dir := t.TempDir()
	writeCase(t, dir, "bad.json", `{
  "version": 1,
  "id": "bad-requires-001",
  "name": "bad requires",
  "group": "alpha",
  "requires": ["Bad Capability"],
  "severity": "low",
  "references": ["RFC 9110"],
  "endpoint": "/tests/alpha/ok",
  "request": {"method": "GET"},
  "expect": {"status": 200}
}`)
	if _, err := LoadDir(dir); err == nil {
		t.Fatal("expected invalid requires to fail")
	}
}

func TestCompatAppliesAndSkips(t *testing.T) {
	server := newTestFixture(t)
	defer server.Close()
	dir := t.TempDir()
	writeCase(t, dir, "created.json", caseJSON("alpha-created-001", "alpha", "/tests/alpha/created", 200))
	writeCase(t, dir, "skip.json", caseJSON("alpha-skip-001", "alpha", "/tests/alpha/ok", 200))

	compat := &Compat{
		ContractVersion: 1,
		Overrides: map[string]Override{
			"alpha-created-001": {Status: new(201), Reason: "framework returns 201"},
			"alpha-skip-001":    {Skip: true, Reason: "known gap", Issue: "https://example.test/1"},
		},
	}
	results, err := Run(context.Background(), Options{
		BaseURL:  server.URL,
		CasesDir: dir,
		Compat:   compat,
	})
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]CaseResult)
	for _, result := range results {
		byID[result.Case.ID] = result
	}
	if !byID["alpha-created-001"].Passed() {
		t.Fatalf("override did not apply: %v", byID["alpha-created-001"].Failures)
	}
	if !byID["alpha-skip-001"].Skipped || byID["alpha-skip-001"].SkipReason != "known gap" {
		t.Fatalf("skip = %+v", byID["alpha-skip-001"])
	}
}

func TestCompatRejectsSecurityFlipAndUnknownCase(t *testing.T) {
	server := newTestFixture(t)
	defer server.Close()
	dir := t.TempDir()
	writeCase(t, dir, "forbidden.json", caseJSON("alpha-forbidden-001", "alpha", "/tests/alpha/forbidden", 401))

	flip := &Compat{
		ContractVersion: 1,
		Overrides: map[string]Override{
			"alpha-forbidden-001": {Status: new(200), Reason: "wrong"},
		},
	}
	if _, err := Run(context.Background(), Options{
		BaseURL: server.URL, CasesDir: dir, Compat: flip,
	}); err == nil || !strings.Contains(err.Error(), "rejection") {
		t.Fatalf("expected rejection flip error, got %v", err)
	}

	unknown := &Compat{
		ContractVersion: 1,
		Overrides: map[string]Override{
			"does-not-exist-001": {Status: new(200), Reason: "typo"},
		},
	}
	if _, err := Run(context.Background(), Options{
		BaseURL: server.URL, CasesDir: dir, Compat: unknown,
	}); err == nil || !strings.Contains(err.Error(), "unknown case") {
		t.Fatalf("expected unknown case error, got %v", err)
	}
}

func TestManifestMetadataMismatch(t *testing.T) {
	server := newTestFixture(t)
	defer server.Close()
	dir := t.TempDir()
	writeCase(t, dir, "ok.json", caseJSON("alpha-ok-001", "alpha", "/tests/alpha/ok", 200))

	manifest := &Manifest{
		ContractVersion: 1,
		Name:            "other-name",
		Capabilities:    []string{"alpha"},
		DisableEnv:      "SECPROBE_DISABLE",
	}
	if _, err := Run(context.Background(), Options{
		BaseURL: server.URL, CasesDir: dir, Manifest: manifest,
	}); err == nil || !strings.Contains(err.Error(), "does not match manifest") {
		t.Fatalf("expected name mismatch, got %v", err)
	}
}

func TestCaptureAndCookieJarFlow(t *testing.T) {
	server := newTestFixture(t)
	defer server.Close()
	dir := t.TempDir()
	writeCase(t, dir, "flow.json", `{
  "version": 1,
  "id": "alpha-flow-001",
  "name": "capture and replay",
  "group": "alpha",
  "severity": "medium",
  "references": ["RFC 6265"],
  "cookies": true,
  "endpoint": "/tests/alpha/token",
  "steps": [
    {
      "request": {"method": "GET"},
      "expect": {"status": 200},
      "capture": {
        "header": {"header": "X-Token"},
        "cookie": {"cookie": "session"},
        "jsonToken": {"json": "token"},
        "nestedId": {"json": "nested.id"},
        "second": {"json": "items.1"}
      }
    },
    {
      "request": {"method": "GET", "path": "/tests/alpha/regex"},
      "expect": {"status": 200},
      "capture": {
        "regexValue": {"regex": "id=([0-9]+)"}
      }
    },
    {
      "request": {
        "method": "POST",
        "path": "/tests/alpha/use/{{second}}",
        "host": "{{nestedId}}.example",
        "headers": {
          "X-Token": "{{header}}",
          "X-Json": "{{jsonToken}}",
          "X-Nested": "{{nestedId}}",
          "X-Second": "{{second}}",
          "X-Regex": "{{regexValue}}",
          "Content-Type": "text/plain"
        },
        "body": "body={{jsonToken}}"
      },
      "expect": {
        "status": 200,
        "body": {
          "json": {
            "header": "token-header",
            "json": "json-token",
            "nested": "7",
            "second": "second",
            "regex": "42",
            "body": "body=json-token",
            "cookie": "session=cookie-value",
            "path": "/tests/alpha/use/second",
            "host": "7.example"
          }
        }
      }
    }
  ]
}`)
	results, err := Run(context.Background(), Options{BaseURL: server.URL, CasesDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || !results[0].Passed() {
		t.Fatalf("flow failed: %+v", results)
	}
}

func TestCaptureErrors(t *testing.T) {
	server := newTestFixture(t)
	defer server.Close()

	tests := []struct {
		name    string
		capture string
		want    string
	}{
		{name: "missing header", capture: `{"header": "X-Absent"}`, want: "absent or empty"},
		{name: "missing cookie", capture: `{"cookie": "nope"}`, want: "absent from Set-Cookie"},
		{name: "missing JSON path", capture: `{"json": "nope"}`, want: "absent"},
		{name: "regex miss", capture: `{"regex": "nope=([0-9]+)"}`, want: "did not match"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			writeCase(t, dir, "capture.json", fmt.Sprintf(`{
  "version": 1,
  "id": "alpha-capture-001",
  "name": "capture error",
  "group": "alpha",
  "severity": "medium",
  "references": ["RFC 9110"],
  "endpoint": "/tests/alpha/token",
  "steps": [
    {
      "request": {"method": "GET"},
      "expect": {"status": 200},
      "capture": {"value": %s}
    }
  ]
}`, test.capture))
			results, err := Run(context.Background(), Options{BaseURL: server.URL, CasesDir: dir})
			if err != nil {
				t.Fatal(err)
			}
			if len(results) != 1 || results[0].Err == nil || !strings.Contains(results[0].Err.Error(), test.want) {
				t.Fatalf("result = %+v, want error containing %q", results[0], test.want)
			}
		})
	}
}

func TestUnknownTemplateVariable(t *testing.T) {
	server := newTestFixture(t)
	defer server.Close()
	dir := t.TempDir()
	writeCase(t, dir, "flow.json", `{
  "version": 1,
  "id": "alpha-unknown-001",
  "name": "unknown variable",
  "group": "alpha",
  "severity": "medium",
  "references": ["RFC 9110"],
  "endpoint": "/tests/alpha/token",
  "steps": [
    {
      "request": {"method": "GET"},
      "expect": {"status": 200}
    },
    {
      "request": {"method": "GET", "path": "/tests/alpha/{{missing}}"},
      "expect": {"status": 200}
    }
  ]
}`)
	results, err := Run(context.Background(), Options{BaseURL: server.URL, CasesDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Err == nil || !strings.Contains(results[0].Err.Error(), `unknown template variable "missing"`) {
		t.Fatalf("result = %+v", results[0])
	}
}

func TestCookieJarDeletesNegativeMaxAge(t *testing.T) {
	jar := newCookieJar()
	jar.store(&response{Header: http.Header{
		"Set-Cookie": {"session=one; Path=/"},
	}})
	if jar.values["session"] != "one" {
		t.Fatalf("jar = %v", jar.values)
	}
	jar.store(&response{Header: http.Header{
		"Set-Cookie": {"session=; Max-Age=0"},
	}})
	if _, ok := jar.values["session"]; ok {
		t.Fatalf("cookie was not deleted: %v", jar.values)
	}
}

func TestDoRawRequestTLS(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/raw" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("tls raw ok"))
	}))
	defer server.Close()

	transport, ok := server.Client().Transport.(*http.Transport)
	if !ok {
		t.Fatalf("test client transport = %T", server.Client().Transport)
	}
	tlsConfig := transport.TLSClientConfig.Clone()
	raw := "GET /raw HTTP/1.1\r\nHost: {{authority}}\r\nConnection: close\r\n\r\n"

	if _, err := doRawRequest(context.Background(), server.URL, nil, Request{
		Transport: "raw",
		Raw:       raw,
	}); err == nil {
		t.Fatal("raw https without a TLS config should fail")
	}

	resp, err := doRawRequest(context.Background(), server.URL, tlsConfig, Request{
		Transport: "raw",
		Raw:       raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if string(resp.Body) != "tls raw ok" {
		t.Fatalf("body = %q", resp.Body)
	}
	if !resp.Closed {
		t.Fatal("connection should be closed")
	}
}

func TestProfileBaseURL(t *testing.T) {
	got, err := profileBaseURL("http://127.0.0.1:8099", "tls", ProfileConfig{PortOffset: 1})
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://127.0.0.1:8100" {
		t.Fatalf("got %q", got)
	}
	if _, err := profileBaseURL("http://127.0.0.1", "tls", ProfileConfig{PortOffset: 1}); err == nil {
		t.Fatal("expected a port requirement")
	}
}

func TestCasesForProfile(t *testing.T) {
	httpCase := &Case{ID: "a-http-001"}
	tlsCase := &Case{ID: "a-tls-001", Profiles: []string{"tls"}}
	bothCase := &Case{ID: "a-both-001", Profiles: []string{"http", "tls"}}
	cases := []*Case{httpCase, tlsCase, bothCase}

	httpRun := casesForProfile(cases, "http")
	if len(httpRun) != 2 || httpRun[0] != httpCase || httpRun[1] != bothCase {
		t.Fatalf("http profile = %+v", httpRun)
	}
	tlsRun := casesForProfile(cases, "tls")
	if len(tlsRun) != 2 || tlsRun[0] != tlsCase || tlsRun[1] != bothCase {
		t.Fatalf("tls profile = %+v", tlsRun)
	}
}

func TestProfileDefaults(t *testing.T) {
	manifest := &Manifest{Profiles: map[string]ProfileConfig{
		"tls":  {CAFile: "ca.pem"},
		"mtls": {CAFile: "ca.pem"},
	}}
	if profile, ok := manifest.Profile("tls"); !ok || profile.PortOffset != 1 {
		t.Fatalf("tls profile = %+v, %v", profile, ok)
	}
	if profile, ok := manifest.Profile("mtls"); !ok || profile.PortOffset != 2 {
		t.Fatalf("mtls profile = %+v, %v", profile, ok)
	}
	if _, ok := manifest.Profile("http"); ok {
		t.Fatal("http should not have a profile config")
	}
}
