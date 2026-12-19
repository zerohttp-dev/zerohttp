package main

import (
	"encoding/xml"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"go.zerohttp.dev/secprobe/fixture"
)

func TestRunCommandWritesJUnit(t *testing.T) {
	server := httptest.NewServer(fixture.New(fixture.Options{}))
	defer server.Close()

	casesDir := t.TempDir()
	caseFile := `{
  "version": 1,
  "id": "cli-junit-001",
  "name": "CLI writes a JUnit report",
  "group": "framing",
  "severity": "low",
  "references": ["RFC 9110"],
  "endpoint": "/tests/framing/header-echo",
  "request": {"method": "GET"},
  "expect": {"status": 200, "body": {"json": {"x_ignored_present": false}}}
}`
	if err := os.WriteFile(filepath.Join(casesDir, "cli.json"), []byte(caseFile), 0o600); err != nil {
		t.Fatal(err)
	}

	reportPath := filepath.Join(t.TempDir(), "report.xml")
	err := runCommand([]string{
		"--base-url", server.URL,
		"--cases", casesDir,
		"--junit", reportPath,
		"--fail-on", "critical",
	})
	if err != nil {
		t.Fatal(err)
	}

	report, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var suite struct {
		Tests    int `xml:"tests,attr"`
		Failures int `xml:"failures,attr"`
		Skipped  int `xml:"skipped,attr"`
		Cases    []struct {
			Name string `xml:"name,attr"`
		} `xml:"testcase"`
	}
	if err := xml.Unmarshal(report, &suite); err != nil {
		t.Fatalf("unmarshal report: %v\n%s", err, report)
	}
	if suite.Tests != 1 || suite.Failures != 0 || suite.Skipped != 0 {
		t.Errorf("counts = tests %d failures %d skipped %d, want 1/0/0",
			suite.Tests, suite.Failures, suite.Skipped)
	}
	if len(suite.Cases) != 1 || suite.Cases[0].Name != "cli-junit-001" {
		t.Errorf("testcases = %+v", suite.Cases)
	}
}
