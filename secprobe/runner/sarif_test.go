package runner

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func TestWriteSARIF(t *testing.T) {
	passed := &Case{ID: "z-pass", Name: "passed", Group: "cache", Severity: "high", pathOnDisk: "cases/pass.json"}
	failed := &Case{
		ID: "a-fail", Name: "failed", Group: "cors", Severity: "medium",
		References: []string{"CWE-346", "RFC 9110"}, pathOnDisk: "cases/fail.json",
	}
	errored := &Case{ID: "b-error", Name: "errored", Group: "host", Severity: "critical", pathOnDisk: "cases/error.json"}
	skipped := &Case{ID: "c-skip", Name: "skipped", Group: "sso", Severity: "low", pathOnDisk: "cases/skip.json"}

	results := []CaseResult{
		{Case: passed},
		{Case: failed, Failures: []string{"want 403", "got 200"}},
		{Case: errored, Err: errors.New("dial failed")},
		{Case: skipped, Skipped: true, SkipReason: "manifest lacks sso"},
	}

	var buffer bytes.Buffer
	if err := WriteSARIF(&buffer, results); err != nil {
		t.Fatal(err)
	}

	var log sarifLog
	if err := json.Unmarshal(buffer.Bytes(), &log); err != nil {
		t.Fatalf("unmarshal SARIF: %v\n%s", err, buffer.String())
	}
	if log.Version != "2.1.0" || log.Schema != sarifSchemaURL {
		t.Errorf("version/schema = %q/%q", log.Version, log.Schema)
	}
	if len(log.Runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(log.Runs))
	}
	run := log.Runs[0]
	if len(run.Tool.Driver.Rules) != 3 {
		t.Fatalf("rules = %d, want 3 (passed cases are omitted)", len(run.Tool.Driver.Rules))
	}
	if got := []string{run.Tool.Driver.Rules[0].ID, run.Tool.Driver.Rules[1].ID, run.Tool.Driver.Rules[2].ID}; got[0] != "a-fail" || got[1] != "b-error" || got[2] != "c-skip" {
		t.Errorf("rule IDs = %v", got)
	}
	if len(run.Results) != 3 {
		t.Fatalf("results = %d, want 3", len(run.Results))
	}

	byID := make(map[string]sarifResult)
	for _, result := range run.Results {
		byID[result.RuleID] = result
	}
	if got := byID["a-fail"].Level; got != "warning" {
		t.Errorf("failure level = %q, want warning", got)
	}
	if got := byID["b-error"].Level; got != "error" {
		t.Errorf("error level = %q, want error", got)
	}
	if got := byID["c-skip"].Level; got != "none" {
		t.Errorf("skip level = %q, want none", got)
	}
	if got := byID["c-skip"].Message.Text; got != "Skipped: manifest lacks sso" {
		t.Errorf("skip message = %q", got)
	}
	if got := byID["a-fail"].Message.Text; got != "want 403\ngot 200" {
		t.Errorf("failure message = %q", got)
	}
	locations := byID["a-fail"].Locations
	if len(locations) != 1 || locations[0].PhysicalLocation.ArtifactLocation.URI != "cases/fail.json" {
		t.Errorf("locations = %+v", locations)
	}

	var rule sarifRule
	for _, candidate := range run.Tool.Driver.Rules {
		if candidate.ID == "a-fail" {
			rule = candidate
		}
	}
	if rule.DefaultConfiguration.Level != "warning" {
		t.Errorf("rule level = %q, want warning", rule.DefaultConfiguration.Level)
	}
	if rule.Properties["security-severity"] != "5.5" {
		t.Errorf("security-severity = %v, want 5.5", rule.Properties["security-severity"])
	}
	tags, _ := rule.Properties["tags"].([]any)
	if len(tags) != 3 {
		t.Errorf("tags = %v, want security plus two references", rule.Properties["tags"])
	}
}

func TestWriteSARIFWithoutCase(t *testing.T) {
	var buffer bytes.Buffer
	if err := WriteSARIF(&buffer, []CaseResult{{Err: errors.New("fixture unreachable")}}); err != nil {
		t.Fatal(err)
	}
	var log sarifLog
	if err := json.Unmarshal(buffer.Bytes(), &log); err != nil {
		t.Fatal(err)
	}
	results := log.Runs[0].Results
	if len(results) != 1 || results[0].RuleID != "secprobe" || results[0].Level != "error" {
		t.Errorf("results = %+v", results)
	}
	if len(log.Runs[0].Tool.Driver.Rules) != 1 || log.Runs[0].Tool.Driver.Rules[0].ID != "secprobe" {
		t.Errorf("rules = %+v", log.Runs[0].Tool.Driver.Rules)
	}
}
