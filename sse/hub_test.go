package sse

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestHub(t *testing.T) {
	t.Run("registers and unregisters connections", func(t *testing.T) {
		hub := NewHub()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, _ := New(w, r)
		hub.Register(context.Background(), stream)

		zhtest.AssertEqual(t, 1, hub.ConnectionCount())

		hub.Unregister(context.Background(), stream)
		zhtest.AssertEqual(t, 0, hub.ConnectionCount())
	})

	t.Run("subscribes to topics", func(t *testing.T) {
		hub := NewHub()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, _ := New(w, r)
		hub.Subscribe(context.Background(), stream, "notifications")

		zhtest.AssertEqual(t, 1, hub.TopicCount("notifications"))

		hub.Unsubscribe(context.Background(), stream, "notifications")
		zhtest.AssertEqual(t, 0, hub.TopicCount("notifications"))
	})

	t.Run("broadcasts to all connections", func(t *testing.T) {
		hub := NewHub()

		// Create two streams
		w1 := httptest.NewRecorder()
		w2 := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream1, _ := New(w1, r)
		stream2, _ := New(w2, r)

		hub.Register(context.Background(), stream1)
		hub.Register(context.Background(), stream2)

		hub.Broadcast(context.Background(), Event{Data: []byte("hello all")})

		zhtest.AssertWith(t, w1).BodyContains("hello all")
		zhtest.AssertWith(t, w2).BodyContains("hello all")
	})

	t.Run("broadcasts to topic subscribers only", func(t *testing.T) {
		hub := NewHub()

		w1 := httptest.NewRecorder()
		w2 := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream1, _ := New(w1, r)
		stream2, _ := New(w2, r)

		hub.Subscribe(context.Background(), stream1, "topic1")
		hub.Subscribe(context.Background(), stream2, "topic2")

		hub.BroadcastTo(context.Background(), "topic1", Event{Data: []byte("topic1 message")})

		zhtest.AssertWith(t, w1).BodyContains("topic1 message")
		zhtest.AssertWith(t, w2).BodyNotContains("topic1 message")
	})

	t.Run("unsubscribe removes from all topics", func(t *testing.T) {
		hub := NewHub()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, _ := New(w, r)
		hub.Subscribe(context.Background(), stream, "topic1")
		hub.Subscribe(context.Background(), stream, "topic2")

		hub.Unregister(context.Background(), stream)

		zhtest.AssertEqual(t, 0, hub.TopicCount("topic1"))
		zhtest.AssertEqual(t, 0, hub.TopicCount("topic2"))
	})

	t.Run("auto-unregisters failed connections on broadcast", func(t *testing.T) {
		hub := NewHub()

		// Create a working stream
		w1 := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		stream1, _ := New(w1, r)
		hub.Register(context.Background(), stream1)

		// Create a stream with an error writer that will fail on send
		header := make(http.Header)
		ew := &errorWriter{header: header}
		fw := &flusherWriter{ResponseWriter: ew, header: header}
		badStream := &SSE{
			w:       fw,
			flusher: fw,
			ctx:     r.Context(),
			closed:  make(chan struct{}),
			done:    make(chan struct{}),
			cancel:  func() {},
		}
		hub.Register(context.Background(), badStream)

		zhtest.AssertEqual(t, 2, hub.ConnectionCount())

		// Broadcast should auto-unregister the failed connection
		hub.Broadcast(context.Background(), Event{Data: []byte("test")})

		zhtest.AssertEqual(t, 1, hub.ConnectionCount())
	})

	t.Run("auto-unregisters failed connections on broadcast to topic", func(t *testing.T) {
		hub := NewHub()

		// Create a working stream
		w1 := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		stream1, _ := New(w1, r)
		hub.Subscribe(context.Background(), stream1, "test-topic")

		// Create a stream with an error writer
		header := make(http.Header)
		ew := &errorWriter{header: header}
		fw := &flusherWriter{ResponseWriter: ew, header: header}
		badStream := &SSE{
			w:       fw,
			flusher: fw,
			ctx:     r.Context(),
			closed:  make(chan struct{}),
			done:    make(chan struct{}),
			cancel:  func() {},
		}
		hub.Subscribe(context.Background(), badStream, "test-topic")

		zhtest.AssertEqual(t, 2, hub.TopicCount("test-topic"))

		// Broadcast should auto-unregister the failed connection
		hub.BroadcastTo(context.Background(), "test-topic", Event{Data: []byte("test")})

		zhtest.AssertEqual(t, 1, hub.TopicCount("test-topic"))
	})

	t.Run("calls OnBroadcast hook", func(t *testing.T) {
		hub := NewHub()

		var called bool
		var received Event
		hub.OnBroadcast = func(event Event) {
			called = true
			received = event
		}

		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		stream, _ := New(w, r)
		hub.Register(context.Background(), stream)

		event := Event{Data: []byte("hook test")}
		hub.Broadcast(context.Background(), event)

		zhtest.AssertEqual(t, true, called)
		zhtest.AssertEqual(t, string(event.Data), string(received.Data))
	})

	t.Run("calls OnBroadcastTo hook", func(t *testing.T) {
		hub := NewHub()

		var called bool
		var receivedTopic string
		var received Event
		hub.OnBroadcastTo = func(topic string, event Event) {
			called = true
			receivedTopic = topic
			received = event
		}

		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		stream, _ := New(w, r)
		hub.Subscribe(context.Background(), stream, "test-topic")

		event := Event{Data: []byte("hook test")}
		hub.BroadcastTo(context.Background(), "test-topic", event)

		zhtest.AssertEqual(t, true, called)
		zhtest.AssertEqual(t, "test-topic", receivedTopic)
		zhtest.AssertEqual(t, string(event.Data), string(received.Data))
	})

	t.Run("custom broadcaster implements interface", func(t *testing.T) {
		// Ensure a custom implementation can satisfy the Broadcaster interface
		var _ Broadcaster = (*customBroadcaster)(nil)
	})
}

// deadlineWriter is a ResponseWriter that honors SetWriteDeadline. When block
// is set, Write waits for the deadline and then fails, simulating a client
// whose TCP send buffer is full.
type deadlineWriter struct {
	header   http.Header
	mu       sync.Mutex
	deadline time.Time
	block    bool
}

func newDeadlineWriter(block bool) *deadlineWriter {
	return &deadlineWriter{header: make(http.Header), block: block}
}

func (d *deadlineWriter) Header() http.Header { return d.header }

func (d *deadlineWriter) WriteHeader(int) {}

func (d *deadlineWriter) Flush() {}

func (d *deadlineWriter) SetWriteDeadline(t time.Time) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.deadline = t
	return nil
}

func (d *deadlineWriter) currentDeadline() time.Time {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.deadline
}

func (d *deadlineWriter) Write(p []byte) (int, error) {
	deadline := d.currentDeadline()
	if d.block && !deadline.IsZero() {
		if wait := time.Until(deadline); wait > 0 {
			time.Sleep(wait)
		}
		return 0, os.ErrDeadlineExceeded
	}
	return len(p), nil
}

func TestHub_BroadcastSlowClientDoesNotBlock(t *testing.T) {
	hub := NewHub()
	hub.WriteTimeout = 50 * time.Millisecond

	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	slow := newDeadlineWriter(true)
	stream, err := New(slow, r)
	zhtest.AssertNoError(t, err)
	hub.Register(context.Background(), stream)

	done := make(chan struct{})
	go func() {
		hub.Broadcast(context.Background(), Event{Data: []byte("hello")})
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Broadcast blocked on a slow client")
	}

	zhtest.AssertEqual(t, 0, hub.ConnectionCount())
	zhtest.AssertTrue(t, slow.currentDeadline().IsZero())
	stream.WaitDone()
}

func TestHub_CloseAbortsInFlightBroadcast(t *testing.T) {
	hub := NewHub()
	// A long timeout ensures only Close can end the blocked write.
	hub.WriteTimeout = time.Hour

	w := newBlockingSSEWriter()
	stream, err := New(w, httptest.NewRequest(http.MethodGet, "/sse", nil))
	zhtest.AssertNoError(t, err)
	hub.Register(context.Background(), stream)

	broadcastDone := make(chan struct{})
	go func() {
		hub.Broadcast(context.Background(), Event{Data: []byte("blocked")})
		close(broadcastDone)
	}()

	select {
	case <-w.started:
	case <-time.After(2 * time.Second):
		t.Fatal("Broadcast did not reach Write")
	}

	closeDone := make(chan struct{})
	go func() {
		_ = stream.Close()
		close(closeDone)
	}()

	select {
	case <-closeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Close blocked behind an in-flight broadcast")
	}

	select {
	case <-broadcastDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Broadcast still in flight after Close returned")
	}

	hub.Unregister(context.Background(), stream)
	stream.WaitDone()
}

func TestHub_BroadcastOneSlowClientDoesNotDelayOthers(t *testing.T) {
	hub := NewHub()
	hub.WriteTimeout = 500 * time.Millisecond
	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	slow, err := New(newDeadlineWriter(true), r)
	zhtest.AssertNoError(t, err)
	hub.Register(context.Background(), slow)

	fast := &signalRecorder{wrote: make(chan struct{})}
	fastStream, err := New(fast, r)
	zhtest.AssertNoError(t, err)
	defer func() { _ = fastStream.Close() }()
	hub.Register(context.Background(), fastStream)

	done := make(chan struct{})
	go func() {
		hub.Broadcast(context.Background(), Event{Data: []byte("hello")})
		close(done)
	}()

	select {
	case <-fast.wrote:
	case <-done:
		t.Fatal("Broadcast finished before the fast client received the event")
	case <-time.After(300 * time.Millisecond):
		t.Fatal("fast client was delayed behind a slow client")
	}

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Broadcast did not finish after WriteTimeout")
	}

	zhtest.AssertEqual(t, 1, hub.ConnectionCount())
	slow.WaitDone()
}

func TestHub_BroadcastToOneSlowClientDoesNotDelayOthers(t *testing.T) {
	hub := NewHub()
	hub.WriteTimeout = 500 * time.Millisecond

	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	slow, err := New(newDeadlineWriter(true), r)
	zhtest.AssertNoError(t, err)
	hub.Subscribe(context.Background(), slow, "topic")

	fast := &signalRecorder{wrote: make(chan struct{})}
	fastStream, err := New(fast, r)
	zhtest.AssertNoError(t, err)
	defer func() { _ = fastStream.Close() }()
	hub.Subscribe(context.Background(), fastStream, "topic")

	done := make(chan struct{})
	go func() {
		hub.BroadcastTo(context.Background(), "topic", Event{Data: []byte("hello")})
		close(done)
	}()

	select {
	case <-fast.wrote:
	case <-done:
		t.Fatal("BroadcastTo finished before the fast client received the event")
	case <-time.After(300 * time.Millisecond):
		t.Fatal("fast client was delayed behind a slow client")
	}

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("BroadcastTo did not finish after WriteTimeout")
	}

	zhtest.AssertEqual(t, 1, hub.TopicCount("topic"))
	slow.WaitDone()
}

// recordingConnection is a Connection implementation used to verify that the
// hub works with values returned by a Provider, not only with *SSE.
type recordingConnection struct {
	mu     sync.Mutex
	events []Event
	closed chan struct{}
	once   sync.Once
}

func newRecordingConnection() *recordingConnection {
	return &recordingConnection{closed: make(chan struct{})}
}

func (c *recordingConnection) Send(event Event) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-c.closed:
		return fmt.Errorf("sse: connection closed")
	default:
	}
	c.events = append(c.events, event)
	return nil
}

func (c *recordingConnection) SendComment(string) error { return nil }

func (c *recordingConnection) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

func (c *recordingConnection) SetRetry(time.Duration) error { return nil }

func (c *recordingConnection) Done() <-chan struct{} { return c.closed }

func (c *recordingConnection) received() []Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Event(nil), c.events...)
}

func TestHub_AcceptsConnectionInterface(t *testing.T) {
	hub := NewHub()
	conn := newRecordingConnection()

	hub.Register(context.Background(), conn)
	hub.Subscribe(context.Background(), conn, "topic")
	zhtest.AssertEqual(t, 1, hub.ConnectionCount())
	zhtest.AssertEqual(t, 1, hub.TopicCount("topic"))

	hub.Broadcast(context.Background(), Event{Data: []byte("all")})
	hub.BroadcastTo(context.Background(), "topic", Event{Data: []byte("topic")})

	events := conn.received()
	zhtest.AssertEqual(t, 2, len(events))
	zhtest.AssertEqual(t, "all", string(events[0].Data))
	zhtest.AssertEqual(t, "topic", string(events[1].Data))

	hub.Unregister(context.Background(), conn)
	zhtest.AssertEqual(t, 0, hub.ConnectionCount())
	zhtest.AssertEqual(t, 0, hub.TopicCount("topic"))
}

// broadcastBarrier coordinates connections that block in Send until every
// connection has started writing.
type broadcastBarrier struct {
	started chan struct{}
	release chan struct{}
}

type barrierConnection struct {
	barrier *broadcastBarrier
	closed  chan struct{}
	once    sync.Once
}

func (c *barrierConnection) Send(Event) error {
	c.barrier.started <- struct{}{}
	<-c.barrier.release
	return fmt.Errorf("sse: simulated write failure")
}

func (c *barrierConnection) SendComment(string) error { return nil }

func (c *barrierConnection) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

func (c *barrierConnection) SetRetry(time.Duration) error { return nil }

func (c *barrierConnection) Done() <-chan struct{} { return c.closed }

func TestHub_BroadcastStartsAllWritesConcurrently(t *testing.T) {
	const clients = 128
	barrier := &broadcastBarrier{
		started: make(chan struct{}, clients),
		release: make(chan struct{}),
	}

	hub := NewHub()
	conns := make([]*barrierConnection, 0, clients)
	for range clients {
		conn := &barrierConnection{barrier: barrier, closed: make(chan struct{})}
		conns = append(conns, conn)
		hub.Register(context.Background(), conn)
	}

	done := make(chan struct{})
	go func() {
		hub.Broadcast(context.Background(), Event{Data: []byte("hello")})
		close(done)
	}()

	// Every connection must start writing before any of them is allowed to
	// finish. A bounded worker pool would start only 64 and stall here.
	for range clients {
		select {
		case <-barrier.started:
		case <-time.After(2 * time.Second):
			t.Fatalf("only %d of %d connections started writing", len(barrier.started), clients)
		}
	}
	close(barrier.release)

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Broadcast did not finish after all writes failed")
	}

	zhtest.AssertEqual(t, 0, hub.ConnectionCount())
	for _, conn := range conns {
		select {
		case <-conn.closed:
		default:
			t.Fatal("failed connection was not closed")
		}
	}
}

// signalRecorder records writes and signals when the first one happens.
type signalRecorder struct {
	httptest.ResponseRecorder
	once  sync.Once
	wrote chan struct{}
}

func (w *signalRecorder) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.wrote) })
	return w.ResponseRecorder.Write(p)
}

func (w *signalRecorder) WriteString(s string) (int, error) {
	w.once.Do(func() { close(w.wrote) })
	return w.ResponseRecorder.WriteString(s)
}

func TestHub_BroadcastSetsBoundedWriteDeadline(t *testing.T) {
	hub := NewHub()
	hub.WriteTimeout = time.Second

	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	w := newDeadlineWriter(false)
	stream, err := New(w, r)
	zhtest.AssertNoError(t, err)
	hub.Register(context.Background(), stream)

	hub.Broadcast(context.Background(), Event{Data: []byte("hello")})

	zhtest.AssertEqual(t, 1, hub.ConnectionCount())
	// The broadcast leaves a bounded deadline in place so a later write does
	// not clear http.Server.WriteTimeout.
	deadline := w.currentDeadline()
	zhtest.AssertFalse(t, deadline.IsZero())
	zhtest.AssertTrue(t, deadline.Before(time.Now().Add(2*time.Second)))

	// Close restores the zero deadline for net/http's final flush.
	zhtest.AssertNoError(t, stream.Close())
	zhtest.AssertTrue(t, w.currentDeadline().IsZero())
}

func TestHub_OnUnregister(t *testing.T) {
	hub := NewHub()

	var got []Connection
	hub.OnUnregister = func(conn Connection) {
		// The hook runs outside the hub lock, so hub methods must not deadlock.
		zhtest.AssertEqual(t, 0, hub.ConnectionCount())
		got = append(got, conn)
	}

	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	stream, err := New(httptest.NewRecorder(), r)
	zhtest.AssertNoError(t, err)

	hub.Register(context.Background(), stream)
	hub.Unregister(context.Background(), stream)

	zhtest.AssertEqual(t, 1, len(got))
	if got[0] != stream {
		t.Fatal("OnUnregister received a different connection")
	}
}

func TestHub_OnUnregister_FailedBroadcast(t *testing.T) {
	hub := NewHub()
	hub.WriteTimeout = 50 * time.Millisecond

	var got []Connection
	hub.OnUnregister = func(conn Connection) {
		got = append(got, conn)
	}

	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	slow := newDeadlineWriter(true)
	stream, err := New(slow, r)
	zhtest.AssertNoError(t, err)

	hub.Register(context.Background(), stream)
	hub.Broadcast(context.Background(), Event{Data: []byte("hello")})

	zhtest.AssertEqual(t, 0, hub.ConnectionCount())
	zhtest.AssertEqual(t, 1, len(got))
	if got[0] != stream {
		t.Fatal("OnUnregister received a different connection")
	}
	stream.WaitDone()
}

// Test for race condition in Broadcast where connections are closed during broadcast
func TestHub_BroadcastRaceCondition(t *testing.T) {
	t.Run("broadcast with concurrent close", func(t *testing.T) {
		hub := NewHub()

		// Create multiple connections
		var streams []*SSE
		for range 10 {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/sse", nil)
			stream, err := New(w, r)
			zhtest.AssertNoError(t, err)
			streams = append(streams, stream)
			hub.Register(context.Background(), stream)
		}

		zhtest.AssertEqual(t, 10, hub.ConnectionCount())

		// Run multiple iterations to increase chance of race detection
		for range 100 {
			var wg sync.WaitGroup
			wg.Add(2)

			// Broadcast from one goroutine
			go func() {
				defer wg.Done()
				hub.Broadcast(context.Background(), Event{Data: []byte("test")})
			}()

			// Close connections from another goroutine
			go func() {
				defer wg.Done()
				for i := range 10 {
					if i%2 == 0 {
						_ = streams[i].Close()
					}
				}
			}()

			wg.Wait()
		}

		// Clean up remaining connections
		for _, stream := range streams {
			_ = stream.Close()
		}
	})

	t.Run("broadcastTo with concurrent close", func(t *testing.T) {
		hub := NewHub()

		// Create multiple connections subscribed to a topic
		var streams []*SSE
		for range 10 {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/sse", nil)
			stream, err := New(w, r)
			zhtest.AssertNoError(t, err)
			streams = append(streams, stream)
			hub.Subscribe(context.Background(), stream, "test-topic")
		}

		zhtest.AssertEqual(t, 10, hub.TopicCount("test-topic"))

		// Run multiple iterations to increase chance of race detection
		for range 100 {
			var wg sync.WaitGroup
			wg.Add(2)

			// BroadcastTo from one goroutine
			go func() {
				defer wg.Done()
				hub.BroadcastTo(context.Background(), "test-topic", Event{Data: []byte("test")})
			}()

			// Close connections from another goroutine
			go func() {
				defer wg.Done()
				for i := range 10 {
					if i%2 == 0 {
						_ = streams[i].Close()
					}
				}
			}()

			wg.Wait()
		}

		// Clean up remaining connections
		for _, stream := range streams {
			_ = stream.Close()
		}
	})

	// Stress test with many concurrent operations
	t.Run("concurrent broadcast stress test", func(t *testing.T) {
		hub := NewHub()
		var streams []*SSE

		// Create many connections
		for range 50 {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/sse", nil)
			stream, err := New(w, r)
			zhtest.AssertNoError(t, err)
			streams = append(streams, stream)
			hub.Register(context.Background(), stream)
		}

		var wg sync.WaitGroup
		numWorkers := 10
		iterations := 100

		// Multiple broadcasters
		for i := range numWorkers {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for j := range iterations {
					hub.Broadcast(context.Background(), Event{Data: []byte("test"), ID: fmt.Sprintf("worker-%d-iter-%d", id, j)})
				}
			}(i)
		}

		// Multiple closers
		for i := range numWorkers {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for j := range iterations {
					idx := (id*iterations + j) % len(streams)
					_ = streams[idx].Close()
					// Re-register sometimes to keep the pool active
					if j%3 == 0 {
						hub.Register(context.Background(), streams[idx])
					}
				}
			}(i)
		}

		// Multiple registrars
		for i := 0; i < numWorkers/2; i++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for j := range iterations {
					idx := (id*iterations + j) % len(streams)
					hub.Register(context.Background(), streams[idx])
				}
			}(i)
		}

		wg.Wait()

		// Clean up
		for _, stream := range streams {
			_ = stream.Close()
		}
	})
}

// customBroadcaster is a minimal implementation of the Broadcaster interface for testing.
type customBroadcaster struct{}

func (c *customBroadcaster) Register(_ context.Context, conn Connection)                  {}
func (c *customBroadcaster) Unregister(_ context.Context, conn Connection)                {}
func (c *customBroadcaster) Subscribe(_ context.Context, conn Connection, topic string)   {}
func (c *customBroadcaster) Unsubscribe(_ context.Context, conn Connection, topic string) {}
func (c *customBroadcaster) Broadcast(_ context.Context, event Event)                     {}
func (c *customBroadcaster) BroadcastTo(_ context.Context, topic string, event Event)     {}
func (c *customBroadcaster) ConnectionCount() int                                         { return 0 }

func (c *customBroadcaster) TopicCount(topic string) int { return 0 }

func TestSSE_DoneClosesOnClose(t *testing.T) {
	t.Run("direct close", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)

		select {
		case <-stream.Done():
			t.Fatal("Done closed before Close")
		default:
		}

		zhtest.AssertNoError(t, stream.Close())
		select {
		case <-stream.Done():
		case <-time.After(time.Second):
			t.Fatal("Done not closed after Close")
		}
	})

	t.Run("hub closes failed connection", func(t *testing.T) {
		header := make(http.Header)
		f := &flusherWriter{ResponseWriter: &errorWriter{header: header}, header: header}
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		stream, err := New(f, r)
		zhtest.AssertNoError(t, err)

		hub := NewHub()
		hub.Register(context.Background(), stream)
		hub.Broadcast(context.Background(), Event{Data: []byte("fails")})

		select {
		case <-stream.Done():
		case <-time.After(time.Second):
			t.Fatal("hub-initiated close did not close Done")
		}
		zhtest.AssertEqual(t, 0, hub.ConnectionCount())
	})
}

func TestHub_ZeroValue(t *testing.T) {
	var hub Hub
	conn := newRecordingConnection()

	hub.Register(context.Background(), conn)
	hub.Subscribe(context.Background(), conn, "topic")
	zhtest.AssertEqual(t, 1, hub.ConnectionCount())
	zhtest.AssertEqual(t, 1, hub.TopicCount("topic"))

	hub.Broadcast(context.Background(), Event{Data: []byte("all")})
	hub.BroadcastTo(context.Background(), "topic", Event{Data: []byte("topic")})

	events := conn.received()
	zhtest.AssertEqual(t, 2, len(events))
	zhtest.AssertEqual(t, "all", string(events[0].Data))
	zhtest.AssertEqual(t, "topic", string(events[1].Data))

	hub.Unregister(context.Background(), conn)
	zhtest.AssertEqual(t, 0, hub.ConnectionCount())
	zhtest.AssertEqual(t, 0, hub.TopicCount("topic"))
}

func TestHub_BroadcastClonesEventData(t *testing.T) {
	hub := NewHub()
	conn := newRecordingConnection()
	hub.Register(context.Background(), conn)

	data := []byte("original")
	hub.Broadcast(context.Background(), Event{Data: data})
	data[0] = 'X'

	events := conn.received()
	zhtest.AssertEqual(t, 1, len(events))
	zhtest.AssertEqual(t, "original", string(events[0].Data))
}

// TestHub_InvalidEventDoesNotCloseSubscribers verifies that an event the SSE
// wire format cannot represent fails on its own. The hub must discard it
// instead of treating every subscriber's formatting error as a failed write
// and closing all of them.
func TestHub_InvalidEventDoesNotCloseSubscribers(t *testing.T) {
	invalid := map[string]Event{
		"CR in name": {Name: "bad\rname", Data: []byte("x")},
		"LF in name": {Name: "bad\nname", Data: []byte("x")},
		"CRLF in ID": {ID: "bad\r\nid", Data: []byte("x")},
		"NUL in ID":  {ID: "bad\x00id", Data: []byte("x")},
	}

	for _, toTopic := range []bool{false, true} {
		deliver := func(hub *Hub, event Event) {
			if toTopic {
				hub.BroadcastTo(context.Background(), "topic", event)
				return
			}
			hub.Broadcast(context.Background(), event)
		}
		count := func(hub *Hub) int {
			if toTopic {
				return hub.TopicCount("topic")
			}
			return hub.ConnectionCount()
		}
		name := "Broadcast"
		if toTopic {
			name = "BroadcastTo"
		}

		for eventName, event := range invalid {
			t.Run(name+"/"+eventName, func(t *testing.T) {
				hub := NewHub()
				var streams []*SSE
				var recorders []*httptest.ResponseRecorder
				for range 3 {
					w := httptest.NewRecorder()
					stream, err := New(w, httptest.NewRequest(http.MethodGet, "/sse", nil))
					zhtest.AssertNoError(t, err)
					t.Cleanup(func() {
						_ = stream.Close()
						hub.Unregister(context.Background(), stream)
					})
					if toTopic {
						hub.Subscribe(context.Background(), stream, "topic")
					} else {
						hub.Register(context.Background(), stream)
					}
					streams = append(streams, stream)
					recorders = append(recorders, w)
				}

				deliver(hub, event)

				zhtest.AssertEqual(t, 3, count(hub))
				for _, stream := range streams {
					select {
					case <-stream.Done():
						t.Fatal("malformed event closed a subscriber")
					default:
					}
				}
				for _, w := range recorders {
					zhtest.AssertEqual(t, "", w.Body.String())
				}

				// The connection stays usable for well-formed events.
				deliver(hub, Event{Data: []byte("ok")})
				zhtest.AssertEqual(t, 3, count(hub))
				for _, w := range recorders {
					zhtest.AssertWith(t, w).BodyContains("data: ok")
				}
			})
		}
	}
}

// timeoutRecordingConnection records which send path the hub uses.
type timeoutRecordingConnection struct {
	mu           sync.Mutex
	sends        int
	timeoutSends int
	closed       chan struct{}
	once         sync.Once
}

func newTimeoutRecordingConnection() *timeoutRecordingConnection {
	return &timeoutRecordingConnection{closed: make(chan struct{})}
}

func (c *timeoutRecordingConnection) Send(Event) error {
	c.mu.Lock()
	c.sends++
	c.mu.Unlock()
	return nil
}

func (c *timeoutRecordingConnection) sendWithWriteTimeout(Event, time.Duration) error { //nolint:unparam // interface method
	c.mu.Lock()
	c.timeoutSends++
	c.mu.Unlock()
	return nil
}

func (c *timeoutRecordingConnection) SendComment(string) error { return nil }

func (c *timeoutRecordingConnection) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

func (c *timeoutRecordingConnection) SetRetry(time.Duration) error { return nil }

func (c *timeoutRecordingConnection) Done() <-chan struct{} { return c.closed }

func TestHub_ReplayUsesWriteTimeout(t *testing.T) {
	replayer := NewMemoryReplayer(10, 0)
	replayer.Store(Event{Data: []byte("one")})
	replayer.Store(Event{Data: []byte("two")})

	hub := NewHub()
	conn := newTimeoutRecordingConnection()
	zhtest.AssertNoError(t, hub.RegisterWithReplay(context.Background(), conn, replayer, "0"))

	conn.mu.Lock()
	defer conn.mu.Unlock()
	zhtest.AssertEqual(t, 2, conn.timeoutSends)
	zhtest.AssertEqual(t, 0, conn.sends)
}

// heldOpenReplayer holds a replay open so broadcasts arrive while the
// connection is still held.
type heldOpenReplayer struct {
	started chan struct{}
	release chan struct{}
}

func (r *heldOpenReplayer) Store(event Event) Event { return event }

func (r *heldOpenReplayer) Replay(string, func(Event) error) (int, error) {
	close(r.started)
	<-r.release
	return 0, nil
}

func (r *heldOpenReplayer) ValidateReplayID(string) error { return nil }

// heldTestConnection records whether the hub closed it.
type heldTestConnection struct {
	closed chan struct{}
	once   sync.Once
}

func newHeldTestConnection() *heldTestConnection {
	return &heldTestConnection{closed: make(chan struct{})}
}

func (c *heldTestConnection) Send(Event) error             { return nil }
func (c *heldTestConnection) SendComment(string) error     { return nil }
func (c *heldTestConnection) SetRetry(time.Duration) error { return nil }
func (c *heldTestConnection) Done() <-chan struct{}        { return c.closed }

func (c *heldTestConnection) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

func waitForHubCount(t *testing.T, hub *Hub, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if hub.ConnectionCount() == want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("connection count did not reach %d", want)
}

func TestHub_HeldBufferIsBounded(t *testing.T) {
	t.Run("event count", func(t *testing.T) {
		hub := NewHub()
		hub.MaxHeldEvents = 2
		hub.MaxHeldBytes = -1
		conn := newHeldTestConnection()
		replayer := &heldOpenReplayer{started: make(chan struct{}), release: make(chan struct{})}

		done := make(chan error, 1)
		go func() {
			done <- hub.RegisterWithReplay(context.Background(), conn, replayer, "1")
		}()
		<-replayer.started

		for range 3 {
			hub.Broadcast(context.Background(), Event{Data: []byte("event")})
		}
		waitForHubCount(t, hub, 0)

		select {
		case <-conn.closed:
		case <-time.After(2 * time.Second):
			t.Fatal("overflowing connection was not closed")
		}

		close(replayer.release)
		select {
		case err := <-done:
			zhtest.AssertNoError(t, err)
		case <-time.After(2 * time.Second):
			t.Fatal("registration did not finish")
		}
	})

	t.Run("byte size", func(t *testing.T) {
		hub := NewHub()
		hub.MaxHeldEvents = -1
		hub.MaxHeldBytes = 8
		conn := newHeldTestConnection()
		replayer := &heldOpenReplayer{started: make(chan struct{}), release: make(chan struct{})}

		done := make(chan error, 1)
		go func() {
			done <- hub.RegisterWithReplay(context.Background(), conn, replayer, "1")
		}()
		<-replayer.started

		hub.Broadcast(context.Background(), Event{Data: []byte("0123456789")})
		waitForHubCount(t, hub, 0)

		select {
		case <-conn.closed:
		case <-time.After(2 * time.Second):
			t.Fatal("oversized held event did not close the connection")
		}

		close(replayer.release)
		select {
		case err := <-done:
			zhtest.AssertNoError(t, err)
		case <-time.After(2 * time.Second):
			t.Fatal("registration did not finish")
		}
	})
}
