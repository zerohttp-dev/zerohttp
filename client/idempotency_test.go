package client

import (
	"regexp"
	"testing"
)

func TestNewIdempotencyKey(t *testing.T) {
	pattern := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	seen := make(map[string]bool)
	for range 100 {
		key := NewIdempotencyKey()
		if !pattern.MatchString(key) {
			t.Fatalf("NewIdempotencyKey() = %q", key)
		}
		if seen[key] {
			t.Fatalf("NewIdempotencyKey() repeated %q", key)
		}
		seen[key] = true
	}
}
