// Package sse decodes Server-Sent Events from generated client streams.
//
// A Decoder implements the EventSource parsing algorithm: comments and
// heartbeats are ignored, multi-line data fields are joined, and the last
// event ID and reconnection time are tracked for resuming a stream.
//
// Stream adds typed event data and automatic reconnection. Generated clients
// provide a reconnect function that repeats the request with the Last-Event-ID
// header. Callers normally use Events or Next and close the stream when done:
//
//	stream, err := client.ListEventsEvents(ctx, params)
//	if err != nil {
//	    return err
//	}
//	defer stream.Close()
//
//	for event, err := range stream.Events() {
//	    if err != nil {
//	        return err
//	    }
//	    handle(event)
//	}
package sse

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	zhclient "go.zerohttp.dev/client/v2"
)

// DefaultRetry is the reconnection delay used when the server does not send a
// retry field.
const DefaultRetry = 3 * time.Second

// LastEventIDHeader is the request header used to resume an event stream.
const LastEventIDHeader = "Last-Event-ID"

// maxEventBytes bounds one event so a hostile server cannot exhaust memory.
const maxEventBytes = 1 << 20

// dataLineOverhead approximates the slice slot and string header for one data
// line, so the event bound includes them instead of counting payload bytes
// only.
const dataLineOverhead = 16

const minRetry = time.Millisecond

// ErrClosed reports that the stream was closed by the caller.
var ErrClosed = errors.New("sse: stream is closed")

// Event is one Server-Sent Event. Name is "message" when the server did not
// set an event type. Retry is the reconnection delay most recently advertised
// by the server.
type Event[T any] struct {
	Name  string
	ID    string
	Retry time.Duration
	Data  T
}

// DecodeFunc decodes one event's data field.
type DecodeFunc[T any] func([]byte) (T, error)

// Bytes returns event data unchanged.
func Bytes(data []byte) ([]byte, error) {
	return data, nil
}

// String returns event data as a string.
func String(data []byte) (string, error) {
	return string(data), nil
}

// Text returns event data as T, a string or defined string type.
func Text[T ~string](data []byte) (T, error) {
	return T(data), nil
}

// Raw returns event data as T, a byte slice or defined byte slice type.
func Raw[T ~[]byte](data []byte) (T, error) {
	return T(data), nil
}

// Time parses event data as an RFC 3339 timestamp.
func Time(data []byte) (time.Time, error) {
	return time.Parse(time.RFC3339, string(data))
}

// Ptr adapts decode for a nullable event schema.
func Ptr[T any](decode DecodeFunc[T]) DecodeFunc[*T] {
	return func(data []byte) (*T, error) {
		value, err := decode(data)
		if err != nil {
			return nil, err
		}
		return &value, nil
	}
}

// JSON decodes event data as JSON into T.
func JSON[T any](data []byte) (T, error) {
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		return value, err
	}
	return value, nil
}

// DecodeError reports event data that did not match its declared schema.
// Stream does not reconnect after a DecodeError.
type DecodeError struct {
	Err error
}

func (e *DecodeError) Error() string {
	return "sse: decode event data: " + e.Err.Error()
}

// Unwrap returns the decoding error.
func (e *DecodeError) Unwrap() error {
	return e.Err
}

// Decoder reads Server-Sent Events from an event stream.
type Decoder[T any] struct {
	reader         *bufio.Reader
	decode         DecodeFunc[T]
	lastEventID    string
	pendingEventID string
	retry          time.Duration
	hasRetry       bool
	name           string
	data           []string
	dataSize       int
	started        bool
}

// NewDecoder returns a decoder that reads from r and decodes event data with
// decode. It panics when r or decode is nil.
func NewDecoder[T any](r io.Reader, decode DecodeFunc[T]) *Decoder[T] {
	return newDecoder(r, decode, "")
}

func newDecoder[T any](r io.Reader, decode DecodeFunc[T], lastEventID string) *Decoder[T] {
	if r == nil {
		panic("sse: NewDecoder called with a nil reader")
	}
	if decode == nil {
		panic("sse: NewDecoder called with a nil decode function")
	}
	return &Decoder[T]{
		reader:         bufio.NewReader(r),
		decode:         decode,
		lastEventID:    lastEventID,
		pendingEventID: lastEventID,
	}
}

// LastEventID returns the most recently committed event ID. An ID from a
// truncated event is not committed. It is the value sent in Last-Event-ID when
// resuming.
func (d *Decoder[T]) LastEventID() string {
	return d.lastEventID
}

// Retry returns the server's most recent reconnection delay, or zero when the
// server has not advertised one.
func (d *Decoder[T]) Retry() time.Duration {
	return d.retry
}

// HasRetry reports whether the server has advertised a reconnection delay.
func (d *Decoder[T]) HasRetry() bool {
	return d.hasRetry
}

// Next returns the next event. It returns io.EOF when the stream ends between
// events. A malformed data payload returns a [*DecodeError].
func (d *Decoder[T]) Next() (Event[T], error) {
	for {
		line, err := d.readLine()
		if err != nil {
			return Event[T]{}, err
		}
		if !d.started {
			d.started = true
			line = strings.TrimPrefix(line, "\ufeff")
		}
		if line == "" {
			// The last event ID is committed at dispatch, including for an
			// empty data block. A truncated event must not advance it.
			d.lastEventID = d.pendingEventID
			if len(d.data) == 0 {
				d.name = ""
				continue
			}
			data := strings.Join(d.data, "\n")
			name := d.name
			if name == "" {
				name = "message"
			}
			d.data = nil
			d.dataSize = 0
			d.name = ""
			value, decodeErr := d.decode([]byte(data))
			if decodeErr != nil {
				return Event[T]{}, &DecodeError{Err: decodeErr}
			}
			return Event[T]{
				Name:  name,
				ID:    d.lastEventID,
				Retry: d.retry,
				Data:  value,
			}, nil
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			d.name = value
		case "data":
			d.data = append(d.data, value)
			d.dataSize += len(value) + 1 + dataLineOverhead
			if d.dataSize > maxEventBytes {
				return Event[T]{}, &DecodeError{Err: errors.New("event data is too large")}
			}
		case "id":
			if !strings.ContainsRune(value, '\x00') {
				d.pendingEventID = value
			}
		case "retry":
			d.setRetry(value)
		}
	}
}

func (d *Decoder[T]) setRetry(value string) {
	milliseconds, err := strconv.ParseInt(value, 10, 64)
	if err != nil || milliseconds < 0 {
		return
	}
	const maxMilliseconds = int64(^uint64(0)>>1) / int64(time.Millisecond)
	if milliseconds > maxMilliseconds {
		milliseconds = maxMilliseconds
	}
	d.retry = time.Duration(milliseconds) * time.Millisecond
	d.hasRetry = true
}

// readLine reads one line terminated by LF, CR, or CRLF. Overlong lines are
// rejected instead of buffered without bound.
func (d *Decoder[T]) readLine() (string, error) {
	var line []byte
	for {
		c, err := d.reader.ReadByte()
		if err != nil {
			return "", err
		}
		switch c {
		case '\n':
			return string(line), nil
		case '\r':
			next, err := d.reader.ReadByte()
			if err == nil && next != '\n' {
				_ = d.reader.UnreadByte()
			}
			return string(line), nil
		default:
			if len(line) >= maxEventBytes {
				return "", &DecodeError{Err: errors.New("event line is too large")}
			}
			line = append(line, c)
		}
	}
}

// ReconnectFunc opens a new event stream. lastEventID is empty on the first
// connection; otherwise it is the most recent event ID the client received.
type ReconnectFunc func(ctx context.Context, lastEventID string) (*zhclient.Stream, error)

// StreamConfig configures a [Stream]. Decode is required.
type StreamConfig[T any] struct {
	Decode    DecodeFunc[T]
	Reconnect ReconnectFunc
	// Retry is used before the server advertises its own reconnection delay.
	// Values below one use [DefaultRetry].
	Retry time.Duration
}

// Stream reads typed Server-Sent Events and reconnects when the connection
// ends. A nil Reconnect function returns the underlying error to the caller.
type Stream[T any] struct {
	ctx         context.Context
	stream      *zhclient.Stream
	decoder     *Decoder[T]
	decode      DecodeFunc[T]
	reconnect   ReconnectFunc
	retry       time.Duration
	closed      bool
	done        bool
	terminalErr error
	mu          sync.Mutex
	closeCh     chan struct{}
}

// NewStream wraps stream and reads events from it. It panics when ctx is nil,
// stream is nil, or cfg.Decode is nil.
//
// A 204 response ends the stream without reconnecting. A response with a
// non-empty Content-Type other than text/event-stream returns an error from
// the first Next call.
func NewStream[T any](
	ctx context.Context,
	stream *zhclient.Stream,
	cfg StreamConfig[T],
) *Stream[T] {
	if ctx == nil {
		panic("sse: NewStream called with a nil context")
	}
	if stream == nil {
		panic("sse: NewStream called with a nil stream")
	}
	if cfg.Decode == nil {
		panic("sse: NewStream called with a nil decode function")
	}
	retry := cfg.Retry
	if retry < minRetry {
		retry = DefaultRetry
	}
	events := &Stream[T]{
		ctx:       ctx,
		stream:    stream,
		decode:    cfg.Decode,
		reconnect: cfg.Reconnect,
		retry:     retry,
		closeCh:   make(chan struct{}),
	}
	if stream.StatusCode == http.StatusNoContent {
		events.done = true
		return events
	}
	if err := validateEventStream(stream); err != nil {
		events.terminalErr = err
		return events
	}
	if stream.Body == nil {
		events.terminalErr = errors.New("sse: stream body is nil")
		return events
	}
	events.decoder = newDecoder(stream.Body, cfg.Decode, "")
	return events
}

// LastEventID returns the most recently committed event ID. It is the value
// sent when the stream reconnects.
func (s *Stream[T]) LastEventID() string {
	s.mu.Lock()
	decoder := s.decoder
	s.mu.Unlock()
	if decoder == nil {
		return ""
	}
	return decoder.LastEventID()
}

// Response returns the current HTTP stream. It changes after a reconnection.
func (s *Stream[T]) Response() *zhclient.Stream {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stream
}

// Next returns the next event, reconnecting when the connection ends and a
// reconnect function is configured. Server retry fields update the delay.
func (s *Stream[T]) Next() (Event[T], error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return Event[T]{}, ErrClosed
	}
	if s.terminalErr != nil {
		err := s.terminalErr
		s.mu.Unlock()
		return Event[T]{}, err
	}
	if s.done {
		s.mu.Unlock()
		return Event[T]{}, io.EOF
	}
	decoder := s.decoder
	s.mu.Unlock()
	if decoder == nil {
		return Event[T]{}, io.EOF
	}
	for {
		event, err := decoder.Next()
		if err == nil {
			s.mu.Lock()
			if s.closed {
				s.mu.Unlock()
				return Event[T]{}, ErrClosed
			}
			if decoder.HasRetry() {
				s.retry = normalizeRetry(decoder.Retry())
			}
			s.mu.Unlock()
			return event, nil
		}
		var decodeErr *DecodeError
		if errors.As(err, &decodeErr) || s.reconnect == nil {
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if closed {
				return Event[T]{}, ErrClosed
			}
			return Event[T]{}, err
		}
		if ctxErr := s.ctx.Err(); ctxErr != nil {
			return Event[T]{}, ctxErr
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return Event[T]{}, ErrClosed
		}
		if decoder.HasRetry() {
			s.retry = normalizeRetry(decoder.Retry())
		}
		retry := s.retry
		s.mu.Unlock()
		if err := wait(s.ctx, retry, s.closeCh); err != nil {
			return Event[T]{}, err
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return Event[T]{}, ErrClosed
		}
		s.mu.Unlock()
		lastEventID := decoder.LastEventID()
		next, reconnectErr := s.reconnect(s.ctx, lastEventID)
		if reconnectErr != nil {
			return Event[T]{}, reconnectErr
		}
		if next == nil {
			return Event[T]{}, errors.New("sse: reconnect returned an empty stream")
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = next.Close()
			return Event[T]{}, ErrClosed
		}
		old := s.stream
		if next.StatusCode == http.StatusNoContent {
			s.stream = next
			s.done = true
			s.mu.Unlock()
			if old != nil {
				_ = old.Close()
			}
			return Event[T]{}, io.EOF
		}
		if next.Body == nil {
			s.mu.Unlock()
			return Event[T]{}, errors.New("sse: reconnect returned an empty stream")
		}
		contentTypeErr := validateEventStream(next)
		s.stream = next
		if contentTypeErr != nil {
			s.terminalErr = contentTypeErr
			s.mu.Unlock()
			if old != nil {
				_ = old.Close()
			}
			return Event[T]{}, contentTypeErr
		}
		s.decoder = newDecoder(next.Body, s.decode, lastEventID)
		decoder = s.decoder
		s.mu.Unlock()
		if old != nil {
			_ = old.Close()
		}
	}
}

func normalizeRetry(delay time.Duration) time.Duration {
	if delay < minRetry {
		return minRetry
	}
	return delay
}

func validateEventStream(stream *zhclient.Stream) error {
	if stream == nil || stream.ContentType == "" {
		return nil
	}
	mediaType, _, _ := strings.Cut(stream.ContentType, ";")
	if strings.EqualFold(strings.TrimSpace(mediaType), "text/event-stream") {
		return nil
	}
	return fmt.Errorf("sse: response content type %q is not text/event-stream", stream.ContentType)
}

// Close closes the current connection. It is safe to call more than once.
func (s *Stream[T]) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	close(s.closeCh)
	stream := s.stream
	s.mu.Unlock()
	if stream == nil {
		return nil
	}
	return stream.Close()
}

// Events iterates over events until the stream ends, the caller stops, or an
// error occurs. It closes the stream when iteration finishes.
func (s *Stream[T]) Events() iter.Seq2[Event[T], error] {
	return func(yield func(Event[T], error) bool) {
		defer func() { _ = s.Close() }()
		for {
			event, err := s.Next()
			if err != nil {
				if errors.Is(err, io.EOF) || errors.Is(err, ErrClosed) || s.ctx.Err() != nil {
					return
				}
				yield(Event[T]{}, err)
				return
			}
			if !yield(event, nil) {
				return
			}
		}
	}
}

func wait(ctx context.Context, delay time.Duration, closed <-chan struct{}) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-closed:
		return ErrClosed
	case <-timer.C:
		return nil
	}
}
