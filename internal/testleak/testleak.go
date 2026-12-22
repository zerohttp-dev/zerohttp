// Package testleak detects goroutines left running after a package's tests.
//
// It is a standard-library alternative to an external leak checker so the core
// module keeps its zero-dependency promise.
package testleak

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Run executes m and returns a non-zero exit code when a goroutine whose stack
// contains one of the markers is still running after the tests finish.
func Run(m *testing.M, markers ...string) int {
	code := m.Run()
	if code != 0 {
		return code
	}
	stacks, ok := waitForClear(markers, 2*time.Second)
	if !ok {
		fmt.Fprintf(os.Stderr, "goroutine leak detected:\n%s\n", strings.Join(stacks, "\n\n"))
		return 1
	}
	return 0
}

func waitForClear(markers []string, timeout time.Duration) ([]string, bool) {
	deadline := time.Now().Add(timeout)
	for {
		stacks := matching(markers)
		if len(stacks) == 0 {
			return nil, true
		}
		if !time.Now().Before(deadline) {
			return stacks, false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func matching(markers []string) []string {
	size := 1 << 20
	var buf []byte
	for {
		buf = make([]byte, size)
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		size *= 2
	}

	var leaks []string
	for block := range strings.SplitSeq(string(buf), "\n\n") {
		block = strings.TrimSpace(block)
		if block == "" {
			continue
		}
		// The main test goroutine runs TestMain and this helper, so its own
		// stack would otherwise match the package marker.
		if strings.Contains(block, "internal/testleak.") || strings.Contains(block, "_testmain.go") {
			continue
		}
		for _, marker := range markers {
			if strings.Contains(block, marker) {
				leaks = append(leaks, block)
				break
			}
		}
	}
	return leaks
}
