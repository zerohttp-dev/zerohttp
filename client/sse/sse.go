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
	"io"
	"iter"
	"strconv"
	"strings"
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
	reader      *bufio.Reader
	decode      DecodeFunc[T]
	lastEventID string
	retry       time.Duration
	name        string
	data        []string
	started     bool
}

// NewDecoder returns a decoder that reads from r and decodes event data with
// decode. It panics when r or decode is nil.
func NewDecoder[T any](r io.Reader, decode DecodeFunc[T]) *Decoder[T] {
	if r == nil {
		panic("sse: NewDecoder called with a nil reader")
	}
	if decode == nil {
		panic("sse: NewDecoder called with a nil decode function")
	}
	return &Decoder[T]{
		reader: bufio.NewReader(r),
		decode: decode,
	}
}

// LastEventID returns the most recent event ID received, including one that
// arrived without data. It is the value sent in Last-Event-ID when resuming.
func (d *Decoder[T]) LastEventID() string {
	return d.lastEventID
}

// Retry returns the server's most recent reconnection delay, or zero when the
// server has not advertised one.
func (d *Decoder[T]) Retry() time.Duration {
	return d.retry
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
			if d.eventSize() > maxEventBytes {
				return Event[T]{}, &DecodeError{Err: errors.New("event data is too large")}
			}
		case "id":
			if !strings.ContainsRune(value, '\x00') {
				d.lastEventID = value
			}
		case "retry":
			d.setRetry(value)
		}
	}
}

func (d *Decoder[T]) eventSize() int {
	size := 0
	for _, line := range d.data {
		size += len(line) + 1
	}
	return size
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
	ctx       context.Context
	stream    *zhclient.Stream
	decoder   *Decoder[T]
	decode    DecodeFunc[T]
	reconnect ReconnectFunc
	retry     time.Duration
	closed    bool
}

// NewStream wraps stream and reads events from it. It panics when ctx is nil,
// stream is nil, or cfg.Decode is nil.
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
	if retry < time.Millisecond {
		retry = DefaultRetry
	}
	return &Stream[T]{
		ctx:       ctx,
		stream:    stream,
		decoder:   NewDecoder(stream.Body, cfg.Decode),
		decode:    cfg.Decode,
		reconnect: cfg.Reconnect,
		retry:     retry,
	}
}

// LastEventID returns the most recent event ID received. It is the value sent
// when the stream reconnects.
func (s *Stream[T]) LastEventID() string {
	return s.decoder.LastEventID()
}

// Response returns the current HTTP stream. It changes after a reconnection.
func (s *Stream[T]) Response() *zhclient.Stream {
	return s.stream
}

// Next returns the next event, reconnecting when the connection ends and a
// reconnect function is configured. Server retry fields update the delay.
func (s *Stream[T]) Next() (Event[T], error) {
	if s.closed {
		return Event[T]{}, ErrClosed
	}
	for {
		event, err := s.decoder.Next()
		if err == nil {
			if retry := s.decoder.Retry(); retry > 0 {
				s.retry = retry
			}
			return event, nil
		}
		var decodeErr *DecodeError
		if errors.As(err, &decodeErr) || s.reconnect == nil {
			return Event[T]{}, err
		}
		if ctxErr := s.ctx.Err(); ctxErr != nil {
			return Event[T]{}, ctxErr
		}
		if err := wait(s.ctx, s.retry); err != nil {
			return Event[T]{}, err
		}
		next, reconnectErr := s.reconnect(s.ctx, s.decoder.LastEventID())
		if reconnectErr != nil {
			return Event[T]{}, reconnectErr
		}
		if next == nil || next.Body == nil {
			return Event[T]{}, errors.New("sse: reconnect returned an empty stream")
		}
		_ = s.stream.Close()
		s.stream = next
		s.decoder = NewDecoder(next.Body, s.decode)
	}
}

// Close closes the current connection. It is safe to call more than once.
func (s *Stream[T]) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	return s.stream.Close()
}

// Events iterates over events until the stream ends, the caller stops, or an
// error occurs. It closes the stream when iteration finishes.
func (s *Stream[T]) Events() iter.Seq2[Event[T], error] {
	return func(yield func(Event[T], error) bool) {
		defer func() { _ = s.Close() }()
		for {
			event, err := s.Next()
			if err != nil {
				if errors.Is(err, io.EOF) || s.ctx.Err() != nil {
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

func wait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
