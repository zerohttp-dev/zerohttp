package main

import (
	"encoding/json"
	"encoding/xml"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.zerohttp.dev/secprobe/fixture"
	"go.zerohttp.dev/secprobe/runner"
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

func TestRunCommandWritesSARIF(t *testing.T) {
	server := httptest.NewServer(fixture.New(fixture.Options{}))
	defer server.Close()

	casesDir := t.TempDir()
	caseFile := `{
  "version": 1,
  "id": "cli-sarif-001",
  "name": "CLI writes a SARIF report",
  "group": "framing",
  "severity": "low",
  "references": ["CWE-200"],
  "endpoint": "/tests/framing/header-echo",
  "request": {"method": "GET"},
  "expect": {"status": 418}
}`
	if err := os.WriteFile(filepath.Join(casesDir, "cli.json"), []byte(caseFile), 0o600); err != nil {
		t.Fatal(err)
	}

	reportPath := filepath.Join(t.TempDir(), "report.sarif")
	err := runCommand([]string{
		"--base-url", server.URL,
		"--cases", casesDir,
		"--sarif", reportPath,
		"--shard", "1/1",
		"--fail-on", "critical",
	})
	if err != nil {
		t.Fatal(err)
	}

	report, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var log struct {
		Version string `json:"version"`
		Runs    []struct {
			Tool struct {
				Driver struct {
					Rules []struct {
						ID string `json:"id"`
					} `json:"rules"`
				} `json:"driver"`
			} `json:"tool"`
			Results []struct {
				RuleID string `json:"ruleId"`
				Level  string `json:"level"`
			} `json:"results"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(report, &log); err != nil {
		t.Fatalf("unmarshal SARIF: %v\n%s", err, report)
	}
	if log.Version != "2.1.0" || len(log.Runs) != 1 {
		t.Fatalf("version/runs = %q/%d", log.Version, len(log.Runs))
	}
	results := log.Runs[0].Results
	if len(results) != 1 || results[0].RuleID != "cli-sarif-001" || results[0].Level != "note" {
		t.Errorf("results = %+v", results)
	}
}

func TestCoverageCommandWritesJSON(t *testing.T) {
	casesDir := t.TempDir()
	caseFile := `{
  "version": 1,
  "id": "cli-coverage-001",
  "name": "CLI coverage case",
  "group": "framing",
  "severity": "medium",
  "references": ["CWE-79", "ASVS 5.2.1"],
  "endpoint": "/tests/framing/header-echo",
  "request": {"method": "GET"},
  "expect": {"status": 200}
}`
	if err := os.WriteFile(filepath.Join(casesDir, "cli.json"), []byte(caseFile), 0o600); err != nil {
		t.Fatal(err)
	}

	reportPath := filepath.Join(t.TempDir(), "coverage.json")
	if err := coverageCommand([]string{
		"--cases", casesDir,
		"--format", "json",
		"--output", reportPath,
	}); err != nil {
		t.Fatal(err)
	}

	report, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var coverage runner.CoverageReport
	if err := json.Unmarshal(report, &coverage); err != nil {
		t.Fatalf("unmarshal coverage: %v\n%s", err, report)
	}
	if coverage.Cases != 1 || len(coverage.CWEs) != 1 || coverage.CWEs[0].ID != "CWE-79" {
		t.Errorf("coverage = %+v", coverage)
	}
	if len(coverage.ASVS) != 1 || coverage.ASVS[0].ID != "ASVS-5.2.1" {
		t.Errorf("ASVS = %+v", coverage.ASVS)
	}
}

func TestParseShard(t *testing.T) {
	if index, count, err := parseShard(""); err != nil || index != 0 || count != 0 {
		t.Fatalf("empty shard = %d/%d, %v", index, count, err)
	}
	if index, count, err := parseShard("2/4"); err != nil || index != 2 || count != 4 {
		t.Fatalf("shard 2/4 = %d/%d, %v", index, count, err)
	}
	for _, value := range []string{"0/4", "5/4", "1/0", "1", "a/4", "1/b"} {
		if _, _, err := parseShard(value); err == nil {
			t.Errorf("parseShard(%q) was accepted", value)
		}
	}
}

func TestValidateRejectsUnguardedCapability(t *testing.T) {
	dir := t.TempDir()
	caseFile := `{
  "version": 1,
  "id": "cli-guard-001",
  "name": "CLI guard case",
  "group": "framing",
  "severity": "low",
  "references": ["RFC 9110"],
  "endpoint": "/tests/framing/header-echo",
  "request": {"method": "GET"},
  "expect": {"status": 200}
}`
	if err := os.WriteFile(filepath.Join(dir, "cli.json"), []byte(caseFile), 0o600); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(t.TempDir(), "fixture.json")
	manifest := `{
  "contractVersion": 1,
  "name": "guardtest",
  "capabilities": ["framing", "ghost"],
  "disableEnv": "SECPROBE_DISABLE_MIDDLEWARE"
}`
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}

	err := validateCommand([]string{"--cases", dir, "--manifest", manifestPath})
	if err == nil || !strings.Contains(err.Error(), "ghost") {
		t.Fatalf("validateCommand() error = %v, want unguarded capability ghost", err)
	}
}
