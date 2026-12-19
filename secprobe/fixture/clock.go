package fixture

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// testClock is a manually advanced clock for time-dependent cases. The runner
// resets it before each case, so every case starts at the same base time.
type testClock struct {
	mu     sync.Mutex
	base   time.Time
	offset time.Duration
}

func newTestClock() *testClock {
	return &testClock{base: time.Now()}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.base.Add(c.offset)
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.offset += d
}

func (c *testClock) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.offset = 0
}

// clockAdvance moves the fixture clock forward. Cache cases use it instead of
// sleeping to cross a freshness or stale window.
func (s *State) clockAdvance(w http.ResponseWriter, r *http.Request) {
	const maxAdvanceMillis = int64(24 * time.Hour / time.Millisecond)
	var body struct {
		Milliseconds int64 `json:"milliseconds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil ||
		body.Milliseconds < 0 || body.Milliseconds > maxAdvanceMillis {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{
			"detail": "milliseconds must be between 0 and 86400000",
		})
		return
	}
	s.clock.Advance(time.Duration(body.Milliseconds) * time.Millisecond)
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
