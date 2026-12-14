package sse

import (
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

// scriptedWriter records deadline changes and releases writes one at a time so
// tests can control which send holds the write token.
type scriptedWriter struct {
	header http.Header

	mu       sync.Mutex
	deadline time.Time
	writes   int

	started       chan int
	permit        chan struct{}
	deadlineCalls chan time.Time
}

func newScriptedWriter() *scriptedWriter {
	return &scriptedWriter{
		header:        make(http.Header),
		started:       make(chan int, 16),
		permit:        make(chan struct{}, 16),
		deadlineCalls: make(chan time.Time, 16),
	}
}

func (w *scriptedWriter) Header() http.Header { return w.header }
func (w *scriptedWriter) WriteHeader(int)     {}
func (w *scriptedWriter) Flush()              {}

func (w *scriptedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.writes++
	n := w.writes
	w.mu.Unlock()
	w.started <- n
	<-w.permit

	w.mu.Lock()
	deadline := w.deadline
	w.mu.Unlock()
	if deadline.IsZero() {
		return len(p), nil
	}
	if wait := time.Until(deadline); wait > 0 {
		time.Sleep(wait)
	}
	return 0, os.ErrDeadlineExceeded
}

func (w *scriptedWriter) SetWriteDeadline(deadline time.Time) error {
	w.mu.Lock()
	w.deadline = deadline
	w.mu.Unlock()
	select {
	case w.deadlineCalls <- deadline:
	default:
	}
	return nil
}

func (w *scriptedWriter) currentDeadline() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.deadline
}

func (w *scriptedWriter) waitWrite(t *testing.T, want int) {
	t.Helper()
	select {
	case n := <-w.started:
		if n == want {
			return
		}
		t.Fatalf("write %d started, want %d", n, want)
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for write %d", want)
	}
}

func waitForImmediateDeadline(t *testing.T, w *scriptedWriter) time.Time {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case call := <-w.deadlineCalls:
			if !call.IsZero() && !call.After(time.Now().Add(100*time.Millisecond)) {
				return call
			}
		case <-time.After(time.Millisecond):
		}
	}
	t.Fatal("timed out waiting for an immediate write deadline")
	return time.Time{}
}

func TestSSE_SetWriteTimeoutLeavesExplicitDeadline(t *testing.T) {
	w := newScriptedWriter()
	stream, err := New(w, httptest.NewRequest(http.MethodGet, "/sse", nil))
	zhtest.AssertNoError(t, err)
	t.Cleanup(func() {
		for range 4 {
			select {
			case w.permit <- struct{}{}:
			default:
			}
		}
		_ = stream.Close()
	})

	done := make(chan error, 1)
	go func() { done <- stream.SendWithTimeout(Event{Data: []byte("bounded")}, 50*time.Millisecond) }()
	w.waitWrite(t, 1)
	zhtest.AssertFalse(t, w.currentDeadline().IsZero())

	stream.SetWriteTimeout(0)
	zhtest.AssertFalse(t, w.currentDeadline().IsZero())

	w.permit <- struct{}{}
	select {
	case err := <-done:
		zhtest.AssertError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("SendWithTimeout did not return")
	}
}

func TestSSE_SetWriteTimeoutLeavesCloseDeadline(t *testing.T) {
	w := newScriptedWriter()
	stream, err := New(w, httptest.NewRequest(http.MethodGet, "/sse", nil))
	zhtest.AssertNoError(t, err)
	stream.SetWriteTimeout(500 * time.Millisecond)
	t.Cleanup(func() {
		for range 4 {
			select {
			case w.permit <- struct{}{}:
			default:
			}
		}
		_ = stream.Close()
	})

	sendDone := make(chan error, 1)
	go func() { sendDone <- stream.Send(Event{Data: []byte("blocked")}) }()
	w.waitWrite(t, 1)

	closeDone := make(chan struct{})
	go func() {
		_ = stream.Close()
		close(closeDone)
	}()

	// Close arms an immediate deadline before it waits for the write token.
	waitForImmediateDeadline(t, w)
	stream.SetWriteTimeout(0)
	zhtest.AssertFalse(t, w.currentDeadline().IsZero())

	w.permit <- struct{}{}
	select {
	case <-closeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not return after the write was released")
	}
	select {
	case err := <-sendDone:
		_ = err
	case <-time.After(2 * time.Second):
		t.Fatal("Send did not return after the write was released")
	}
}

func TestSSE_SetWriteTimeoutDoesNotRearmStaleDeadline(t *testing.T) {
	w := newScriptedWriter()
	stream, err := New(w, httptest.NewRequest(http.MethodGet, "/sse", nil))
	zhtest.AssertNoError(t, err)
	stream.SetWriteTimeout(50 * time.Millisecond)
	t.Cleanup(func() {
		for range 8 {
			select {
			case w.permit <- struct{}{}:
			default:
			}
		}
		_ = stream.Close()
	})

	// The first send holds the token without a deadline, so a second send
	// captures the old timeout while it waits.
	firstDone := make(chan error, 1)
	go func() { firstDone <- stream.SendWithTimeout(Event{Data: []byte("first")}, 0) }()
	w.waitWrite(t, 1)

	secondDone := make(chan error, 1)
	go func() { secondDone <- stream.Send(Event{Data: []byte("second")}) }()
	time.Sleep(10 * time.Millisecond)

	stream.SetWriteTimeout(0)
	w.permit <- struct{}{}
	select {
	case err := <-firstDone:
		zhtest.AssertNoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("first send did not return")
	}

	// The second send starts with the disabled timeout and must not rearm the
	// timeout captured before the disable.
	w.waitWrite(t, 2)
	zhtest.AssertTrue(t, w.currentDeadline().IsZero())
	w.permit <- struct{}{}
	select {
	case err := <-secondDone:
		zhtest.AssertNoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("second send did not return")
	}

	// A send issued after the disable is not cut off by a stale deadline.
	thirdDone := make(chan error, 1)
	go func() { thirdDone <- stream.Send(Event{Data: []byte("third")}) }()
	w.waitWrite(t, 3)
	w.permit <- struct{}{}
	select {
	case err := <-thirdDone:
		zhtest.AssertNoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("third send did not return")
	}
}
