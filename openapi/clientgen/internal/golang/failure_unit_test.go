package golang

import (
	"slices"
	"strings"
	"testing"

	engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

func TestFailureField(t *testing.T) {
	used := map[string]bool{}
	if got := failureField("default", used); got != "Default" {
		t.Fatalf("default = %q", got)
	}
	if got := failureField("404", used); got != "Status404" {
		t.Fatalf("404 = %q", got)
	}
	if got := failureField("404", used); got != "Status4042" {
		t.Fatalf("collision = %q", got)
	}
}

func TestFailureImportPaths(t *testing.T) {
	base := []string{`zhclient "go.zerohttp.dev/client/v2"`}
	if got := failureImportPaths(&typeIR{}); !slices.Equal(got, base) {
		t.Fatalf("nil paths = %v", got)
	}
	text := failureImportPaths(&typeIR{Failure: &failureIR{Statuses: []failureStatusIR{
		{Kind: engine.ResponseText},
	}}})
	if !slices.Equal(text, base) {
		t.Fatalf("text paths = %v", text)
	}
	jsonPaths := failureImportPaths(&typeIR{Failure: &failureIR{Statuses: []failureStatusIR{
		{Kind: engine.ResponseJSON, Type: "time.Time"},
	}}})
	for _, want := range []string{`"encoding/json"`, `"time"`} {
		if !slices.Contains(jsonPaths, want) {
			t.Fatalf("json paths are missing %q: %v", want, jsonPaths)
		}
	}
}

func TestFailureCondition(t *testing.T) {
	tests := map[string]string{
		"default": "default",
		"4XX":     "base.StatusCode >= 400 && base.StatusCode < 500",
		"404":     "base.StatusCode == 404",
	}
	for code, want := range tests {
		if got := failureCondition(code); got != want {
			t.Errorf("failureCondition(%q) = %q, want %q", code, got, want)
		}
	}
	if !engine.IsStatusWildcard("5XX") || engine.IsStatusWildcard("500") || engine.IsStatusWildcard("5X") {
		t.Fatal("engine.IsStatusWildcard returned the wrong result")
	}
}

func TestWriteFailureBranches(t *testing.T) {
	var empty strings.Builder
	writeFailure(&empty, &typeIR{})
	if empty.Len() != 0 {
		t.Fatalf("nil failure wrote %q", empty.String())
	}

	tests := []struct {
		name    string
		failure *failureIR
		want    []string
	}{
		{
			name: "exact with default",
			failure: &failureIR{Statuses: []failureStatusIR{
				{Code: "404", Field: "Status404", Kind: engine.ResponseJSON, Type: "*Problem", Doc: "not found"},
				{Code: "default", Field: "Default", Kind: engine.ResponseText, Type: "string"},
			}},
			want: []string{
				"switch base.StatusCode {",
				"case 404:",
				"default:",
				"var value *Problem",
				"e.Status404 = value",
				"value := string(base.Body)",
				"e.Default = &value",
				"// not found",
			},
		},
		{
			name: "wildcard with default",
			failure: &failureIR{Statuses: []failureStatusIR{
				{Code: "4XX", Field: "Status4XX", Kind: engine.ResponseJSON, Type: "Problem"},
				{Code: "default", Field: "Default", Kind: engine.ResponseNone},
			}},
			want: []string{
				"switch {",
				"case base.StatusCode >= 400 && base.StatusCode < 500:",
				"var value Problem",
				"e.Status4XX = &value",
				"default:",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b strings.Builder
			writeFailure(&b, &typeIR{Name: "GetError", Failure: tt.failure})
			out := b.String()
			for _, want := range tt.want {
				if !strings.Contains(out, want) {
					t.Errorf("failure is missing %q:\n%s", want, out)
				}
			}
		})
	}
}

func TestBuildFailureError(t *testing.T) {
	g := &goBuilder{tb: newTypeBuilder(nil, false)}
	if _, err := g.buildFailure("GetUser", "responses", []*engine.Response{{
		Status: "500", Kind: engine.ResponseJSON, MediaType: "application/json",
	}}); err == nil {
		t.Fatal("unconstrained error body succeeded")
	}
}
