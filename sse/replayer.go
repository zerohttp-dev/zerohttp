package sse

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

// Replayer defines the interface for event replay storage.
// Implementations can use in-memory storage, Redis, databases, etc.
//
// Replay is unscoped: it returns every event after afterID. When events are
// partitioned by topic, implement TopicsReplayer or TopicReplayer so replay
// can be restricted to the topics a connection subscribes to.
type Replayer interface {
	// Store saves an event to the replay buffer and returns the event with assigned ID.
	Store(event Event) Event
	// Replay sends all events after the given ID to the provided send function.
	// Returns the number of events replayed and any error.
	Replay(afterID string, send func(Event) error) (int, error)
}

// TopicReplayer is implemented by replayers scoped to a single topic.
// WithReplay uses ReplayTopic to reject a scoped replayer whose topic is not
// one of the topics declared with WithTopics, so replay and live delivery
// cannot cover different event sets. An empty ReplayTopic means the replayer
// replays every topic and is rejected for topic-scoped replay.
type TopicReplayer interface {
	// ReplayTopic returns the topic the replayer is scoped to, or "" when it
	// replays every topic.
	ReplayTopic() string
}

// TopicsReplayer is implemented by replayers that store events per topic and
// can replay a subset. WithReplay calls ReplayTopics when topics are declared
// with WithTopics, so a reconnecting client receives only the events for the
// topics it subscribes to. MemoryReplayer implements it.
type TopicsReplayer interface {
	// ReplayTopics sends events after afterID whose topic is one of topics.
	// Returns the number of events replayed and any error.
	ReplayTopics(topics []string, afterID string, send func(Event) error) (int, error)
}

// ReplayIDValidator is an optional interface for Replayer implementations
// that can validate a Last-Event-ID without sending events. WithReplay calls
// it before writing the SSE response, so an invalid ID can still return a
// normal HTTP error.
type ReplayIDValidator interface {
	ValidateReplayID(afterID string) error
}

// Ensure MemoryReplayer implements Replayer, ReplayIDValidator, and
// TopicsReplayer.
var (
	_ Replayer          = (*MemoryReplayer)(nil)
	_ ReplayIDValidator = (*MemoryReplayer)(nil)
	_ TopicsReplayer    = (*MemoryReplayer)(nil)
)

// validateReplayPrerequisites checks everything WithReplay needs before any
// response bytes are written.
func validateReplayPrerequisites(replayer Replayer, afterID string) error {
	if afterID == "" {
		return nil
	}
	if replayer == nil {
		return fmt.Errorf("sse: Last-Event-ID header present but no replayer configured")
	}
	if validator, ok := replayer.(ReplayIDValidator); ok {
		return validator.ValidateReplayID(afterID)
	}
	return nil
}

// MemoryReplayer stores events in memory with a circular buffer.
// Events can be limited by max count and/or TTL. The TTL is enforced on both
// Store and Replay, so expired events are never replayed.
//
// Events are stored with a topic. Store uses the empty topic, which is the
// unscoped stream, and StoreTopic stores an event for a specific topic.
// Replay returns every retained event, while ReplayTopics returns only the
// requested topics. Use StoreTopic with topic-scoped replay (see WithTopics)
// so a client reconnecting to one topic does not receive events retained for
// another.
type MemoryReplayer struct {
	events    []storedEvent
	maxEvents int
	ttl       time.Duration
	mu        sync.RWMutex
	lastID    int64
}

type storedEvent struct {
	id        int64
	topic     string
	event     Event
	timestamp time.Time
}

// NewMemoryReplayer creates a new in-memory event replayer.
// maxEvents is the maximum number of events to keep (0 = unlimited).
// ttl is how long to keep events (0 = no expiration).
func NewMemoryReplayer(maxEvents int, ttl time.Duration) *MemoryReplayer {
	if maxEvents < 0 {
		maxEvents = 0
	}
	return &MemoryReplayer{
		events:    make([]storedEvent, 0),
		maxEvents: maxEvents,
		ttl:       ttl,
	}
}

// Store saves an event to the replay buffer with an auto-generated ID.
// The event is stored in the empty topic, so only an unscoped Replay or a
// ReplayTopics call that asks for the empty topic returns it. Returns the
// event with the assigned ID so it can be used for broadcasting.
func (r *MemoryReplayer) Store(event Event) Event {
	return r.store("", event)
}

// StoreTopic saves an event to the replay buffer for topic, with an
// auto-generated ID. ReplayTopics returns it only when topic is among the
// requested topics.
func (r *MemoryReplayer) StoreTopic(topic string, event Event) Event {
	return r.store(topic, event)
}

func (r *MemoryReplayer) store(topic string, event Event) Event {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := time.Now()
	r.pruneExpiredLocked(now)

	r.lastID++
	event.ID = strconv.FormatInt(r.lastID, 10)

	r.events = append(r.events, storedEvent{
		id:        r.lastID,
		topic:     topic,
		event:     cloneEvent(event),
		timestamp: now,
	})

	if r.maxEvents > 0 && len(r.events) > r.maxEvents {
		r.events = r.events[len(r.events)-r.maxEvents:]
	}

	return event
}

// pruneExpiredLocked drops events older than the TTL. The caller must hold mu.
// Expiration runs on both Store and Replay so a replay cannot return events
// that outlived their TTL while no new events were being stored.
func (r *MemoryReplayer) pruneExpiredLocked(now time.Time) {
	if r.ttl <= 0 {
		return
	}

	valid := make([]storedEvent, 0, len(r.events))
	for _, e := range r.events {
		if now.Sub(e.timestamp) < r.ttl {
			valid = append(valid, e)
		}
	}
	r.events = valid
}

// ValidateReplayID reports whether afterID is a valid numeric event ID.
func (r *MemoryReplayer) ValidateReplayID(afterID string) error {
	if afterID == "" {
		return nil
	}
	if _, err := strconv.ParseInt(afterID, 10, 64); err != nil {
		return fmt.Errorf("sse: invalid Last-Event-ID: %w", err)
	}
	return nil
}

// Replay sends all events after the given ID to the provided send function,
// regardless of topic. Events older than the TTL are pruned first, so they are
// never replayed.
func (r *MemoryReplayer) Replay(afterID string, send func(Event) error) (int, error) {
	return r.replay(false, nil, afterID, send)
}

// ReplayTopics sends events after the given ID whose topic is one of topics.
// Events stored with Store use the empty topic and are returned only when
// topics contains the empty string. Events older than the TTL are pruned
// first, so they are never replayed.
func (r *MemoryReplayer) ReplayTopics(topics []string, afterID string, send func(Event) error) (int, error) {
	return r.replay(true, topics, afterID, send)
}

// replay applies the optional topic filter.
func (r *MemoryReplayer) replay(filterTopics bool, topics []string, afterID string, send func(Event) error) (int, error) {
	if err := r.ValidateReplayID(afterID); err != nil {
		return 0, err
	}
	startID := int64(0)
	if afterID != "" {
		startID, _ = strconv.ParseInt(afterID, 10, 64)
	}

	// Prune and snapshot under the write lock, then release before I/O.
	r.mu.Lock()
	r.pruneExpiredLocked(time.Now())
	var snapshot []Event
	for _, se := range r.events {
		if se.id <= startID {
			continue
		}
		if filterTopics && !slices.Contains(topics, se.topic) {
			continue
		}
		snapshot = append(snapshot, cloneEvent(se.event))
	}
	r.mu.Unlock()

	count := 0
	for _, event := range snapshot {
		if err := send(event); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

// ReplayRegistrar registers a connection and replays missed events as a single
// atomic step, buffering broadcasts made during the replay. Hub implements it;
// custom broadcasters can implement it to participate in [WithReplay] without
// losing atomicity.
//
// The optional topics declare which topics conn will subscribe to. WithReplay
// passes the topics declared with WithTopics and has already restricted the
// replayer to them, so an implementation that replays the replayer it is given
// does not have to apply the topics itself. A registrar that performs its own
// scoping can apply them as well; the built-in Hub does, idempotently.
type ReplayRegistrar interface {
	RegisterWithReplay(ctx context.Context, conn Connection, replayer Replayer, afterID string, topics ...string) error
}

// ReplayOption configures WithReplay.
type ReplayOption func(*replayOptions)

type replayOptions struct {
	registrar ReplayRegistrar
	topics    []string
}

// WithHub registers the connection with h as part of WithReplay. Broadcasts
// made while events are replayed are buffered and delivered after the replay,
// skipping events whose IDs were already replayed. The built-in Hub also
// buffers topic broadcasts, provided the connection's topics are declared with
// WithTopics; it subscribes them before replay starts. Any ReplayRegistrar can
// be passed; the built-in Hub and types that wrap it work. Without WithHub the
// caller is responsible for registering the returned stream.
func WithHub(h ReplayRegistrar) ReplayOption {
	return func(o *replayOptions) { o.registrar = h }
}

// WithTopics declares the topics the connection will subscribe to. When the
// request carries a Last-Event-ID, WithReplay scopes the replay to these
// topics so retained events for other topics are never sent. A replayer that
// cannot honor the restriction is rejected before any response bytes are
// written. With the built-in Hub, the declared topics are subscribed before
// replay starts, so topic broadcasts made while replay is in progress are
// buffered and delivered afterwards instead of being lost.
//
// MemoryReplayer stores events for a topic with StoreTopic. Without
// WithTopics, replay is unscoped and must only be used for a stream that is
// not partitioned by topic.
func WithTopics(topics ...string) ReplayOption {
	topics = slices.Clone(topics)
	return func(o *replayOptions) { o.topics = topics }
}

// topicScopedReplayer restricts Replay to topics. It embeds the original
// Replayer, so Store and optional replay methods keep working through it.
type topicScopedReplayer struct {
	Replayer
	topics  []string
	topical TopicsReplayer
}

func (r topicScopedReplayer) Replay(afterID string, send func(Event) error) (int, error) {
	return r.topical.ReplayTopics(r.topics, afterID, send)
}

// ValidateReplayID forwards the optional validation so a registrar that
// validates the ID again accepts the scoped wrapper.
func (r topicScopedReplayer) ValidateReplayID(afterID string) error {
	if validator, ok := r.Replayer.(ReplayIDValidator); ok {
		return validator.ValidateReplayID(afterID)
	}
	return nil
}

// scopeReplay restricts replay to topics. A TopicsReplayer replays the
// requested subset directly. A replayer scoped to one topic is accepted only
// when that topic was requested. A replayer that cannot filter by topic is
// rejected instead of replaying its whole history, which could expose events
// from topics the connection is not subscribed to.
func scopeReplay(replayer Replayer, topics []string) (Replayer, error) {
	// WithReplay scopes the replayer and then passes the topics on to the
	// registrar, so the wrapper can already be scoped when it arrives here.
	if scoped, ok := replayer.(topicScopedReplayer); ok {
		return scoped, nil
	}
	if topical, ok := replayer.(TopicsReplayer); ok {
		return topicScopedReplayer{Replayer: replayer, topics: topics, topical: topical}, nil
	}
	if scoped, ok := replayer.(TopicReplayer); ok {
		topic := scoped.ReplayTopic()
		if topic == "" {
			return nil, fmt.Errorf("sse: replayer replays every topic and cannot be scoped to the requested topics")
		}
		if !slices.Contains(topics, topic) {
			return nil, fmt.Errorf(
				"sse: replayer is scoped to topic %q, which is not one of the requested topics",
				topic,
			)
		}
		return replayer, nil
	}
	return nil, fmt.Errorf("sse: replayer does not support topic-scoped replay")
}

// registrarIsNil reports whether r is nil, including a typed nil pointer. A
// nil registrar disables registration, as WithHub(nil) did before the
// parameter was widened to an interface.
func registrarIsNil(r ReplayRegistrar) bool {
	if r == nil {
		return true
	}
	v := reflect.ValueOf(r)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}

// WithReplay creates a new SSE connection and replays missed events if the
// Last-Event-ID header is present. Replay prerequisites, including the ID
// itself when the replayer implements ReplayIDValidator, are checked before
// the SSE response is committed, so an invalid request can still return a
// normal HTTP error.
//
// Use WithHub to register the connection before replaying. Broadcasts made
// during replay are then buffered instead of interleaving with replayed
// events.
//
// Use WithTopics when the connection subscribes to topics. The replay is then
// restricted to those topics before any response bytes are written; a
// replayer that cannot filter by topic is rejected instead of replaying
// events retained for other topics.
func WithReplay(w http.ResponseWriter, r *http.Request, replayer Replayer, opts ...ReplayOption) (*SSE, error) {
	lastEventID := r.Header.Get(httpx.HeaderLastEventId)
	if err := validateReplayPrerequisites(replayer, lastEventID); err != nil {
		return nil, err
	}

	var options replayOptions
	for _, opt := range opts {
		opt(&options)
	}

	if lastEventID != "" && len(options.topics) > 0 {
		scoped, err := scopeReplay(replayer, options.topics)
		if err != nil {
			return nil, err
		}
		replayer = scoped
	}

	stream, err := New(w, r)
	if err != nil {
		return nil, err
	}

	if !registrarIsNil(options.registrar) {
		if err := options.registrar.RegisterWithReplay(r.Context(), stream, replayer, lastEventID, options.topics...); err != nil {
			_ = stream.Close()
			return nil, fmt.Errorf("sse: replay failed: %w", err)
		}
		return stream, nil
	}

	if lastEventID != "" {
		if _, err := replayer.Replay(lastEventID, stream.Send); err != nil {
			_ = stream.Close()
			return nil, fmt.Errorf("sse: replay failed: %w", err)
		}
	}

	return stream, nil
}
