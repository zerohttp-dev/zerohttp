package runner

import (
	"strings"
	"testing"
)

func negativeResult(id, group string, negative *Negative, skipped, passed bool) CaseResult {
	c := &Case{ID: id, Group: group, Negative: negative}
	result := CaseResult{Case: c}
	switch {
	case skipped:
		result.Skipped = true
	case !passed:
		result.Failures = []string{"failed"}
	}
	return result
}

func TestNegativeMetadataValidation(t *testing.T) {
	valid := `{
  "version": 1,
  "id": "negative-guard-001",
  "name": "guard",
  "group": "alpha",
  "negative": {"guard": "beta"},
  "severity": "low",
  "references": ["RFC 9110"],
  "endpoint": "/tests/alpha/ok",
  "request": {"method": "GET"},
  "expect": {"status": 200}
}`

	dir := t.TempDir()
	writeCase(t, dir, "valid.json", valid)
	cases, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	guards := cases[0].NegativeGuards()
	if len(guards) != 1 || guards[0] != "beta" {
		t.Fatalf("guards = %v, want [beta]", guards)
	}

	for name, body := range map[string]string{
		"both": `{
  "version": 1, "id": "negative-both-001", "name": "both", "group": "alpha",
  "negative": {"guard": "beta", "exempt": "reason"},
  "severity": "low", "references": ["RFC 9110"],
  "endpoint": "/tests/alpha/ok", "request": {"method": "GET"}, "expect": {"status": 200}
}`,
		"neither": `{
  "version": 1, "id": "negative-neither-001", "name": "neither", "group": "alpha",
  "negative": {},
  "severity": "low", "references": ["RFC 9110"],
  "endpoint": "/tests/alpha/ok", "request": {"method": "GET"}, "expect": {"status": 200}
}`,
		"bad guard": `{
  "version": 1, "id": "negative-bad-guard-001", "name": "bad guard", "group": "alpha",
  "negative": {"guard": "Bad Guard"},
  "severity": "low", "references": ["RFC 9110"],
  "endpoint": "/tests/alpha/ok", "request": {"method": "GET"}, "expect": {"status": 200}
}`,
		"blank exempt": `{
  "version": 1, "id": "negative-blank-exempt-001", "name": "blank exempt", "group": "alpha",
  "negative": {"exempt": "  "},
  "severity": "low", "references": ["RFC 9110"],
  "endpoint": "/tests/alpha/ok", "request": {"method": "GET"}, "expect": {"status": 200}
}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeCase(t, dir, "bad.json", body)
			if _, err := LoadDir(dir); err == nil {
				t.Fatal("expected invalid negative metadata to fail")
			}
		})
	}
}

func TestNegativeGuardsDerivation(t *testing.T) {
	exempt := &Case{Group: "alpha", Negative: &Negative{Exempt: "absence assertion"}}
	if guards := exempt.NegativeGuards(); guards != nil {
		t.Fatalf("exempt guards = %v, want nil", guards)
	}
	if !exempt.NegativeExempt() {
		t.Fatal("NegativeExempt() = false, want true")
	}

	group := &Case{Group: "alpha"}
	if guards := group.NegativeGuards(); len(guards) != 1 || guards[0] != "alpha" {
		t.Fatalf("group guards = %v, want [alpha]", guards)
	}

	requires := &Case{Group: "gamma", Requires: []string{"alpha.feature", "beta"}}
	if guards := requires.NegativeGuards(); len(guards) != 2 || guards[0] != "alpha" || guards[1] != "beta" {
		t.Fatalf("requires guards = %v, want [alpha beta]", guards)
	}

	nested := &Case{Group: "gamma", Negative: &Negative{Guard: "alpha.feature"}}
	if guards := nested.NegativeGuards(); len(guards) != 1 || guards[0] != "alpha" {
		t.Fatalf("explicit guard = %v, want [alpha]", guards)
	}
}

func TestSummarizeNegativeAllGuardsFail(t *testing.T) {
	result := SummarizeNegative("alpha", []CaseResult{
		negativeResult("alpha-one-001", "alpha", nil, false, false),
		negativeResult("alpha-two-001", "alpha", nil, false, false),
		negativeResult("beta-one-001", "beta", nil, false, true),
	})
	if !result.Passed() {
		t.Fatalf("result = %+v, want pass", result)
	}
	if result.GuardingCases != 2 || result.GuardFailures != 2 {
		t.Fatalf("guards = %d, failures = %d, want 2 and 2", result.GuardingCases, result.GuardFailures)
	}
}

func TestSummarizeNegativeGuardPassFails(t *testing.T) {
	result := SummarizeNegative("alpha", []CaseResult{
		negativeResult("alpha-one-001", "alpha", nil, false, false),
		negativeResult("alpha-two-001", "alpha", nil, false, true),
	})
	if result.Passed() {
		t.Fatal("result passed, want failure for a still-passing guard")
	}
	if result.GuardPasses != 1 || len(result.UnexpectedPasses) != 1 || result.UnexpectedPasses[0] != "alpha-two-001" {
		t.Fatalf("unexpected passes = %+v", result.UnexpectedPasses)
	}
}

func TestSummarizeNegativeOutsideFailureFails(t *testing.T) {
	result := SummarizeNegative("alpha", []CaseResult{
		negativeResult("alpha-one-001", "alpha", nil, false, false),
		negativeResult("beta-one-001", "beta", nil, false, false),
	})
	if result.Passed() {
		t.Fatal("result passed, want failure for an outside failure")
	}
	if result.OutsideFailures != 1 || len(result.OutsideFailureIDs) != 1 || result.OutsideFailureIDs[0] != "beta-one-001" {
		t.Fatalf("outside failures = %+v", result.OutsideFailureIDs)
	}
}

func TestSummarizeNegativeSkippedGuardsDoNotPass(t *testing.T) {
	result := SummarizeNegative("alpha", []CaseResult{
		negativeResult("alpha-one-001", "alpha", nil, true, false),
	})
	if result.Passed() {
		t.Fatal("result passed, want skip for a skipped guarding case")
	}
	if !result.SkippedResult() {
		t.Fatalf("result = %+v, want skipped", result)
	}
	if result.GuardSkipped != 1 || !strings.Contains(result.SkipReason, "skipped") {
		t.Fatalf("guard skipped = %d, reason = %q", result.GuardSkipped, result.SkipReason)
	}
}

func TestSummarizeNegativeExemptCases(t *testing.T) {
	result := SummarizeNegative("alpha", []CaseResult{
		negativeResult("alpha-exempt-001", "alpha", &Negative{Exempt: "absence assertion"}, false, true),
		negativeResult("alpha-one-001", "alpha", nil, false, false),
	})
	if !result.Passed() {
		t.Fatalf("result = %+v, want pass", result)
	}
	if result.Exempt != 1 || result.GuardingCases != 1 || result.GuardFailures != 1 {
		t.Fatalf("exempt = %d, guards = %d, failures = %d", result.Exempt, result.GuardingCases, result.GuardFailures)
	}
}

func TestSummarizeNegativeAllExemptSkips(t *testing.T) {
	result := SummarizeNegative("alpha", []CaseResult{
		negativeResult("alpha-exempt-001", "alpha", &Negative{Exempt: "absence assertion"}, false, true),
	})
	if result.Passed() || !result.SkippedResult() {
		t.Fatalf("result = %+v, want skipped", result)
	}
	if result.GuardingCases != 0 || result.Exempt != 1 || !strings.Contains(result.SkipReason, "exemption") {
		t.Fatalf("guards = %d, exempt = %d, reason = %q", result.GuardingCases, result.Exempt, result.SkipReason)
	}
}

func TestSummarizeNegativeNoGuardsFails(t *testing.T) {
	result := SummarizeNegative("alpha", []CaseResult{
		negativeResult("beta-one-001", "beta", nil, false, false),
	})
	if result.Passed() || result.RunErr == nil {
		t.Fatalf("result = %+v, want a no-guards error", result)
	}
	if !strings.Contains(result.RunErr.Error(), "no case declares alpha") {
		t.Fatalf("error = %v", result.RunErr)
	}
}

func TestSummarizeNegativeExplicitGuardAndRequires(t *testing.T) {
	explicit := SummarizeNegative("alpha", []CaseResult{
		negativeResult("beta-one-001", "beta", &Negative{Guard: "alpha"}, false, false),
	})
	if !explicit.Passed() || explicit.GuardFailures != 1 || explicit.OutsideFailures != 0 {
		t.Fatalf("explicit guard result = %+v", explicit)
	}

	requires := &Case{ID: "gamma-one-001", Group: "gamma", Requires: []string{"alpha", "beta"}}
	result := CaseResult{Case: requires, Failures: []string{"failed"}}
	for _, group := range []string{"alpha", "beta"} {
		summary := SummarizeNegative(group, []CaseResult{result})
		if summary.GuardFailures != 1 || summary.OutsideFailures != 0 {
			t.Fatalf("%s result = %+v, want one guard failure", group, summary)
		}
	}
}

func TestDescribeNegative(t *testing.T) {
	passed := GroupResult{Group: "alpha", GuardingCases: 2, GuardFailures: 2, PassedCases: 5, Skipped: 1}
	if line := DescribeNegative(passed); !strings.Contains(line, "PASS alpha: 2/2") {
		t.Fatalf("pass line = %q", line)
	}

	guardPass := GroupResult{Group: "alpha", GuardPasses: 1, UnexpectedPasses: []string{"alpha-one-001"}}
	if line := DescribeNegative(guardPass); !strings.Contains(line, "still passed") || !strings.Contains(line, "alpha-one-001") {
		t.Fatalf("guard pass line = %q", line)
	}

	outside := GroupResult{Group: "alpha", OutsideFailures: 1, OutsideFailureIDs: []string{"beta-one-001"}}
	if line := DescribeNegative(outside); !strings.Contains(line, "outside the group") || !strings.Contains(line, "beta-one-001") {
		t.Fatalf("outside line = %q", line)
	}

	skipped := GroupResult{Group: "alpha", GroupSkipped: true, SkipReason: "all guards skipped", GuardSkipped: 2}
	if line := DescribeNegative(skipped); !strings.Contains(line, "SKIP alpha") || !strings.Contains(line, "all guards skipped") {
		t.Fatalf("skip line = %q", line)
	}
}
