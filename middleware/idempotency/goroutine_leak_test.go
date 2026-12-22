package idempotency

import (
	"os"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/internal/testleak"
)

// TestMain fails the package when a test leaves a goroutine running.
func TestMain(m *testing.M) {
	os.Exit(testleak.Run(m, "middleware/idempotency"))
}
