package runner

import (
	"crypto/tls"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestCheckHeaderSetCount(t *testing.T) {
	header := http.Header{}
	header.Add("Set-Cookie", "a=1")
	header.Add("Set-Cookie", "b=2")
	header.Set("X-Single", "one")

	assertions := map[string]HeaderAssertion{
		"Set-Cookie": {Count: new(2)},
		"X-Single":   {Count: new(1)},
	}
	if failures := checkHeaderSet("header", header, assertions); len(failures) != 0 {
		t.Fatalf("unexpected failures: %v", failures)
	}

	wrong := new(1)
	failures := checkHeaderSet("header", header, map[string]HeaderAssertion{
		"Set-Cookie": {Count: wrong},
	})
	if len(failures) != 1 || !strings.Contains(failures[0], "want count 1, got 2") {
		t.Fatalf("failures = %v", failures)
	}
}

func TestCheckTLS(t *testing.T) {
	state := &tls.ConnectionState{
		Version:     tls.VersionTLS13,
		CipherSuite: tls.TLS_AES_128_GCM_SHA256,
	}
	cipher := tls.CipherSuiteName(tls.TLS_AES_128_GCM_SHA256)

	passing := TLSAssertion{
		MinVersion: "TLS 1.2",
		MaxVersion: "TLS 1.3",
		Ciphers:    []string{cipher},
	}
	if failures := checkTLS(state, passing); len(failures) != 0 {
		t.Fatalf("unexpected failures: %v", failures)
	}

	if failures := checkTLS(nil, passing); len(failures) != 1 || !strings.Contains(failures[0], "not TLS") {
		t.Fatalf("nil state failures = %v", failures)
	}

	if failures := checkTLS(state, TLSAssertion{MinVersion: "TLS 1.3"}); len(failures) != 0 {
		t.Fatalf("min version failures = %v", failures)
	}
	failures := checkTLS(state, TLSAssertion{MaxVersion: "TLS 1.2"})
	if len(failures) != 1 || !strings.Contains(failures[0], "want at most TLS 1.2") {
		t.Fatalf("version failures = %v", failures)
	}

	failures = checkTLS(state, TLSAssertion{Ciphers: []string{"TLS_RSA_WITH_RC4_128_SHA"}})
	if len(failures) != 1 || !strings.Contains(failures[0], cipher) {
		t.Fatalf("cipher failures = %v", failures)
	}
}

func TestCheckDuration(t *testing.T) {
	within := &DurationAssertion{MinMillis: 40, MaxMillis: 5000}
	if failures := checkDuration(50*time.Millisecond, within); len(failures) != 0 {
		t.Fatalf("unexpected failures: %v", failures)
	}
	if failures := checkDuration(10*time.Millisecond, within); len(failures) != 1 || !strings.Contains(failures[0], "at least 40ms") {
		t.Fatalf("min failures = %v", failures)
	}
	if failures := checkDuration(6*time.Second, within); len(failures) != 1 || !strings.Contains(failures[0], "at most 5000ms") {
		t.Fatalf("max failures = %v", failures)
	}
	if failures := checkDuration(time.Second, nil); len(failures) != 0 {
		t.Fatalf("nil assertion failures = %v", failures)
	}
}

func TestExpectValidationForNewAssertions(t *testing.T) {
	valid := Expect{
		Status:   200,
		Trailers: map[string]HeaderAssertion{"X-Checksum": {Equals: new("abc")}},
		TLS:      &TLSAssertion{MinVersion: "TLS 1.2", Ciphers: []string{"TLS_AES_128_GCM_SHA256"}},
	}
	if err := valid.validate(); err != nil {
		t.Fatalf("valid expect rejected: %v", err)
	}

	negative := -1
	invalid := []Expect{
		{Status: 200, Headers: map[string]HeaderAssertion{"X": {Count: &negative}}},
		{Status: 200, Headers: map[string]HeaderAssertion{"X": {}}},
		{Status: 200, Trailers: map[string]HeaderAssertion{"X": {}}},
		{Status: 200, TLS: &TLSAssertion{}},
		{Status: 200, TLS: &TLSAssertion{MinVersion: "SSL 3.0"}},
		{Status: 200, TLS: &TLSAssertion{MinVersion: "TLS 1.3", MaxVersion: "TLS 1.2"}},
		{Status: 200, TLS: &TLSAssertion{Ciphers: []string{" "}}},
		{Status: 200, Duration: &DurationAssertion{}},
		{Status: 200, Duration: &DurationAssertion{MinMillis: -1}},
		{Status: 200, Duration: &DurationAssertion{MinMillis: 500, MaxMillis: 100}},
	}
	for i := range invalid {
		if err := invalid[i].validate(); err == nil {
			t.Errorf("invalid expect %d was accepted", i)
		}
	}
}

func TestValidateTLSAssertionProfile(t *testing.T) {
	httpCase := &Case{Profiles: []string{"http"}}
	if err := httpCase.validateTLSAssertionProfile(); err == nil {
		t.Fatal("http-only case accepted a TLS assertion")
	}
	mixed := &Case{Profiles: []string{"http", "tls"}}
	if err := mixed.validateTLSAssertionProfile(); err == nil {
		t.Fatal("mixed http/tls case accepted a TLS assertion")
	}
	if err := (&Case{Profiles: []string{"tls"}}).validateTLSAssertionProfile(); err != nil {
		t.Fatalf("tls case rejected: %v", err)
	}
	if err := (&Case{Profiles: []string{"mtls"}}).validateTLSAssertionProfile(); err != nil {
		t.Fatalf("mtls case rejected: %v", err)
	}
}

func TestShardCasesPartition(t *testing.T) {
	var cases []*Case
	for i := range 50 {
		cases = append(cases, &Case{ID: fmt.Sprintf("case-%02d", i)})
	}

	seen := make(map[string]int)
	for shard := 1; shard <= 4; shard++ {
		for _, c := range shardCases(cases, shard, 4) {
			seen[c.ID]++
		}
	}
	if len(seen) != len(cases) {
		t.Fatalf("shards covered %d cases, want %d", len(seen), len(cases))
	}
	for id, count := range seen {
		if count != 1 {
			t.Errorf("case %s appeared in %d shards", id, count)
		}
	}

	first := shardFor("stable-case-001", 7)
	for range 10 {
		if got := shardFor("stable-case-001", 7); got != first {
			t.Fatalf("shardFor is not stable: %d then %d", first, got)
		}
	}
	if first < 1 || first > 7 {
		t.Fatalf("shardFor = %d, want 1..7", first)
	}

	if err := validateShard(0, 4); err == nil {
		t.Fatal("shard index 0 was accepted")
	}
	if err := validateShard(5, 4); err == nil {
		t.Fatal("shard index above count was accepted")
	}
	if err := validateShard(2, 4); err != nil {
		t.Fatalf("valid shard rejected: %v", err)
	}
}
