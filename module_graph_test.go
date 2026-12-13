package zerohttp

import (
	"os"
	"strings"
	"testing"
)

// TestCoreModuleHasNoDependencies guards the zero-dependency promise: core may
// only use the standard library, so any require directive is a regression.
func TestCoreModuleHasNoDependencies(t *testing.T) {
	data, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}

	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "require (" || strings.HasPrefix(line, "require ") {
			t.Fatalf("core go.mod must not require third-party modules, found %q", line)
		}
	}
}
