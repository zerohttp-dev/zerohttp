package runner

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestBuildCoverage(t *testing.T) {
	cases := []*Case{
		{
			ID: "a-cache", Group: "cache", Severity: "high",
			References: []string{"CWE-524", "RFC 9111", "OWASP ASVS 5.2.1"},
			Negative:   &Negative{Guard: "cache"},
		},
		{
			ID: "b-cache-exempt", Group: "cache", Severity: "medium",
			References: []string{"CWE-79"},
			Negative:   &Negative{Exempt: "asserts absence"},
		},
		{
			ID: "c-cors", Group: "cors", Severity: "critical",
			References: []string{"CWE-346", "ASVS 5.3"},
		},
	}

	report := BuildCoverage(cases)
	if report.Cases != 3 {
		t.Fatalf("cases = %d, want 3", report.Cases)
	}
	if len(report.Groups) != 2 {
		t.Fatalf("groups = %+v", report.Groups)
	}
	cache := report.Groups[0]
	if cache.Group != "cache" || cache.Cases != 2 || cache.GuardingCases != 1 || cache.HighOrCritical != 1 {
		t.Errorf("cache group = %+v", cache)
	}
	if want := []string{"CWE-79", "CWE-524"}; !slices.Equal(cache.CWEs, want) {
		t.Errorf("cache CWEs = %v, want %v", cache.CWEs, want)
	}
	if want := []string{"ASVS-5.2.1"}; !slices.Equal(cache.ASVS, want) {
		t.Errorf("cache ASVS = %v, want %v", cache.ASVS, want)
	}

	if len(report.CWEs) != 3 {
		t.Fatalf("CWE controls = %+v", report.CWEs)
	}
	if report.CWEs[0].ID != "CWE-79" || report.CWEs[1].ID != "CWE-346" || report.CWEs[2].ID != "CWE-524" {
		t.Errorf("CWE order = %v", []string{report.CWEs[0].ID, report.CWEs[1].ID, report.CWEs[2].ID})
	}
	if report.CWEs[1].HighestSeverity != "critical" || !slices.Equal(report.CWEs[1].Groups, []string{"cors"}) {
		t.Errorf("CWE-346 = %+v", report.CWEs[1])
	}

	if len(report.ASVS) != 2 || report.ASVS[0].ID != "ASVS-5.2.1" || report.ASVS[1].ID != "ASVS-5.3" {
		t.Errorf("ASVS controls = %+v", report.ASVS)
	}
}

func TestWriteCoverageMarkdown(t *testing.T) {
	report := BuildCoverage([]*Case{{
		ID: "a", Group: "cors", Severity: "high",
		References: []string{"CWE-346", "ASVS 5.3"},
	}})
	var buffer bytes.Buffer
	if err := WriteCoverageMarkdown(&buffer, report); err != nil {
		t.Fatal(err)
	}
	output := buffer.String()
	for _, want := range []string{
		"# secprobe coverage",
		"1 cases across 1 groups",
		"| cors | 1 | 1 | 1 | CWE-346 | ASVS-5.3 |",
		"| CWE-346 | 1 | cors | high |",
		"| ASVS-5.3 | 1 | cors | high |",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("markdown missing %q:\n%s", want, output)
		}
	}
}

func TestWriteCoverageMarkdownEmptyReferences(t *testing.T) {
	var buffer bytes.Buffer
	if err := WriteCoverageMarkdown(&buffer, BuildCoverage([]*Case{{ID: "a", Group: "cache", Severity: "low"}})); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buffer.String(), "No CWE references") || !strings.Contains(buffer.String(), "No ASVS references") {
		t.Errorf("empty report = %s", buffer.String())
	}
}

func TestWriteCoverageJSON(t *testing.T) {
	report := BuildCoverage([]*Case{{
		ID: "a", Group: "cors", Severity: "medium", References: []string{"CWE-346"},
	}})
	var buffer bytes.Buffer
	if err := WriteCoverageJSON(&buffer, report); err != nil {
		t.Fatal(err)
	}
	var decoded CoverageReport
	if err := json.Unmarshal(buffer.Bytes(), &decoded); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, buffer.String())
	}
	if decoded.Cases != 1 || len(decoded.Groups) != 1 || decoded.Groups[0].Group != "cors" {
		t.Errorf("decoded = %+v", decoded)
	}
	if len(decoded.CWEs) != 1 || decoded.CWEs[0].ID != "CWE-346" {
		t.Errorf("CWEs = %+v", decoded.CWEs)
	}
}
