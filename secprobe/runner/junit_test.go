package runner

import (
	"bytes"
	"encoding/xml"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestWriteJUnit(t *testing.T) {
	results := []CaseResult{
		{
			Case:     &Case{ID: "pass-001", Group: "cache", Severity: "low"},
			Duration: 12 * time.Millisecond,
		},
		{
			Case:     &Case{ID: "fail-001", Group: "csrf", Severity: "high"},
			Failures: []string{"status: got 200, want 403", "header: X-CSRF-Token is absent"},
			Duration: 20 * time.Millisecond,
		},
		{
			Case:       &Case{ID: "skip-001", Group: "mtls", Severity: "medium"},
			Skipped:    true,
			SkipReason: "missing capabilities: mtls",
		},
		{
			Case: &Case{ID: "error-001", Group: "framing", Severity: "info"},
			Err:  errors.New(`reset before case: connection refused <&>`),
		},
	}

	var buf bytes.Buffer
	if err := WriteJUnit(&buf, results); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(buf.String(), xml.Header) {
		t.Fatalf("missing XML header: %q", buf.String())
	}

	var suite junitTestSuite
	if err := xml.Unmarshal(buf.Bytes(), &suite); err != nil {
		t.Fatalf("unmarshal report: %v\n%s", err, buf.String())
	}
	if suite.Name != "secprobe" {
		t.Errorf("suite name = %q, want secprobe", suite.Name)
	}
	if suite.Tests != 4 || suite.Failures != 1 || suite.Errors != 1 || suite.Skipped != 1 {
		t.Errorf("counts = tests %d failures %d errors %d skipped %d, want 4/1/1/1",
			suite.Tests, suite.Failures, suite.Errors, suite.Skipped)
	}
	if suite.Time != "0.032" {
		t.Errorf("suite time = %q, want 0.032", suite.Time)
	}
	if len(suite.TestCases) != 4 {
		t.Fatalf("testcases = %d, want 4", len(suite.TestCases))
	}

	byName := make(map[string]junitTestCase, len(suite.TestCases))
	for _, testCase := range suite.TestCases {
		byName[testCase.Name] = testCase
	}

	pass := byName["pass-001"]
	if pass.ClassName != "cache" || pass.Time != "0.012" {
		t.Errorf("pass case = %+v", pass)
	}
	if pass.Properties == nil || len(pass.Properties.Properties) != 1 ||
		pass.Properties.Properties[0] != (junitProperty{Name: "severity", Value: "low"}) {
		t.Errorf("pass properties = %+v", pass.Properties)
	}
	if pass.Failure != nil || pass.Error != nil || pass.Skipped != nil {
		t.Errorf("pass case has an outcome element: %+v", pass)
	}

	fail := byName["fail-001"]
	if fail.Failure == nil {
		t.Fatal("fail case has no failure element")
	}
	if fail.Failure.Message != "status: got 200, want 403" {
		t.Errorf("failure message = %q", fail.Failure.Message)
	}
	if !strings.Contains(fail.Failure.Body, "header: X-CSRF-Token is absent") {
		t.Errorf("failure body = %q", fail.Failure.Body)
	}

	skip := byName["skip-001"]
	if skip.Skipped == nil || skip.Skipped.Message != "missing capabilities: mtls" {
		t.Errorf("skip element = %+v", skip.Skipped)
	}
	if skip.Time != "0.000" {
		t.Errorf("skip time = %q, want 0.000", skip.Time)
	}

	errorCase := byName["error-001"]
	if errorCase.Error == nil {
		t.Fatal("error case has no error element")
	}
	if !strings.Contains(errorCase.Error.Body, `<&>`) {
		t.Errorf("error body lost escaped content: %q", errorCase.Error.Body)
	}

	if strings.Contains(buf.String(), "connection refused <&>") {
		t.Error("report contains unescaped XML")
	}
}

func TestWriteJUnitEmpty(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteJUnit(&buf, nil); err != nil {
		t.Fatal(err)
	}
	var suite junitTestSuite
	if err := xml.Unmarshal(buf.Bytes(), &suite); err != nil {
		t.Fatalf("unmarshal report: %v\n%s", err, buf.String())
	}
	if suite.Tests != 0 || suite.Failures != 0 || suite.Errors != 0 || suite.Skipped != 0 {
		t.Errorf("counts = %+v, want zero", suite)
	}
	if suite.Time != "0.000" {
		t.Errorf("time = %q, want 0.000", suite.Time)
	}
}
