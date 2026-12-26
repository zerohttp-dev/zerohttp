package sse

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	zhclient "go.zerohttp.dev/client/v2"
)

type closeRecorder struct {
	io.Reader
	closed bool
}

func (r *closeRecorder) Close() error {
	r.closed = true
	return nil
}

func testStream(body string) *zhclient.Stream {
	return &zhclient.Stream{
		StatusCode:  http.StatusOK,
		Header:      make(http.Header),
		ContentType: "text/event-stream",
		Body:        io.NopCloser(strings.NewReader(body)),
	}
}

func TestDecoder(t *testing.T) {
	decoder := NewDecoder[string](strings.NewReader(
		"id: 1\nevent: update\nretry: 1500\ndata: hello\ndata: world\n\n"+
			": heartbeat\n\n"+
			"data: last\n\n",
	), String)

	event, err := decoder.Next()
	if err != nil {
		t.Fatalf("Next() error = %v", err)
	}
	want := Event[string]{Name: "update", ID: "1", Retry: 1500 * time.Millisecond, Data: "hello\nworld"}
	if event != want {
		t.Fatalf("Next() = %+v, want %+v", event, want)
	}
	if decoder.LastEventID() != "1" || decoder.Retry() != 1500*time.Millisecond {
		t.Fatalf("metadata = %q, %v", decoder.LastEventID(), decoder.Retry())
	}

	event, err = decoder.Next()
	if err != nil {
		t.Fatalf("Next() error = %v", err)
	}
	if event.Name != "message" || event.Data != "last" {
		t.Fatalf("Next() = %+v", event)
	}
	if _, err := decoder.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("Next() error = %v, want EOF", err)
	}
}

func TestDecoderLineEndingsAndFields(t *testing.T) {
	decoder := NewDecoder[string](strings.NewReader(
		"\ufeffdata:one\rdata: two\rdata: three\n\n",
	), String)
	event, err := decoder.Next()
	if err != nil {
		t.Fatalf("Next() error = %v", err)
	}
	if event.Data != "one\ntwo\nthree" {
		t.Fatalf("Data = %q", event.Data)
	}
}

func TestDecoderEmptyEventAndIgnoredMetadata(t *testing.T) {
	decoder := NewDecoder[string](strings.NewReader(
		"id: good\n"+
			"id: bad\x00id\n"+
			"retry: nope\n"+
			"unknown: value\n"+
			"data:\n\n",
	), String)
	event, err := decoder.Next()
	if err != nil {
		t.Fatalf("Next() error = %v", err)
	}
	if event.Data != "" || event.ID != "good" || event.Retry != 0 {
		t.Fatalf("Next() = %+v", event)
	}
}

func TestDecoderJSON(t *testing.T) {
	decoder := NewDecoder[struct {
		ID int `json:"id"`
	}](strings.NewReader(`data: {"id":7}`+"\n\n"), JSON[struct {
		ID int `json:"id"`
	}])
	event, err := decoder.Next()
	if err != nil {
		t.Fatalf("Next() error = %v", err)
	}
	if event.Data.ID != 7 {
		t.Fatalf("Data = %+v", event.Data)
	}
}

func TestDecoders(t *testing.T) {
	type label string
	type octets []byte

	text, err := Text[label]([]byte("hello"))
	if err != nil || text != "hello" {
		t.Fatalf("Text() = %q, %v", text, err)
	}
	raw, err := Raw[octets]([]byte{1, 2})
	if err != nil || len(raw) != 2 || raw[1] != 2 {
		t.Fatalf("Raw() = %v, %v", raw, err)
	}
	timestamp := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	parsed, err := Time([]byte(timestamp.Format(time.RFC3339)))
	if err != nil || !parsed.Equal(timestamp) {
		t.Fatalf("Time() = %v, %v", parsed, err)
	}
	if _, err := Time([]byte("not-a-time")); err == nil {
		t.Fatal("Time() error = nil")
	}
	pointer, err := Ptr(String)([]byte("hello"))
	if err != nil || pointer == nil || *pointer != "hello" {
		t.Fatalf("Ptr(String)() = %v, %v", pointer, err)
	}
	boom := errors.New("boom")
	_, err = Ptr(func([]byte) (int, error) { return 0, boom })(nil)
	if !errors.Is(err, boom) {
		t.Fatalf("Ptr() error = %v", err)
	}
}

func TestDecoderDecodeError(t *testing.T) {
	decoder := NewDecoder[int](strings.NewReader("data: not-a-number\n\n"), func([]byte) (int, error) {
		return 0, errors.New("bad number")
	})
	_, err := decoder.Next()
	var decodeErr *DecodeError
	if !errors.As(err, &decodeErr) || !strings.Contains(err.Error(), "bad number") {
		t.Fatalf("Next() error = %v", err)
	}
	sentinel := errors.New("sentinel")
	if !errors.Is(&DecodeError{Err: sentinel}, sentinel) {
		t.Fatal("DecodeError does not unwrap")
	}
}

func TestDecodeBytesAndJSONError(t *testing.T) {
	decoder := NewDecoder[[]byte](strings.NewReader("data: raw\n\n"), Bytes)
	event, err := decoder.Next()
	if err != nil {
		t.Fatalf("Next() error = %v", err)
	}
	if string(event.Data) != "raw" {
		t.Fatalf("Data = %q", event.Data)
	}

	invalid := NewDecoder[struct{}](strings.NewReader("data: nope\n\n"), JSON[struct{}])
	if _, err := invalid.Next(); err == nil {
		t.Fatal("JSON() error = nil")
	}
}

func TestDecoderBoundsEventSize(t *testing.T) {
	decoder := NewDecoder[string](strings.NewReader("data: "+strings.Repeat("x", maxEventBytes)+"\n\n"), String)
	_, err := decoder.Next()
	var decodeErr *DecodeError
	if !errors.As(err, &decodeErr) || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("Next() error = %v", err)
	}
}

func TestDecoderPanics(t *testing.T) {
	for name, fn := range map[string]func(){
		"nil reader": func() { NewDecoder[string](nil, String) },
		"nil decode": func() { NewDecoder[string](strings.NewReader(""), nil) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("expected panic")
				}
			}()
			fn()
		})
	}
}

func TestDecoderBoundedManyDataLines(t *testing.T) {
	const lines = 50_000
	var source strings.Builder
	for range lines {
		source.WriteString("data:\n")
	}
	source.WriteString("\n")
	decoder := NewDecoder[string](strings.NewReader(source.String()), String)
	event, err := decoder.Next()
	if err != nil {
		t.Fatalf("Next() error = %v", err)
	}
	if event.Name != "message" || len(event.Data) != lines-1 {
		t.Fatalf("event = %+v", event)
	}
}

func TestDecoderTruncatedEventKeepsLastID(t *testing.T) {
	decoder := NewDecoder[string](strings.NewReader("id: 1\ndata: one\n\nid: 9\ndata: part"), String)
	if _, err := decoder.Next(); err != nil {
		t.Fatalf("Next() error = %v", err)
	}
	if decoder.LastEventID() != "1" {
		t.Fatalf("LastEventID() = %q", decoder.LastEventID())
	}
	if _, err := decoder.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("Next() error = %v, want EOF", err)
	}
	if decoder.LastEventID() != "1" {
		t.Fatalf("truncated id advanced LastEventID to %q", decoder.LastEventID())
	}
}

func TestDecoderCommitOnEmptyBlock(t *testing.T) {
	decoder := NewDecoder[string](strings.NewReader("id: 7\n\n"), String)
	if _, err := decoder.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("Next() error = %v", err)
	}
	if decoder.LastEventID() != "7" {
		t.Fatalf("LastEventID() = %q", decoder.LastEventID())
	}
}

func TestStreamPreservesLastEventIDAcrossReconnect(t *testing.T) {
	var requestedLeft []string
	calls := 0
	stream := NewStream(context.Background(), testStream("id: 5\ndata: one\n\n"), StreamConfig[string]{
		Decode: String,
		Retry:  time.Millisecond,
		Reconnect: func(_ context.Context, lastEventID string) (*zhclient.Stream, error) {
			calls++
			requestedLeft = append(requestedLeft, lastEventID)
			if calls == 1 {
				return testStream("data: two\n\n"), nil
			}
			return nil, errors.New("stop")
		},
	})
	defer func() { _ = stream.Close() }()

	first, err := stream.Next()
	if err != nil || first.ID != "5" {
		t.Fatalf("first event = %+v, %v", first, err)
	}
	second, err := stream.Next()
	if err != nil || second.ID != "5" || second.Data != "two" {
		t.Fatalf("second event = %+v, %v", second, err)
	}
	if _, err := stream.Next(); err == nil || err.Error() != "stop" {
		t.Fatalf("Next() error = %v", err)
	}
	if len(requestedLeft) != 2 || requestedLeft[0] != "5" || requestedLeft[1] != "5" {
		t.Fatalf("Last-Event-ID values = %v", requestedLeft)
	}
}

func TestStreamStopsOnNoContent(t *testing.T) {
	reconnects := 0
	stream := NewStream(context.Background(), &zhclient.Stream{
		StatusCode: http.StatusNoContent,
	}, StreamConfig[string]{
		Decode: String,
		Reconnect: func(context.Context, string) (*zhclient.Stream, error) {
			reconnects++
			return testStream("data: never\n\n"), nil
		},
	})
	defer func() { _ = stream.Close() }()
	if _, err := stream.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("Next() error = %v, want EOF", err)
	}
	if _, err := stream.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("second Next() error = %v, want EOF", err)
	}
	if stream.LastEventID() != "" {
		t.Fatalf("LastEventID() = %q", stream.LastEventID())
	}
	if reconnects != 0 {
		t.Fatalf("reconnected %d times after 204", reconnects)
	}
}

func TestStreamRejectsWrongContentType(t *testing.T) {
	reconnects := 0
	stream := NewStream(context.Background(), &zhclient.Stream{
		StatusCode:  http.StatusOK,
		ContentType: "text/html",
		Body:        io.NopCloser(strings.NewReader("<html>login</html>")),
	}, StreamConfig[string]{
		Decode: String,
		Reconnect: func(context.Context, string) (*zhclient.Stream, error) {
			reconnects++
			return testStream("data: never\n\n"), nil
		},
	})
	defer func() { _ = stream.Close() }()
	for range 2 {
		if _, err := stream.Next(); err == nil || !strings.Contains(err.Error(), "not text/event-stream") {
			t.Fatalf("Next() error = %v", err)
		}
	}
	if reconnects != 0 {
		t.Fatalf("reconnected %d times after content type mismatch", reconnects)
	}
}

func TestStreamReconnectNoContent(t *testing.T) {
	reconnects := 0
	stream := NewStream(context.Background(), testStream(""), StreamConfig[string]{
		Decode: String,
		Retry:  time.Millisecond,
		Reconnect: func(context.Context, string) (*zhclient.Stream, error) {
			reconnects++
			return &zhclient.Stream{
				StatusCode: http.StatusNoContent,
			}, nil
		},
	})
	defer func() { _ = stream.Close() }()
	if _, err := stream.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("Next() error = %v, want EOF", err)
	}
	if _, err := stream.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("second Next() error = %v, want EOF", err)
	}
	if reconnects != 1 {
		t.Fatalf("reconnected %d times", reconnects)
	}
}

func TestStreamUsesRetryFromIncompleteBlock(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	reconnects := 0
	stream := NewStream(ctx, testStream("retry: 60000\n\n"), StreamConfig[string]{
		Decode: String,
		Retry:  time.Millisecond,
		Reconnect: func(context.Context, string) (*zhclient.Stream, error) {
			reconnects++
			return nil, errors.New("reconnect should not run")
		},
	})
	defer func() { _ = stream.Close() }()
	if _, err := stream.Next(); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Next() error = %v", err)
	}
	if reconnects != 0 {
		t.Fatalf("reconnected %d times before the server delay elapsed", reconnects)
	}
}

func TestStreamHonorsZeroRetry(t *testing.T) {
	reconnects := 0
	stream := NewStream(context.Background(), testStream("retry: 0\n\n"), StreamConfig[string]{
		Decode: String,
		Retry:  time.Hour,
		Reconnect: func(context.Context, string) (*zhclient.Stream, error) {
			reconnects++
			return nil, errors.New("stop")
		},
	})
	defer func() { _ = stream.Close() }()
	start := time.Now()
	if _, err := stream.Next(); err == nil || err.Error() != "stop" {
		t.Fatalf("Next() error = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("retry: 0 waited %v", elapsed)
	}
	if reconnects != 1 {
		t.Fatalf("reconnected %d times", reconnects)
	}
}

func TestStreamReconnects(t *testing.T) {
	calls := 0
	var lastIDs []string
	stream := NewStream(context.Background(), testStream("id: 1\ndata: one\n\n"), StreamConfig[string]{
		Decode: String,
		Retry:  time.Millisecond,
		Reconnect: func(_ context.Context, lastEventID string) (*zhclient.Stream, error) {
			calls++
			lastIDs = append(lastIDs, lastEventID)
			if calls == 1 {
				return testStream("id: 2\ndata: two\n\n"), nil
			}
			return nil, errors.New("reconnect failed")
		},
	})
	defer func() { _ = stream.Close() }()

	event, err := stream.Next()
	if err != nil || event.Data != "one" || event.ID != "1" {
		t.Fatalf("Next() = %+v, %v", event, err)
	}
	event, err = stream.Next()
	if err != nil || event.Data != "two" || event.ID != "2" {
		t.Fatalf("Next() = %+v, %v", event, err)
	}
	if stream.LastEventID() != "2" {
		t.Fatalf("LastEventID() = %q", stream.LastEventID())
	}
	if _, err := stream.Next(); err == nil || err.Error() != "reconnect failed" {
		t.Fatalf("Next() error = %v", err)
	}
	if len(lastIDs) != 2 || lastIDs[0] != "1" || lastIDs[1] != "2" {
		t.Fatalf("Last-Event-ID values = %v", lastIDs)
	}
}

func TestStreamDoesNotReconnectAfterDecodeError(t *testing.T) {
	reconnects := 0
	stream := NewStream(context.Background(), testStream("data: bad\n\n"), StreamConfig[int]{
		Decode: func([]byte) (int, error) { return 0, errors.New("bad") },
		Reconnect: func(context.Context, string) (*zhclient.Stream, error) {
			reconnects++
			return testStream(""), nil
		},
	})
	defer func() { _ = stream.Close() }()

	_, err := stream.Next()
	if _, ok := errors.AsType[*DecodeError](err); !ok {
		t.Fatalf("Next() error = %v", err)
	}
	if reconnects != 0 {
		t.Fatalf("reconnected %d times", reconnects)
	}
}

func TestStreamContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stream := NewStream(ctx, testStream(""), StreamConfig[string]{
		Decode: String,
		Retry:  time.Hour,
		Reconnect: func(context.Context, string) (*zhclient.Stream, error) {
			t.Fatal("reconnect should not run")
			return nil, nil
		},
	})
	defer func() { _ = stream.Close() }()

	go func() {
		time.Sleep(10 * time.Millisecond)
		cancel()
	}()
	_, err := stream.Next()
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Next() error = %v", err)
	}
}

type blockingReadCloser struct {
	closed chan struct{}
}

func (r *blockingReadCloser) Read([]byte) (int, error) {
	<-r.closed
	return 0, io.EOF
}

func (r *blockingReadCloser) Close() error {
	select {
	case <-r.closed:
	default:
		close(r.closed)
	}
	return nil
}

func TestStreamCloseDuringReadDoesNotReconnect(t *testing.T) {
	body := &blockingReadCloser{closed: make(chan struct{})}
	var reconnects atomic.Int32
	stream := NewStream(context.Background(), &zhclient.Stream{
		StatusCode:  http.StatusOK,
		ContentType: "text/event-stream",
		Body:        body,
	}, StreamConfig[string]{
		Decode: String,
		Retry:  time.Millisecond,
		Reconnect: func(context.Context, string) (*zhclient.Stream, error) {
			reconnects.Add(1)
			return testStream("data: after\n\n"), nil
		},
	})

	errCh := make(chan error, 1)
	go func() {
		_, err := stream.Next()
		errCh <- err
	}()
	time.Sleep(10 * time.Millisecond)
	if err := stream.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	select {
	case err := <-errCh:
		if !errors.Is(err, ErrClosed) {
			t.Fatalf("Next() error = %v, want ErrClosed", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Next() did not stop after Close()")
	}
	if got := reconnects.Load(); got != 0 {
		t.Errorf("reconnects = %d, want 0", got)
	}
}

func TestStreamClose(t *testing.T) {
	body := &closeRecorder{Reader: strings.NewReader("")}
	stream := NewStream(context.Background(), &zhclient.Stream{Body: body}, StreamConfig[string]{
		Decode: String,
	})
	if stream.Response() == nil {
		t.Fatal("Response() = nil")
	}
	if err := stream.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if !body.closed {
		t.Fatal("body was not closed")
	}
	if _, err := stream.Next(); !errors.Is(err, ErrClosed) {
		t.Fatalf("Next() error = %v", err)
	}
	if err := stream.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}
}

func TestStreamEmptyReconnect(t *testing.T) {
	stream := NewStream(context.Background(), testStream(""), StreamConfig[string]{
		Decode: String,
		Retry:  time.Millisecond,
		Reconnect: func(context.Context, string) (*zhclient.Stream, error) {
			return nil, nil
		},
	})
	defer func() { _ = stream.Close() }()
	if _, err := stream.Next(); err == nil || !strings.Contains(err.Error(), "empty stream") {
		t.Fatalf("Next() error = %v", err)
	}
}

func TestStreamEvents(t *testing.T) {
	body := &closeRecorder{Reader: strings.NewReader("data: one\n\ndata: two\n\n")}
	stream := NewStream(context.Background(), &zhclient.Stream{Body: body}, StreamConfig[string]{
		Decode: String,
	})
	var values []string
	for event, err := range stream.Events() {
		if err != nil {
			t.Fatalf("Events() error = %v", err)
		}
		values = append(values, event.Data)
	}
	if len(values) != 2 || values[0] != "one" || values[1] != "two" {
		t.Fatalf("events = %v", values)
	}
	if !body.closed {
		t.Fatal("body was not closed")
	}
}

func TestStreamEventsStopsOnError(t *testing.T) {
	boom := errors.New("boom")
	stream := NewStream(context.Background(), testStream("data: one\n\n"), StreamConfig[string]{
		Decode: String,
		Reconnect: func(context.Context, string) (*zhclient.Stream, error) {
			return nil, boom
		},
		Retry: time.Millisecond,
	})
	var got error
	for _, err := range stream.Events() {
		got = err
	}
	if !errors.Is(got, boom) {
		t.Fatalf("Events() error = %v", got)
	}
}

func TestNewStreamRejectsNilBody(t *testing.T) {
	stream := NewStream(context.Background(), &zhclient.Stream{
		StatusCode:  http.StatusOK,
		ContentType: "text/event-stream",
	}, StreamConfig[string]{Decode: String})
	if _, err := stream.Next(); err == nil {
		t.Fatal("Next() error = nil")
	}
}

func TestStreamPanics(t *testing.T) {
	tests := map[string]func(){
		"nil context": func() {
			//nolint:staticcheck // nil context is the case under test
			NewStream[string](nil, testStream(""), StreamConfig[string]{Decode: String})
		},
		"nil stream": func() { NewStream(context.Background(), nil, StreamConfig[string]{Decode: String}) },
		"nil decode": func() { NewStream(context.Background(), testStream(""), StreamConfig[string]{}) },
	}
	for name, fn := range tests {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("expected panic")
				}
			}()
			fn()
		})
	}
}
