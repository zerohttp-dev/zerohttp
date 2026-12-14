package sse

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestNewEventStream(t *testing.T) {
	t.Run("successfully creates SSE", func(t *testing.T) {
		w := httptest.NewRecorder()
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlainCharset)
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)
		defer func() { _ = stream.Close() }()

		// SSE owns the response headers; a middleware default Content-Type is
		// replaced. Connection is connection-specific and is not set.
		zhtest.AssertWith(t, w).
			Header(httpx.HeaderContentType, httpx.MIMETextEventStream).
			Header(httpx.HeaderCacheControl, "no-cache")
		zhtest.AssertEqual(t, "", w.Header().Get(httpx.HeaderConnection))

		// Setup does not commit or flush; the first event does.
		zhtest.AssertFalse(t, w.Flushed)
		zhtest.AssertEqual(t, 0, w.Body.Len())

		err = stream.Send(Event{Data: []byte("hello")})
		zhtest.AssertNoError(t, err)
		zhtest.AssertTrue(t, w.Flushed)
	})

	t.Run("returns error if headers already sent", func(t *testing.T) {
		w := &headerWrittenRecorder{
			ResponseRecorder: httptest.NewRecorder(),
			written:          true,
		}
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		_, err := New(w, r)
		zhtest.AssertError(t, err)
	})
}

// headerWrittenRecorder reports whether a response has been committed, like
// zerohttp's response writer.
type headerWrittenRecorder struct {
	*httptest.ResponseRecorder
	written bool
}

func (w *headerWrittenRecorder) HeaderWritten() bool { return w.written }

func TestEventStream_Send(t *testing.T) {
	t.Run("sends simple event", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		event := Event{
			Data: []byte("hello world"),
		}

		err = stream.Send(event)
		zhtest.AssertNoError(t, err)

		// Check body
		zhtest.AssertWith(t, w).BodyContains("data: hello world\n")
	})

	t.Run("sends event with all fields", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		event := Event{
			ID:    "123",
			Name:  "update",
			Data:  []byte("test data"),
			Retry: 5000 * time.Millisecond,
		}

		err = stream.Send(event)
		zhtest.AssertNoError(t, err)

		zhtest.AssertWith(t, w).
			BodyContains("id: 123\n").
			BodyContains("event: update\n").
			BodyContains("retry: 5000\n").
			BodyContains("data: test data\n")
	})

	t.Run("handles multi-line data", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		event := Event{
			Data: []byte("line1\nline2\nline3"),
		}

		err = stream.Send(event)
		zhtest.AssertNoError(t, err)

		zhtest.AssertWith(t, w).BodyContains("data: line1\ndata: line2\ndata: line3\n")
	})

	t.Run("returns error after close", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		_ = stream.Close()

		event := Event{Data: []byte("test")}
		err = stream.Send(event)
		zhtest.AssertError(t, err)
	})

	t.Run("rejects event ID with CR", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		event := Event{ID: "abc\rdef", Data: []byte("test")}
		err = stream.Send(event)
		zhtest.AssertError(t, err)
	})

	t.Run("rejects event ID with LF", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		event := Event{ID: "abc\ndef", Data: []byte("test")}
		err = stream.Send(event)
		zhtest.AssertError(t, err)
	})

	t.Run("rejects event ID with NULL", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		event := Event{ID: "abc\x00def", Data: []byte("test")}
		err = stream.Send(event)
		zhtest.AssertError(t, err)
	})

	t.Run("rejects event name with CR", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		event := Event{Name: "update\rnotify", Data: []byte("test")}
		err = stream.Send(event)
		zhtest.AssertError(t, err)
	})

	t.Run("rejects event name with LF", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		event := Event{Name: "update\nnotify", Data: []byte("test")}
		err = stream.Send(event)
		zhtest.AssertError(t, err)
	})
}

func TestEventStream_SendComment(t *testing.T) {
	t.Run("sends comment", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		err = stream.SendComment("keepalive")
		zhtest.AssertNoError(t, err)

		zhtest.AssertWith(t, w).BodyContains(": keepalive\n")
	})
}

func TestEventStream_SetRetry(t *testing.T) {
	t.Run("sets default retry", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)
		defer func() { _ = stream.Close() }()

		err = stream.SetRetry(10 * time.Second)
		zhtest.AssertNoError(t, err)

		// Send event without retry - should use default
		event := Event{Data: []byte("test")}
		err = stream.Send(event)
		zhtest.AssertNoError(t, err)

		zhtest.AssertWith(t, w).BodyContains("retry: 10000\n")
	})
}

func TestEventStream_ContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/sse", nil).WithContext(ctx)

	stream, err := New(w, r)
	zhtest.AssertNoError(t, err)

	// Cancel context
	cancel()
	time.Sleep(50 * time.Millisecond) // Let cancellation propagate

	// Send should fail after context cancellation
	event := Event{Data: []byte("test")}
	err = stream.Send(event)
	zhtest.AssertError(t, err)
}

// errorWriter is a ResponseWriter that fails on write
type errorWriter struct {
	http.ResponseWriter
	header http.Header
}

func (e *errorWriter) Header() http.Header {
	return e.header
}

func (e *errorWriter) Write([]byte) (int, error) {
	return 0, fmt.Errorf("write error")
}

func (e *errorWriter) WriteHeader(code int) {}

func TestEventStream_Send_WriteError(t *testing.T) {
	t.Run("returns error on write failure", func(t *testing.T) {
		header := make(http.Header)
		hew := &errorWriter{header: header}
		// Create a flusher that works
		f := &flusherWriter{ResponseWriter: hew, header: header}

		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream := &SSE{
			w:       f,
			flusher: f,
			ctx:     r.Context(),
			closed:  make(chan struct{}),
			cancel:  func() {},
		}

		event := Event{Data: []byte("test")}
		err := stream.Send(event)
		zhtest.AssertError(t, err)
	})
}

func TestEventStream_SendComment_WriteError(t *testing.T) {
	t.Run("returns error on write failure", func(t *testing.T) {
		header := make(http.Header)
		hew := &errorWriter{header: header}
		f := &flusherWriter{ResponseWriter: hew, header: header}

		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream := &SSE{
			w:       f,
			flusher: f,
			ctx:     r.Context(),
			closed:  make(chan struct{}),
			cancel:  func() {},
		}

		err := stream.SendComment("test")
		zhtest.AssertError(t, err)
	})
}

func TestEventStream_SendComment_ContextCancelled(t *testing.T) {
	t.Run("returns error when context cancelled", func(t *testing.T) {
		w := httptest.NewRecorder()
		ctx, cancel := context.WithCancel(context.Background())
		r := httptest.NewRequest(http.MethodGet, "/sse", nil).WithContext(ctx)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		cancel()
		time.Sleep(10 * time.Millisecond)

		err = stream.SendComment("test")
		zhtest.AssertError(t, err)
	})
}

func TestIsClientDisconnected(t *testing.T) {
	t.Run("returns false for active request", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		zhtest.AssertFalse(t, IsClientDisconnected(r))
	})

	t.Run("returns true for cancelled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		r := httptest.NewRequest(http.MethodGet, "/sse", nil).WithContext(ctx)

		cancel()
		time.Sleep(10 * time.Millisecond) // Let cancellation propagate

		zhtest.AssertTrue(t, IsClientDisconnected(r))
	})
}

func TestSSE_GoroutineCleanup(t *testing.T) {
	t.Run("monitor goroutine exits on close", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		// Close the stream
		err = stream.Close()
		zhtest.AssertNoError(t, err)

		// Wait for monitor goroutine to exit
		done := make(chan struct{})
		go func() {
			stream.WaitDone()
			close(done)
		}()

		select {
		case <-done:
			// Goroutine exited successfully
		case <-time.After(time.Second):
			zhtest.AssertFail(t, "monitor goroutine did not exit within timeout")
		}
	})

	t.Run("monitor goroutine exits on context cancellation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil).WithContext(ctx)

		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		// Cancel the context
		cancel()

		// Wait for monitor goroutine to exit
		done := make(chan struct{})
		go func() {
			stream.WaitDone()
			close(done)
		}()

		select {
		case <-done:
			// Goroutine exited successfully
		case <-time.After(time.Second):
			zhtest.AssertFail(t, "monitor goroutine did not exit within timeout")
		}
	})

	t.Run("no goroutine leak on multiple create/close cycles", func(t *testing.T) {
		// Get initial goroutine count
		runtime.GC()
		time.Sleep(100 * time.Millisecond)
		initial := runtime.NumGoroutine()

		// Create and close many SSE connections
		for range 50 {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/sse", nil)

			stream, err := New(w, r)
			zhtest.AssertNoError(t, err)

			// Send an event
			_ = stream.Send(Event{Data: []byte("test")})

			// Close and wait for cleanup
			_ = stream.Close()
			stream.WaitDone()
		}

		// Give goroutines time to exit
		runtime.GC()
		time.Sleep(100 * time.Millisecond)

		final := runtime.NumGoroutine()

		zhtest.AssertEqual(t, initial, final)
	})

	t.Run("no goroutine leak on context cancellation", func(t *testing.T) {
		// Get initial goroutine count
		runtime.GC()
		time.Sleep(100 * time.Millisecond)
		initial := runtime.NumGoroutine()

		// Create and cancel many contexts
		for range 50 {
			ctx, cancel := context.WithCancel(context.Background())
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/sse", nil).WithContext(ctx)

			stream, err := New(w, r)
			zhtest.AssertNoError(t, err)

			// Cancel context and wait for cleanup
			cancel()
			stream.WaitDone()
		}

		// Give goroutines time to exit
		runtime.GC()
		time.Sleep(100 * time.Millisecond)

		final := runtime.NumGoroutine()

		zhtest.AssertEqual(t, initial, final)
	})
}

// blockingSSEWriter stalls in Write until released or a write deadline is
// set, simulating a client whose socket no longer accepts data.
type blockingSSEWriter struct {
	header       http.Header
	started      chan struct{}
	release      chan struct{}
	deadline     chan struct{}
	once         sync.Once
	deadlineOnce sync.Once
}

func newBlockingSSEWriter() *blockingSSEWriter {
	return &blockingSSEWriter{
		header:   make(http.Header),
		started:  make(chan struct{}),
		release:  make(chan struct{}),
		deadline: make(chan struct{}),
	}
}

func (w *blockingSSEWriter) Header() http.Header { return w.header }

func (w *blockingSSEWriter) WriteHeader(int) {}

func (w *blockingSSEWriter) SetWriteDeadline(t time.Time) error {
	if !t.IsZero() {
		w.deadlineOnce.Do(func() { close(w.deadline) })
	}
	return nil
}

func (w *blockingSSEWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.started) })
	select {
	case <-w.release:
		return len(p), nil
	case <-w.deadline:
		return 0, fmt.Errorf("write deadline exceeded")
	}
}

func (w *blockingSSEWriter) Flush() {}

func TestSSE_CloseAbortsBlockedSend(t *testing.T) {
	w := newBlockingSSEWriter()
	stream, err := New(w, httptest.NewRequest(http.MethodGet, "/sse", nil))
	zhtest.AssertNoError(t, err)

	sendDone := make(chan error, 1)
	go func() {
		sendDone <- stream.Send(Event{Data: []byte("blocked")})
	}()

	select {
	case <-w.started:
	case <-time.After(2 * time.Second):
		t.Fatal("Send did not reach Write")
	}

	closeDone := make(chan error, 1)
	go func() {
		closeDone <- stream.Close()
	}()

	select {
	case err := <-closeDone:
		zhtest.AssertNoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("Close blocked behind a stalled Send")
	}

	select {
	case <-stream.Done():
	case <-time.After(time.Second):
		t.Fatal("Done was not closed by Close")
	}

	select {
	case err := <-sendDone:
		if err == nil {
			t.Fatal("Send succeeded after Close aborted its write")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Send did not return after Close")
	}
}

// releaseOnlyWriter blocks in Write until released and ignores write
// deadlines, so a test can hold the write token without arming an abort.
type releaseOnlyWriter struct {
	header  http.Header
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func newReleaseOnlyWriter() *releaseOnlyWriter {
	return &releaseOnlyWriter{
		header:  make(http.Header),
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
}

func (w *releaseOnlyWriter) Header() http.Header              { return w.header }
func (w *releaseOnlyWriter) WriteHeader(int)                  {}
func (w *releaseOnlyWriter) SetWriteDeadline(time.Time) error { return nil }
func (w *releaseOnlyWriter) Flush()                           {}
func (w *releaseOnlyWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.started) })
	<-w.release
	return len(p), nil
}

func TestSSE_BlockedWriteDoesNotBlockOtherSenders(t *testing.T) {
	w := newReleaseOnlyWriter()
	stream, err := New(w, httptest.NewRequest(http.MethodGet, "/sse", nil))
	zhtest.AssertNoError(t, err)

	sendDone := make(chan error, 1)
	go func() {
		sendDone <- stream.Send(Event{Data: []byte("blocked")})
	}()

	select {
	case <-w.started:
	case <-time.After(2 * time.Second):
		t.Fatal("Send did not reach Write")
	}

	// A heartbeat must not wait behind the stalled write indefinitely.
	start := time.Now()
	err = stream.sendCommentWithWriteTimeout("ping", 20*time.Millisecond)
	if err == nil {
		t.Fatal("SendComment succeeded while another write was stalled")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("SendComment blocked for %v behind a stalled write", elapsed)
	}

	close(w.release)
	select {
	case err := <-sendDone:
		zhtest.AssertNoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("Send did not finish after the writer was released")
	}
	zhtest.AssertNoError(t, stream.Close())
}

func TestSSE_SetWriteTimeoutDisablesArmedDeadline(t *testing.T) {
	w := newDeadlineWriter(false)
	stream, err := New(w, httptest.NewRequest(http.MethodGet, "/sse", nil))
	zhtest.AssertNoError(t, err)
	t.Cleanup(func() { _ = stream.Close() })

	stream.SetWriteTimeout(50 * time.Millisecond)
	zhtest.AssertNoError(t, stream.Send(Event{Data: []byte("one")}))
	zhtest.AssertFalse(t, w.currentDeadline().IsZero())

	stream.SetWriteTimeout(0)
	zhtest.AssertTrue(t, w.currentDeadline().IsZero())

	// A send after disabling the deadline must not be cut off by the deadline
	// that was armed for the earlier timeout.
	zhtest.AssertNoError(t, stream.Send(Event{Data: []byte("two")}))
	zhtest.AssertTrue(t, w.currentDeadline().IsZero())
}
