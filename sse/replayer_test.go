package sse

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestMemoryReplayer(t *testing.T) {
	t.Run("stores and replays events", func(t *testing.T) {
		replay := NewMemoryReplayer(100, 0)

		// Store some events
		replay.Store(Event{Name: "test1", Data: []byte("data1")})
		replay.Store(Event{Name: "test2", Data: []byte("data2")})
		replay.Store(Event{Name: "test3", Data: []byte("data3")})

		// Replay from event 1
		var replayed []Event
		count, err := replay.Replay("1", func(e Event) error {
			replayed = append(replayed, e)
			return nil
		})
		zhtest.AssertNoError(t, err)
		zhtest.AssertEqual(t, 2, count)
		zhtest.AssertEqual(t, 2, len(replayed))
	})

	t.Run("respects max events limit", func(t *testing.T) {
		replay := NewMemoryReplayer(2, 0)

		replay.Store(Event{Data: []byte("data1")})
		replay.Store(Event{Data: []byte("data2")})
		replay.Store(Event{Data: []byte("data3")}) // Should evict data1

		count, _ := replay.Replay("", func(e Event) error {
			return nil
		})
		zhtest.AssertEqual(t, 2, count)
	})

	t.Run("respects TTL", func(t *testing.T) {
		replay := NewMemoryReplayer(100, 50*time.Millisecond)

		replay.Store(Event{Data: []byte("old")})
		time.Sleep(100 * time.Millisecond)
		replay.Store(Event{Data: []byte("new")})

		count, _ := replay.Replay("", func(e Event) error {
			return nil
		})
		zhtest.AssertEqual(t, 1, count)
	})

	t.Run("enforces TTL on replay without a later store", func(t *testing.T) {
		replay := NewMemoryReplayer(100, 50*time.Millisecond)

		replay.Store(Event{Data: []byte("expired")})
		time.Sleep(100 * time.Millisecond)

		// No Store call after the event expired: Replay itself must enforce
		// the TTL instead of returning the stale event.
		count, err := replay.Replay("", func(Event) error {
			t.Fatal("expired event was replayed")
			return nil
		})
		zhtest.AssertNoError(t, err)
		zhtest.AssertEqual(t, 0, count)
	})

	t.Run("auto-assigns IDs", func(t *testing.T) {
		replay := NewMemoryReplayer(100, 0)

		event := Event{Data: []byte("test")}
		returnedEvent := replay.Store(event)

		// Check that returned event has ID assigned
		zhtest.AssertNotEmpty(t, returnedEvent.ID)

		// Check that ID is accessible immediately without replay
		zhtest.AssertEqual(t, "1", returnedEvent.ID)

		// Also verify it's stored correctly
		var replayed Event
		_, _ = replay.Replay("", func(e Event) error {
			replayed = e
			return nil
		})
		zhtest.AssertNotEmpty(t, replayed.ID)
		zhtest.AssertEqual(t, returnedEvent.ID, replayed.ID)
	})
}

func TestWithReplay(t *testing.T) {
	t.Run("creates stream without replay when no header", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		replay := NewMemoryReplayer(100, 0)

		stream, err := WithReplay(w, r, replay)
		zhtest.AssertNoError(t, err)
		defer func() { _ = stream.Close() }()

		// Should not replay anything
	})

	t.Run("replays events when Last-Event-ID present", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		r.Header.Set(httpx.HeaderLastEventId, "0")
		replay := NewMemoryReplayer(100, 0)

		replay.Store(Event{Data: []byte("event1")})
		replay.Store(Event{Data: []byte("event2")})

		stream, err := WithReplay(w, r, replay)
		zhtest.AssertNoError(t, err)
		defer func() { _ = stream.Close() }()

		zhtest.AssertWith(t, w).
			BodyContains("event1").
			BodyContains("event2")
	})

	t.Run("returns error for invalid Last-Event-ID", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		r.Header.Set(httpx.HeaderLastEventId, "not-a-number")
		replay := NewMemoryReplayer(100, 0)

		_, err := WithReplay(w, r, replay)
		zhtest.AssertError(t, err)
	})

	t.Run("returns error when Last-Event-ID present but replayer is nil", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		r.Header.Set(httpx.HeaderLastEventId, "1")

		_, err := WithReplay(w, r, nil)
		zhtest.AssertError(t, err)
		zhtest.AssertTrue(t, strings.Contains(err.Error(), "no replayer configured"))
	})
}

// commitWriter records whether an SSE response committed any bytes.
type commitWriter struct {
	header    http.Header
	committed bool
	body      strings.Builder
}

func (w *commitWriter) Header() http.Header { return w.header }

func (w *commitWriter) WriteHeader(int) { w.committed = true }

func (w *commitWriter) Write(p []byte) (int, error) {
	w.committed = true
	return w.body.Write(p)
}

func (w *commitWriter) Flush() {}

func TestWithReplay_PreflightBeforeCommit(t *testing.T) {
	t.Run("invalid Last-Event-ID does not commit", func(t *testing.T) {
		w := &commitWriter{header: make(http.Header)}
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		r.Header.Set(httpx.HeaderLastEventId, "not-a-number")
		replay := NewMemoryReplayer(100, 0)

		_, err := WithReplay(w, r, replay)
		zhtest.AssertError(t, err)
		zhtest.AssertFalse(t, w.committed)
		zhtest.AssertEqual(t, "", w.body.String())
	})

	t.Run("missing replayer does not commit", func(t *testing.T) {
		w := &commitWriter{header: make(http.Header)}
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		r.Header.Set(httpx.HeaderLastEventId, "1")

		_, err := WithReplay(w, r, nil)
		zhtest.AssertError(t, err)
		zhtest.AssertFalse(t, w.committed)
		zhtest.AssertEqual(t, "", w.body.String())
	})

	t.Run("valid replay commits and writes events", func(t *testing.T) {
		w := &commitWriter{header: make(http.Header)}
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		r.Header.Set(httpx.HeaderLastEventId, "0")
		replay := NewMemoryReplayer(100, 0)
		replay.Store(Event{Data: []byte("event1")})

		stream, err := WithReplay(w, r, replay)
		zhtest.AssertNoError(t, err)
		defer func() { _ = stream.Close() }()
		zhtest.AssertTrue(t, w.committed)
		zhtest.AssertTrue(t, strings.Contains(w.body.String(), "event1"))
	})
}

func TestWithReplay_WithHubRegistersBeforeReplay(t *testing.T) {
	hub := NewHub()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	r.Header.Set(httpx.HeaderLastEventId, "0")
	replay := NewMemoryReplayer(100, 0)
	replay.Store(Event{Data: []byte("event1")})

	stream, err := WithReplay(w, r, replay, WithHub(hub))
	zhtest.AssertNoError(t, err)
	defer func() { _ = stream.Close() }()
	defer hub.Unregister(context.Background(), stream)

	zhtest.AssertEqual(t, 1, hub.ConnectionCount())
	zhtest.AssertWith(t, w).BodyContains("event1")
}

type registrarWrapper struct {
	hub *Hub
}

func (w registrarWrapper) RegisterWithReplay(ctx context.Context, conn Connection, replayer Replayer, afterID string, topics ...string) error {
	return w.hub.RegisterWithReplay(ctx, conn, replayer, afterID, topics...)
}

func TestWithReplay_CustomRegistrar(t *testing.T) {
	hub := NewHub()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	r.Header.Set(httpx.HeaderLastEventId, "0")
	replay := NewMemoryReplayer(100, 0)
	replay.Store(Event{Data: []byte("event1")})

	stream, err := WithReplay(w, r, replay, WithHub(registrarWrapper{hub: hub}))
	zhtest.AssertNoError(t, err)
	defer func() { _ = stream.Close() }()
	defer hub.Unregister(context.Background(), stream)

	zhtest.AssertEqual(t, 1, hub.ConnectionCount())
	zhtest.AssertWith(t, w).BodyContains("event1")
}

// topicRecordingRegistrar records the topics WithReplay passes to the
// registrar and delegates registration to a hub.
type topicRecordingRegistrar struct {
	hub    *Hub
	topics []string
}

func (r *topicRecordingRegistrar) RegisterWithReplay(ctx context.Context, conn Connection, replayer Replayer, afterID string, topics ...string) error {
	r.topics = append([]string(nil), topics...)
	return r.hub.RegisterWithReplay(ctx, conn, replayer, afterID)
}

func TestWithReplay_CustomRegistrarReceivesTopics(t *testing.T) {
	hub := NewHub()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	r.Header.Set(httpx.HeaderLastEventId, "0")

	replay := NewMemoryReplayer(100, 0)
	replay.StoreTopic("tenant-a", Event{Data: []byte("tenant-a-secret")})
	replay.StoreTopic("tenant-b", Event{Data: []byte("tenant-b-secret")})

	registrar := &topicRecordingRegistrar{hub: hub}
	stream, err := WithReplay(w, r, replay, WithHub(registrar), WithTopics("tenant-a", "tenant-b"))
	zhtest.AssertNoError(t, err)
	defer func() { _ = stream.Close() }()
	defer hub.Unregister(context.Background(), stream)

	zhtest.AssertEqual(t, 1, hub.ConnectionCount())
	zhtest.AssertEqual(t, 2, len(registrar.topics))
	zhtest.AssertEqual(t, "tenant-a", registrar.topics[0])
	zhtest.AssertEqual(t, "tenant-b", registrar.topics[1])

	body := w.Body.String()
	zhtest.AssertTrue(t, strings.Contains(body, "tenant-a-secret"))
	zhtest.AssertTrue(t, strings.Contains(body, "tenant-b-secret"))
}

func TestWithReplay_TypedNilHubDoesNotRegister(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	replay := NewMemoryReplayer(100, 0)

	var hub *Hub
	stream, err := WithReplay(w, r, replay, WithHub(hub))
	zhtest.AssertNoError(t, err)
	_ = stream.Close()
}

type broadcastDuringReplay struct {
	*MemoryReplayer
	hub       *Hub
	broadcast []Event
}

func (r *broadcastDuringReplay) Replay(afterID string, send func(Event) error) (int, error) {
	for _, event := range r.broadcast {
		r.hub.Broadcast(context.Background(), event)
	}
	return r.MemoryReplayer.Replay(afterID, send)
}

func TestHub_RegisterWithReplayBuffersAndDeduplicates(t *testing.T) {
	hub := NewHub()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	stream, err := New(w, r)
	zhtest.AssertNoError(t, err)
	defer hub.Unregister(context.Background(), stream)
	defer func() { _ = stream.Close() }()

	memory := NewMemoryReplayer(100, 0)
	replay := &broadcastDuringReplay{
		MemoryReplayer: memory,
		hub:            hub,
		broadcast: []Event{
			{ID: "1", Data: []byte("replayed")}, // duplicates the stored event
			{ID: "", Data: []byte("live")},      // arrives only through the broadcast
		},
	}
	memory.Store(Event{Data: []byte("replayed")})

	err = hub.RegisterWithReplay(context.Background(), stream, replay, "0")
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, 1, hub.ConnectionCount())

	body := w.Body.String()
	if got := strings.Count(body, "data: replayed"); got != 1 {
		t.Errorf("replayed event count = %d, want 1\nbody: %s", got, body)
	}
	if got := strings.Count(body, "data: live"); got != 1 {
		t.Errorf("live event count = %d, want 1\nbody: %s", got, body)
	}
}

func TestHub_RegisterWithReplayConcurrentBroadcasts(t *testing.T) {
	const events = 100

	hub := NewHub()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	stream, err := New(w, r)
	zhtest.AssertNoError(t, err)
	defer hub.Unregister(context.Background(), stream)
	defer func() { _ = stream.Close() }()

	memory := NewMemoryReplayer(1000, 0)

	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range events {
			event := memory.Store(Event{Data: []byte(fmt.Sprintf("event-%d", i))})
			hub.Broadcast(context.Background(), event)
		}
	})

	// Broadcasts race with registration, replay, and flush. Each stored event
	// must reach the client exactly once: replayed if stored before the replay
	// snapshot, or flushed from the held buffer otherwise.
	err = hub.RegisterWithReplay(context.Background(), stream, memory, "0")
	zhtest.AssertNoError(t, err)
	wg.Wait()

	body := w.Body.String()
	for i := range events {
		marker := fmt.Sprintf("data: event-%d\n", i)
		if got := strings.Count(body, marker); got != 1 {
			t.Errorf("event %d delivered %d times, want 1\nbody: %s", i, got, body)
		}
	}
}

// topicBroadcastDuringReplay broadcasts an event to a topic while its replay is
// in progress, before the retained events are sent.
type topicBroadcastDuringReplay struct {
	*MemoryReplayer
	hub    *Hub
	topic  string
	events []Event
}

func (r *topicBroadcastDuringReplay) ReplayTopics(topics []string, afterID string, send func(Event) error) (int, error) {
	for _, event := range r.events {
		r.hub.BroadcastTo(context.Background(), r.topic, event)
	}
	return r.MemoryReplayer.ReplayTopics(topics, afterID, send)
}

// TestWithReplay_TopicBroadcastDuringReplayIsBuffered pins the no-loss promise
// for topic broadcasts. WithTopics must subscribe the connection before replay
// starts, otherwise a BroadcastTo made during replay sees no subscriber and the
// event is silently lost.
func TestWithReplay_TopicBroadcastDuringReplayIsBuffered(t *testing.T) {
	hub := NewHub()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	r.Header.Set(httpx.HeaderLastEventId, "0")

	memory := NewMemoryReplayer(100, 0)
	memory.StoreTopic("tenant-a", Event{Data: []byte("retained")})
	replay := &topicBroadcastDuringReplay{
		MemoryReplayer: memory,
		hub:            hub,
		topic:          "tenant-a",
		events:         []Event{{ID: "live", Data: []byte("live")}},
	}

	stream, err := WithReplay(w, r, replay, WithHub(hub), WithTopics("tenant-a"))
	zhtest.AssertNoError(t, err)
	defer func() { _ = stream.Close() }()
	defer hub.Unregister(context.Background(), stream)

	zhtest.AssertEqual(t, 1, hub.TopicCount("tenant-a"))

	body := w.Body.String()
	if got := strings.Count(body, "data: retained"); got != 1 {
		t.Errorf("retained event count = %d, want 1\nbody: %s", got, body)
	}
	if got := strings.Count(body, "data: live"); got != 1 {
		t.Errorf("topic broadcast during replay count = %d, want 1\nbody: %s", got, body)
	}
	if !strings.Contains(body, "id: live") {
		t.Errorf("topic broadcast during replay was not flushed\nbody: %s", body)
	}
}

func TestHub_RegisterWithReplayEmptyIDRegisters(t *testing.T) {
	hub := NewHub()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	stream, err := New(w, r)
	zhtest.AssertNoError(t, err)
	defer hub.Unregister(context.Background(), stream)
	defer func() { _ = stream.Close() }()

	err = hub.RegisterWithReplay(context.Background(), stream, nil, "")
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, 1, hub.ConnectionCount())
}

func TestMemoryReplayer_ClonesEventData(t *testing.T) {
	replay := NewMemoryReplayer(100, 0)
	data := []byte("original")
	replay.Store(Event{Data: data})
	data[0] = 'X'

	var got Event
	_, err := replay.Replay("", func(e Event) error {
		got = e
		return nil
	})
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, "original", string(got.Data))
}

func TestMemoryReplayer_ReplayIsolatedFromCallbackMutation(t *testing.T) {
	replay := NewMemoryReplayer(100, 0)
	replay.Store(Event{Data: []byte("original")})

	_, err := replay.Replay("", func(e Event) error {
		e.Data[0] = 'X'
		return nil
	})
	zhtest.AssertNoError(t, err)

	var got Event
	_, err = replay.Replay("", func(e Event) error {
		got = e
		return nil
	})
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, "original", string(got.Data))
}

// blockingReplayer blocks inside Replay until released, so broadcasts made
// during the replay are held.
type blockingReplayer struct {
	started chan struct{}
	release chan struct{}
}

func (r *blockingReplayer) Store(event Event) Event { return event }

func (r *blockingReplayer) Replay(string, func(Event) error) (int, error) {
	close(r.started)
	<-r.release
	return 0, nil
}

func TestHub_BroadcastClonesHeldEventData(t *testing.T) {
	hub := NewHub()
	conn := newRecordingConnection()
	replayer := &blockingReplayer{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}

	done := make(chan error, 1)
	go func() {
		done <- hub.RegisterWithReplay(context.Background(), conn, replayer, "1")
	}()

	<-replayer.started
	data := []byte("original")
	hub.Broadcast(context.Background(), Event{Data: data})
	data[0] = 'X'
	close(replayer.release)
	zhtest.AssertNoError(t, <-done)

	events := conn.received()
	zhtest.AssertEqual(t, 1, len(events))
	zhtest.AssertEqual(t, "original", string(events[0].Data))
}

func TestHub_ZeroValueRegisterWithReplay(t *testing.T) {
	var hub Hub
	conn := newRecordingConnection()
	err := hub.RegisterWithReplay(context.Background(), conn, nil, "")
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, 1, hub.ConnectionCount())

	conn2 := newRecordingConnection()
	err = hub.RegisterWithReplay(context.Background(), conn2, NewMemoryReplayer(10, 0), "0")
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, 2, hub.ConnectionCount())
}

// unscopedReplayer implements only Replayer, hiding MemoryReplayer's
// topic-aware methods.
type unscopedReplayer struct {
	inner *MemoryReplayer
}

func (r unscopedReplayer) Store(event Event) Event { return r.inner.Store(event) }

func (r unscopedReplayer) Replay(afterID string, send func(Event) error) (int, error) {
	return r.inner.Replay(afterID, send)
}

// singleTopicReplayer is a Replayer scoped to one topic. It does not implement
// TopicsReplayer, so it exercises the TopicReplayer path.
type singleTopicReplayer struct {
	inner *MemoryReplayer
	topic string
}

func (r singleTopicReplayer) Store(event Event) Event {
	return r.inner.StoreTopic(r.topic, event)
}

func (r singleTopicReplayer) Replay(afterID string, send func(Event) error) (int, error) {
	return r.inner.ReplayTopics([]string{r.topic}, afterID, send)
}

func (r singleTopicReplayer) ReplayTopic() string { return r.topic }

func TestMemoryReplayer_StoreTopic(t *testing.T) {
	t.Run("filters replay by topic", func(t *testing.T) {
		replay := NewMemoryReplayer(100, 0)
		replay.Store(Event{Name: "global", Data: []byte("global")})
		replay.StoreTopic("tenant-a", Event{Name: "a", Data: []byte("a")})
		replay.StoreTopic("tenant-b", Event{Name: "b", Data: []byte("b")})

		var got []string
		count, err := replay.ReplayTopics([]string{"tenant-a"}, "", func(e Event) error {
			got = append(got, string(e.Data))
			return nil
		})
		zhtest.AssertNoError(t, err)
		zhtest.AssertEqual(t, 1, count)
		zhtest.AssertEqual(t, "a", strings.Join(got, ","))
	})

	t.Run("unscoped events replay only for the empty topic", func(t *testing.T) {
		replay := NewMemoryReplayer(100, 0)
		replay.Store(Event{Data: []byte("global")})
		replay.StoreTopic("tenant-a", Event{Data: []byte("a")})

		count, err := replay.ReplayTopics([]string{"tenant-a"}, "", func(Event) error {
			return nil
		})
		zhtest.AssertNoError(t, err)
		zhtest.AssertEqual(t, 1, count)

		count, err = replay.ReplayTopics([]string{""}, "", func(Event) error {
			return nil
		})
		zhtest.AssertNoError(t, err)
		zhtest.AssertEqual(t, 1, count)
	})

	t.Run("unscoped replay returns every topic", func(t *testing.T) {
		replay := NewMemoryReplayer(100, 0)
		replay.Store(Event{Data: []byte("global")})
		replay.StoreTopic("tenant-a", Event{Data: []byte("a")})
		replay.StoreTopic("tenant-b", Event{Data: []byte("b")})

		count, err := replay.Replay("", func(Event) error { return nil })
		zhtest.AssertNoError(t, err)
		zhtest.AssertEqual(t, 3, count)
	})

	t.Run("assigns IDs across topics", func(t *testing.T) {
		replay := NewMemoryReplayer(100, 0)
		first := replay.StoreTopic("tenant-a", Event{Data: []byte("a")})
		second := replay.StoreTopic("tenant-b", Event{Data: []byte("b")})
		zhtest.AssertEqual(t, "1", first.ID)
		zhtest.AssertEqual(t, "2", second.ID)
	})
}

func TestWithReplay_Topics(t *testing.T) {
	t.Run("replays only the declared topics", func(t *testing.T) {
		hub := NewHub()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		r.Header.Set(httpx.HeaderLastEventId, "0")

		replay := NewMemoryReplayer(100, 0)
		replay.StoreTopic("tenant-a", Event{Name: "a", Data: []byte("tenant-a-secret")})
		replay.StoreTopic("tenant-b", Event{Name: "b", Data: []byte("tenant-b-secret")})
		replay.Store(Event{Name: "global", Data: []byte("global-event")})

		stream, err := WithReplay(w, r, replay, WithHub(hub), WithTopics("tenant-a"))
		zhtest.AssertNoError(t, err)
		defer func() { _ = stream.Close() }()
		defer hub.Unregister(context.Background(), stream)

		body := w.Body.String()
		zhtest.AssertTrue(t, strings.Contains(body, "tenant-a-secret"))
		zhtest.AssertFalse(t, strings.Contains(body, "tenant-b-secret"))
		zhtest.AssertFalse(t, strings.Contains(body, "global-event"))
		zhtest.AssertEqual(t, 1, hub.ConnectionCount())
	})

	t.Run("replays multiple declared topics", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		r.Header.Set(httpx.HeaderLastEventId, "0")

		replay := NewMemoryReplayer(100, 0)
		replay.StoreTopic("tenant-a", Event{Data: []byte("a-event")})
		replay.StoreTopic("tenant-b", Event{Data: []byte("b-event")})
		replay.StoreTopic("tenant-c", Event{Data: []byte("c-secret")})

		stream, err := WithReplay(w, r, replay, WithTopics("tenant-a", "tenant-b"))
		zhtest.AssertNoError(t, err)
		defer func() { _ = stream.Close() }()

		body := w.Body.String()
		zhtest.AssertTrue(t, strings.Contains(body, "a-event"))
		zhtest.AssertTrue(t, strings.Contains(body, "b-event"))
		zhtest.AssertFalse(t, strings.Contains(body, "c-secret"))
	})

	t.Run("rejects a replayer that cannot filter by topic", func(t *testing.T) {
		w := &commitWriter{header: make(http.Header)}
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		r.Header.Set(httpx.HeaderLastEventId, "0")
		inner := NewMemoryReplayer(100, 0)
		inner.StoreTopic("tenant-a", Event{Data: []byte("tenant-a-secret")})

		_, err := WithReplay(w, r, unscopedReplayer{inner: inner}, WithTopics("tenant-a"))
		zhtest.AssertError(t, err)
		zhtest.AssertTrue(t, strings.Contains(err.Error(), "does not support topic-scoped replay"))
		zhtest.AssertFalse(t, w.committed)
	})

	t.Run("rejects a replayer that replays every topic", func(t *testing.T) {
		w := &commitWriter{header: make(http.Header)}
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		r.Header.Set(httpx.HeaderLastEventId, "0")
		inner := NewMemoryReplayer(100, 0)
		inner.Store(Event{Data: []byte("global")})

		_, err := WithReplay(w, r, singleTopicReplayer{inner: inner}, WithTopics("tenant-a"))
		zhtest.AssertError(t, err)
		zhtest.AssertTrue(t, strings.Contains(err.Error(), "replays every topic"))
		zhtest.AssertFalse(t, w.committed)
	})

	t.Run("rejects a replayer scoped to another topic", func(t *testing.T) {
		w := &commitWriter{header: make(http.Header)}
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		r.Header.Set(httpx.HeaderLastEventId, "0")
		inner := NewMemoryReplayer(100, 0)
		inner.StoreTopic("tenant-b", Event{Data: []byte("tenant-b-secret")})

		_, err := WithReplay(w, r, singleTopicReplayer{inner: inner, topic: "tenant-b"}, WithTopics("tenant-a"))
		zhtest.AssertError(t, err)
		zhtest.AssertTrue(t, strings.Contains(err.Error(), `scoped to topic "tenant-b"`))
		zhtest.AssertFalse(t, w.committed)
	})

	t.Run("accepts a replayer scoped to a requested topic", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		r.Header.Set(httpx.HeaderLastEventId, "0")
		inner := NewMemoryReplayer(100, 0)
		inner.StoreTopic("tenant-a", Event{Data: []byte("tenant-a-secret")})
		inner.StoreTopic("tenant-b", Event{Data: []byte("tenant-b-secret")})

		stream, err := WithReplay(w, r, singleTopicReplayer{inner: inner, topic: "tenant-a"}, WithTopics("tenant-a"))
		zhtest.AssertNoError(t, err)
		defer func() { _ = stream.Close() }()

		body := w.Body.String()
		zhtest.AssertTrue(t, strings.Contains(body, "tenant-a-secret"))
		zhtest.AssertFalse(t, strings.Contains(body, "tenant-b-secret"))
	})

	t.Run("does not require a topic-aware replayer without Last-Event-ID", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)

		stream, err := WithReplay(w, r, unscopedReplayer{inner: NewMemoryReplayer(100, 0)}, WithTopics("tenant-a"))
		zhtest.AssertNoError(t, err)
		_ = stream.Close()
	})
}

func TestHub_RegisterWithReplay_Topics(t *testing.T) {
	t.Run("replays only the requested topics", func(t *testing.T) {
		hub := NewHub()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		stream, err := New(w, r)
		zhtest.AssertNoError(t, err)
		defer hub.Unregister(context.Background(), stream)
		defer func() { _ = stream.Close() }()

		replay := NewMemoryReplayer(100, 0)
		replay.StoreTopic("tenant-a", Event{Data: []byte("tenant-a-secret")})
		replay.StoreTopic("tenant-b", Event{Data: []byte("tenant-b-secret")})

		err = hub.RegisterWithReplay(context.Background(), stream, replay, "0", "tenant-a")
		zhtest.AssertNoError(t, err)
		zhtest.AssertEqual(t, 1, hub.ConnectionCount())

		body := w.Body.String()
		zhtest.AssertTrue(t, strings.Contains(body, "tenant-a-secret"))
		zhtest.AssertFalse(t, strings.Contains(body, "tenant-b-secret"))
	})

	t.Run("fresh connection subscribes declared topics", func(t *testing.T) {
		hub := NewHub()
		conn := newRecordingConnection()
		t.Cleanup(func() { hub.Unregister(context.Background(), conn) })

		err := hub.RegisterWithReplay(context.Background(), conn, nil, "", "tenant-a")
		zhtest.AssertNoError(t, err)
		zhtest.AssertEqual(t, 1, hub.TopicCount("tenant-a"))

		hub.BroadcastTo(context.Background(), "tenant-a", Event{Data: []byte("tenant-a-live")})
		hub.BroadcastTo(context.Background(), "tenant-b", Event{Data: []byte("tenant-b-live")})

		events := conn.received()
		zhtest.AssertEqual(t, 1, len(events))
		zhtest.AssertEqual(t, "tenant-a-live", string(events[0].Data))
	})
}
