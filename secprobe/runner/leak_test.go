package runner

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type leakCounts struct {
	mu      sync.Mutex
	counts  []int
	last    int
	matches []string
}

func (l *leakCounts) next() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.counts) > 0 {
		l.last = l.counts[0]
		l.counts = l.counts[1:]
	}
	return l.last
}

func (l *leakCounts) seen() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.matches...)
}

func newLeakFixture(t *testing.T, counts []int) (*httptest.Server, *leakCounts) {
	t.Helper()
	state := &leakCounts{counts: counts}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /tests/meta/goroutines", func(w http.ResponseWriter, r *http.Request) {
		state.mu.Lock()
		state.matches = append(state.matches, r.URL.Query().Get("match"))
		state.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"total":100,"matched":%d}`, state.next())
	})
	mux.HandleFunc("GET /tests/work", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /tests/meta/reset", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	return httptest.NewServer(mux), state
}

func leakCaseJSON(id string, settleMillis int) string {
	return fmt.Sprintf(`{
  "version": 1,
  "id": %q,
  "name": "leak test",
  "group": "alpha",
  "severity": "medium",
  "references": ["RFC 9110"],
  "endpoint": "/tests/work",
  "request": {"method": "GET"},
  "expect": {"status": 200},
  "leak": {"match": "alpha", "settleMillis": %d, "maxDelta": 0}
}`, id, settleMillis)
}

func TestRunLeakAssertionPasses(t *testing.T) {
	server, state := newLeakFixture(t, []int{0, 0})
	defer server.Close()
	dir := t.TempDir()
	writeCase(t, dir, "leak.json", leakCaseJSON("alpha-leak-pass-001", 200))

	results, err := Run(context.Background(), Options{
		BaseURL:  server.URL,
		CasesDir: dir,
		NoReset:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || !results[0].Passed() {
		t.Fatalf("results = %+v, want one passing case", results)
	}
	for _, match := range state.seen() {
		if match != "alpha" {
			t.Fatalf("match query = %q, want alpha", match)
		}
	}
}

func TestRunLeakAssertionFails(t *testing.T) {
	server, _ := newLeakFixture(t, []int{0, 2})
	defer server.Close()
	dir := t.TempDir()
	writeCase(t, dir, "leak.json", leakCaseJSON("alpha-leak-fail-001", 60))

	results, err := Run(context.Background(), Options{
		BaseURL:  server.URL,
		CasesDir: dir,
		NoReset:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Passed() {
		t.Fatalf("results = %+v, want one failing case", results)
	}
	if len(results[0].Failures) != 1 || !strings.Contains(results[0].Failures[0], "delta 2") {
		t.Fatalf("failures = %v, want a delta failure", results[0].Failures)
	}
}

func TestRunLeakAssertionRequiresPeak(t *testing.T) {
	server, _ := newLeakFixture(t, []int{0, 0})
	defer server.Close()
	dir := t.TempDir()
	body := strings.Replace(leakCaseJSON("alpha-leak-peak-001", 60), `"maxDelta": 0`, `"maxDelta": 0, "minPeak": 1`, 1)
	writeCase(t, dir, "leak.json", body)

	results, err := Run(context.Background(), Options{
		BaseURL:  server.URL,
		CasesDir: dir,
		NoReset:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Passed() {
		t.Fatalf("results = %+v, want one failing case", results)
	}
	if len(results[0].Failures) != 1 || !strings.Contains(results[0].Failures[0], "never reached") {
		t.Fatalf("failures = %v, want a peak failure", results[0].Failures)
	}
}

func TestLeakAssertionValidate(t *testing.T) {
	tests := []struct {
		name string
		leak LeakAssertion
		want string
	}{
		{"missing match", LeakAssertion{}, "match is required"},
		{"relative endpoint", LeakAssertion{Endpoint: "meta", Match: "alpha"}, "endpoint must start with /"},
		{"negative settle", LeakAssertion{Match: "alpha", SettleMillis: -1}, "settleMillis"},
		{"large settle", LeakAssertion{Match: "alpha", SettleMillis: 60001}, "settleMillis"},
		{"negative delta", LeakAssertion{Match: "alpha", MaxDelta: -1}, "maxDelta"},
		{"negative peak", LeakAssertion{Match: "alpha", MinPeak: -1}, "minPeak"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.leak.validate()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestLoadRejectsInvalidLeakAssertion(t *testing.T) {
	dir := t.TempDir()
	body := strings.Replace(leakCaseJSON("alpha-leak-bad-001", 100), `"match": "alpha"`, `"match": ""`, 1)
	if err := os.WriteFile(filepath.Join(dir, "bad.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDir(dir); err == nil || !strings.Contains(err.Error(), "match is required") {
		t.Fatalf("err = %v, want a match error", err)
	}
}
