package sse

import (
	"context"
	"sync"
	"time"
)

// DefaultWriteTimeout is the default per-connection write deadline used by
// Hub.Broadcast and Hub.BroadcastTo. A client that cannot accept an event
// within this duration is treated as failed and unregistered.
const DefaultWriteTimeout = 10 * time.Second

// DefaultMaxHeldEvents is the default number of broadcasts buffered for one
// connection while it catches up during replay. A connection that falls
// further behind is unregistered and closed so it can reconnect instead of
// growing the buffer without bound.
const DefaultMaxHeldEvents = 256

// DefaultMaxHeldBytes is the default number of event bytes buffered for one
// connection during replay. It bounds the held buffer independently of the
// event count.
const DefaultMaxHeldBytes = 1 << 20

// Broadcaster is the interface for SSE broadcast hubs.
// The built-in Hub satisfies this interface, and users can provide
// their own implementations (e.g. backed by Redis) for cross-instance broadcast.
//
// Connections may be any implementation of Connection, including the value
// returned by a Provider. The concrete value must be comparable, because hubs
// use it as a map key; pointer implementations satisfy this naturally.
type Broadcaster interface {
	Register(ctx context.Context, conn Connection)
	Unregister(ctx context.Context, conn Connection)
	Subscribe(ctx context.Context, conn Connection, topic string)
	Unsubscribe(ctx context.Context, conn Connection, topic string)
	Broadcast(ctx context.Context, event Event)
	BroadcastTo(ctx context.Context, topic string, event Event)
	ConnectionCount() int
	TopicCount(topic string) int
}

// Ensure Hub implements Broadcaster
var _ Broadcaster = (*Hub)(nil)

// Hub manages multiple SSE connections for broadcasting.
type Hub struct {
	connections map[Connection]struct{}
	topics      map[string]map[Connection]struct{}
	held        map[Connection][]Event // connections catching up during replay
	mu          sync.RWMutex
	// OnBroadcast, if set, is called before each Broadcast delivers its event.
	// Set it before using the hub and do not change it concurrently.
	OnBroadcast func(event Event)
	// OnBroadcastTo, if set, is called before each BroadcastTo delivers its
	// event. Set it before using the hub and do not change it concurrently.
	OnBroadcastTo func(topic string, event Event)
	// OnUnregister, if set, is called after a connection is removed from the
	// hub. It runs for explicit Unregister calls and for connections removed
	// after a failed broadcast. Set it before registering connections.
	OnUnregister func(conn Connection)

	// WriteTimeout bounds each per-connection write during Broadcast and
	// BroadcastTo. The built-in SSE implements it with a write deadline, so a
	// slow client can delay a broadcast by at most this duration rather than
	// indefinitely. Connections from a custom Provider must bound their own
	// Send. Zero disables the deadline; NewHub sets DefaultWriteTimeout.
	WriteTimeout time.Duration

	// MaxHeldEvents bounds the broadcasts buffered for one connection while
	// it catches up during replay. A connection that exceeds the limit is
	// unregistered and closed so it can reconnect. Zero uses
	// DefaultMaxHeldEvents; a negative value disables the limit.
	MaxHeldEvents int

	// MaxHeldBytes bounds the buffered event bytes for one connection during
	// replay. Zero uses DefaultMaxHeldBytes; a negative value disables the
	// limit.
	MaxHeldBytes int
}

// NewHub creates a new SSE broadcast hub.
func NewHub() *Hub {
	return &Hub{
		connections:   make(map[Connection]struct{}),
		topics:        make(map[string]map[Connection]struct{}),
		held:          make(map[Connection][]Event),
		WriteTimeout:  DefaultWriteTimeout,
		MaxHeldEvents: DefaultMaxHeldEvents,
		MaxHeldBytes:  DefaultMaxHeldBytes,
	}
}

// send delivers an event to a connection, bounded by WriteTimeout when the
// connection supports it.
func (h *Hub) send(conn Connection, event Event) error {
	if h.WriteTimeout <= 0 {
		return conn.Send(event)
	}
	if bounded, ok := conn.(interface {
		sendWithWriteTimeout(Event, time.Duration) error
	}); ok {
		return bounded.sendWithWriteTimeout(event, h.WriteTimeout)
	}
	return conn.Send(event)
}

// Register adds an SSE connection to the hub.
func (h *Hub) Register(_ context.Context, conn Connection) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.connections == nil {
		h.connections = make(map[Connection]struct{})
	}
	h.connections[conn] = struct{}{}
}

// Unregister removes an SSE connection from the hub.
func (h *Hub) Unregister(_ context.Context, conn Connection) {
	h.mu.Lock()
	delete(h.connections, conn)
	delete(h.held, conn)
	for topic, subs := range h.topics {
		delete(subs, conn)
		if len(subs) == 0 {
			delete(h.topics, topic)
		}
	}
	onUnregister := h.OnUnregister
	h.mu.Unlock()

	if onUnregister != nil {
		onUnregister(conn)
	}
}

// RegisterWithReplay registers conn with the hub and replays events after
// afterID before live broadcast delivery starts. Broadcasts made during the
// replay are buffered and flushed afterwards, and events whose IDs were already
// replayed are skipped. The buffer is bounded by MaxHeldEvents and
// MaxHeldBytes; a connection that falls too far behind is unregistered and
// closed so it can reconnect. With an empty afterID it is equivalent to
// Register.
//
// The optional topics declare the topics conn will subscribe to. When a replay
// is performed, the hub subscribes conn to them before replay starts, so topic
// broadcasts made during the replay are buffered like global broadcasts instead
// of being lost. With a non-empty afterID, replay is also restricted to the
// declared topics, and a replayer that cannot filter by topic is rejected.
// Without topics the replay is whatever replayer.Replay returns, which must
// only be used for a stream that is not partitioned by topic; otherwise a
// client can receive retained events for topics it never subscribes to.
// WithReplay with WithTopics is the high-level form of this method.
//
// On error the connection is unregistered and the caller should close conn.
func (h *Hub) RegisterWithReplay(ctx context.Context, conn Connection, replayer Replayer, afterID string, topics ...string) error {
	if err := validateReplayPrerequisites(replayer, afterID); err != nil {
		return err
	}
	if afterID != "" && len(topics) > 0 {
		scoped, err := scopeReplay(replayer, topics)
		if err != nil {
			return err
		}
		replayer = scoped
	}
	return h.registerWithReplay(ctx, conn, replayer, afterID, topics)
}

func (h *Hub) registerWithReplay(ctx context.Context, conn Connection, replayer Replayer, afterID string, topics []string) error {
	if afterID == "" {
		// Register and subscribe under one lock so a topic broadcast cannot
		// observe the connection as registered but not yet subscribed.
		h.mu.Lock()
		if h.connections == nil {
			h.connections = make(map[Connection]struct{})
		}
		h.connections[conn] = struct{}{}
		for _, topic := range topics {
			h.subscribeLocked(conn, topic)
		}
		h.mu.Unlock()
		return nil
	}

	h.mu.Lock()
	if h.connections == nil {
		h.connections = make(map[Connection]struct{})
	}
	if h.held == nil {
		h.held = make(map[Connection][]Event)
	}
	h.connections[conn] = struct{}{}
	h.held[conn] = nil
	// Subscribe before the replay starts while still holding the lock, so a
	// topic broadcast cannot observe the connection as registered but not yet
	// subscribed and skip it.
	for _, topic := range topics {
		h.subscribeLocked(conn, topic)
	}
	h.mu.Unlock()

	replayed := make(map[string]struct{})
	_, err := replayer.Replay(afterID, func(event Event) error {
		if event.ID != "" {
			replayed[event.ID] = struct{}{}
		}
		// Bound replay writes with WriteTimeout too, so a slow client cannot
		// stall the catch-up indefinitely.
		return h.send(conn, cloneEvent(event))
	})
	if err != nil {
		h.Unregister(ctx, conn)
		return err
	}
	if err := h.flushHeld(conn, replayed); err != nil {
		h.Unregister(ctx, conn)
		return err
	}
	return nil
}

// flushHeld sends buffered broadcasts until the connection is no longer held.
// Events with a replayed ID are skipped so a broadcast that raced with the
// replay does not deliver the same event twice.
func (h *Hub) flushHeld(conn Connection, replayed map[string]struct{}) error {
	for {
		h.mu.Lock()
		events, ok := h.held[conn]
		if !ok {
			h.mu.Unlock()
			return nil
		}
		if len(events) == 0 {
			delete(h.held, conn)
			h.mu.Unlock()
			return nil
		}
		h.held[conn] = nil
		h.mu.Unlock()

		for _, event := range events {
			if _, seen := replayed[event.ID]; seen && event.ID != "" {
				continue
			}
			if err := h.send(conn, event); err != nil {
				return err
			}
		}
	}
}

// Subscribe adds an SSE connection to a topic.
func (h *Hub) Subscribe(_ context.Context, conn Connection, topic string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.subscribeLocked(conn, topic)
}

// subscribeLocked adds conn to topic. The caller must hold h.mu.
func (h *Hub) subscribeLocked(conn Connection, topic string) {
	if h.topics == nil {
		h.topics = make(map[string]map[Connection]struct{})
	}
	if h.topics[topic] == nil {
		h.topics[topic] = make(map[Connection]struct{})
	}
	h.topics[topic][conn] = struct{}{}
}

// Unsubscribe removes an SSE connection from a topic.
func (h *Hub) Unsubscribe(_ context.Context, conn Connection, topic string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if subs, ok := h.topics[topic]; ok {
		delete(subs, conn)
		if len(subs) == 0 {
			delete(h.topics, topic)
		}
	}
}

// Broadcast sends an event to all registered connections.
// Each connection is written to concurrently, so a slow client does not delay
// the rest. Connections that fail to receive the event are automatically
// unregistered. An event that cannot be encoded, for example because its ID or
// Name contains a forbidden character, is discarded without affecting any
// connection.
func (h *Hub) Broadcast(ctx context.Context, event Event) {
	if eventInvalidReason(event) != "" {
		return
	}
	event = cloneEvent(event)

	h.mu.RLock()
	onBroadcast := h.OnBroadcast
	h.mu.RUnlock()
	if onBroadcast != nil {
		onBroadcast(event)
	}

	h.mu.RLock()
	connections := make([]Connection, 0, len(h.connections))
	for conn := range h.connections {
		connections = append(connections, conn)
	}
	h.mu.RUnlock()

	h.deliver(ctx, connections, event)
}

// BroadcastTo sends an event to all connections subscribed to a topic.
// Each connection is written to concurrently, so a slow client does not delay
// the rest. Connections that fail to receive the event are automatically
// unregistered. An event that cannot be encoded, for example because its ID or
// Name contains a forbidden character, is discarded without affecting any
// connection.
func (h *Hub) BroadcastTo(ctx context.Context, topic string, event Event) {
	if eventInvalidReason(event) != "" {
		return
	}
	event = cloneEvent(event)

	h.mu.RLock()
	onBroadcastTo := h.OnBroadcastTo
	h.mu.RUnlock()
	if onBroadcastTo != nil {
		onBroadcastTo(topic, event)
	}

	h.mu.RLock()
	var connections []Connection
	if subs, ok := h.topics[topic]; ok {
		connections = make([]Connection, 0, len(subs))
		for conn := range subs {
			connections = append(connections, conn)
		}
	}
	h.mu.RUnlock()

	h.deliver(ctx, connections, event)
}

// deliver sends event to connections concurrently. Each write runs in its own
// goroutine, so a slow connection delays the broadcast by at most its own
// write duration (for the built-in SSE, WriteTimeout) instead of delaying a
// whole worker batch. A custom Connection must bound its own Send to retain
// that guarantee.
func (h *Hub) deliver(ctx context.Context, connections []Connection, event Event) {
	if len(connections) == 0 {
		return
	}

	// Connections catching up during replay buffer broadcasts instead of
	// receiving them, so replay and live delivery cannot interleave. Buffering
	// is bounded: a connection that falls too far behind is unregistered and
	// closed instead of growing the buffer without limit.
	h.mu.Lock()
	live := make([]Connection, 0, len(connections))
	var overflow []Connection
	maxEvents, maxBytes := h.heldLimits()
	for _, conn := range connections {
		held, ok := h.held[conn]
		if !ok {
			live = append(live, conn)
			continue
		}
		if heldWouldExceed(held, event, maxEvents, maxBytes) {
			delete(h.held, conn)
			delete(h.connections, conn)
			overflow = append(overflow, conn)
			continue
		}
		h.held[conn] = append(held, cloneEvent(event))
	}
	h.mu.Unlock()

	for _, conn := range overflow {
		h.Unregister(ctx, conn)
		_ = conn.Close()
	}
	connections = live
	if len(connections) == 0 {
		return
	}

	var wg sync.WaitGroup
	errs := make([]error, len(connections))
	for i, conn := range connections {
		wg.Go(func() {
			errs[i] = h.send(conn, event)
		})
	}
	wg.Wait()

	// Unregister failed connections
	for i, conn := range connections {
		if errs[i] != nil {
			h.Unregister(ctx, conn)
			_ = conn.Close()
		}
	}
}

// ConnectionCount returns the number of registered connections.
func (h *Hub) ConnectionCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.connections)
}

// TopicCount returns the number of connections subscribed to a topic.
func (h *Hub) TopicCount(topic string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.topics[topic])
}

// heldLimits returns the effective replay buffering limits. A zero field uses
// the package default; a negative field disables the limit.
func (h *Hub) heldLimits() (maxEvents, maxBytes int) {
	maxEvents = h.MaxHeldEvents
	if maxEvents == 0 {
		maxEvents = DefaultMaxHeldEvents
	}
	maxBytes = h.MaxHeldBytes
	if maxBytes == 0 {
		maxBytes = DefaultMaxHeldBytes
	}
	return maxEvents, maxBytes
}

// heldWouldExceed reports whether adding event to held would exceed the event
// count or byte limit. Non-positive limits are disabled.
func heldWouldExceed(held []Event, event Event, maxEvents, maxBytes int) bool {
	if maxEvents > 0 && len(held) >= maxEvents {
		return true
	}
	if maxBytes > 0 {
		size := eventSize(event)
		for _, e := range held {
			size += eventSize(e)
		}
		if size > maxBytes {
			return true
		}
	}
	return false
}

// eventSize returns the buffered size of an event.
func eventSize(event Event) int {
	return len(event.ID) + len(event.Name) + len(event.Data)
}
