package sse

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

// Connection represents an active Server-Sent Events connection.
// Users can implement this interface with their own SSE library, or use
// the built-in SSE implementation.
type Connection interface {
	// Send writes an event to the client.
	// Returns error if the connection is closed or write fails.
	Send(event Event) error

	// SendComment sends a comment (heartbeat/keepalive).
	// Comments are ignored by the client but keep connections alive through proxies.
	SendComment(comment string) error

	// Close signals the SSE connection is done.
	// No further events should be sent after Close.
	Close() error

	// SetRetry sets the default reconnection time for this connection.
	// Affects subsequent events without explicit Retry value.
	SetRetry(d time.Duration) error

	// Done returns a channel that is closed when the connection is closed,
	// including a close initiated by the server, a hub, or the client
	// disconnecting. Handlers should select on it instead of only
	// r.Context().Done(), which is not cancelled by a hub-initiated close.
	Done() <-chan struct{}
}

// Event represents a single SSE event
type Event struct {
	ID    string
	Name  string
	Data  []byte
	Retry time.Duration
}

// Ensure SSE implements Connection
var _ Connection = (*SSE)(nil)

// deadlineOwner identifies which write path armed the current write deadline.
// A deadline is shared by the response writer, so a path may only clear a
// deadline it owns.
type deadlineOwner uint8

const (
	deadlineOwnerNone deadlineOwner = iota
	deadlineOwnerDefault
	deadlineOwnerExplicit
	deadlineOwnerClose
)

// SSE is the built-in SSE implementation using Go's standard library.
type SSE struct {
	w         http.ResponseWriter
	flusher   http.Flusher
	ctx       context.Context
	cancel    context.CancelFunc
	closed    chan struct{}
	done      chan struct{} // Closed when monitor goroutine exits
	closeOnce sync.Once
	mu        sync.Mutex
	retry     time.Duration

	// writeToken serializes writes with a timeout. A stalled client can hold
	// only one sender for at most writeTimeout; other senders give up instead
	// of blocking behind it. Close takes the token to wait out an in-flight
	// write after setting an immediate deadline.
	writeToken   chan struct{}
	writeTimeout time.Duration
	writeInit    sync.Once

	// writing reports whether a sender currently holds the write token and is
	// writing. deadlineOwner records which path armed the writer's deadline.
	// Both are guarded by mu so deadline changes are ordered with writes and
	// with SetWriteTimeout.
	writing       bool
	deadlineOwner deadlineOwner

	// closing is set by Close before it waits for the write token. A sender
	// that acquires the token after Close starts gives it back instead of
	// writing while the handler is returning.
	closing bool
}

// lineEndingReplacer normalizes CR, LF, and CRLF to LF for SSE spec compliance.
// The SSE spec allows lines to be terminated by CRLF, LF, or bare CR.
var lineEndingReplacer = strings.NewReplacer("\r\n", "\n", "\r", "\n")

func normalizeLineEndings(s string) string {
	return lineEndingReplacer.Replace(s)
}

// setupResponse prepares the response for SSE streaming.
// This is a helper shared between New and NewWriter.
//
// The response is not committed here: headers are sent by the first event.
// Writers that expose HeaderWritten, such as zerohttp's response writer, are
// checked so a response that was already committed is rejected. A plain
// http.ResponseWriter does not expose that state.
func setupResponse(w http.ResponseWriter) (http.Flusher, error) {
	if hw, ok := w.(interface{ HeaderWritten() bool }); ok && hw.HeaderWritten() {
		return nil, fmt.Errorf("sse: response headers already sent")
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil, fmt.Errorf("sse: streaming not supported (ResponseWriter type: %T)", w)
	}

	w.Header().Set(httpx.HeaderContentType, httpx.MIMETextEventStream)
	w.Header().Set(httpx.HeaderCacheControl, httpx.CacheControlNoCache)

	return flusher, nil
}

// New creates a new SSE connection using stdlib.
// This sets the appropriate headers and prepares the connection for streaming.
func New(w http.ResponseWriter, r *http.Request) (*SSE, error) {
	flusher, err := setupResponse(w)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithCancel(r.Context())

	stream := &SSE{
		w:            w,
		flusher:      flusher,
		ctx:          ctx,
		cancel:       cancel,
		closed:       make(chan struct{}),
		done:         make(chan struct{}),
		writeToken:   make(chan struct{}, 1),
		writeTimeout: DefaultWriteTimeout,
	}
	stream.writeToken <- struct{}{}

	// Monitor context cancellation
	go func() {
		defer close(stream.done) // Signal goroutine exit
		select {
		case <-ctx.Done():
			_ = stream.Close()
		case <-stream.closed:
		}
	}()

	return stream, nil
}

// Send writes an event to the client. Writes are bounded by the connection's
// write timeout so a client that stops reading cannot hold the stream forever.
func (s *SSE) Send(event Event) error {
	s.ensureWriteToken()
	if !s.acquireWrite(s.currentWriteTimeout()) {
		return fmt.Errorf("sse: write timed out")
	}
	defer s.endWrite()

	s.mu.Lock()
	_ = s.beginWriteLocked(s.writeTimeout, deadlineOwnerDefault)
	s.mu.Unlock()
	return s.sendNow(event)
}

// SendWithTimeout writes an event with an explicit write deadline. It is used
// by broadcasters that apply their own per-connection timeout. Unlike Send, it
// returns an error when the response writer cannot set a deadline, so a replay
// can fail closed instead of streaming to a stalled client.
func (s *SSE) SendWithTimeout(event Event, timeout time.Duration) error {
	s.ensureWriteToken()
	if !s.acquireWrite(timeout) {
		return fmt.Errorf("sse: write timed out")
	}
	defer s.endWrite()

	s.mu.Lock()
	err := s.beginWriteLocked(timeout, deadlineOwnerExplicit)
	s.mu.Unlock()
	if err != nil {
		return fmt.Errorf("sse: set write deadline: %w", err)
	}
	return s.sendNow(event)
}

// SetWriteTimeout sets the write deadline used by Send and SendComment. A
// non-positive value disables the deadline and clears a default deadline that
// is no longer in use, so later sends are not cut off by the previous timeout.
// A deadline owned by an in-flight explicit send or by Close is left in place.
func (s *SSE) SetWriteTimeout(timeout time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writeTimeout = timeout
	if timeout <= 0 && !s.writing && s.deadlineOwner == deadlineOwnerDefault {
		s.clearWriteDeadlineLocked()
	}
}

// sendWithWriteTimeout writes an event with an explicit deadline. It is used
// by the hub to apply its own per-connection timeout and never owns the
// connection's default deadline.
func (s *SSE) sendWithWriteTimeout(event Event, timeout time.Duration) error {
	s.ensureWriteToken()
	if !s.acquireWrite(timeout) {
		return fmt.Errorf("sse: write timed out")
	}
	defer s.endWrite()

	s.mu.Lock()
	_ = s.beginWriteLocked(timeout, deadlineOwnerExplicit)
	s.mu.Unlock()
	return s.sendNow(event)
}

func (s *SSE) sendNow(event Event) error {
	select {
	case <-s.closed:
		return fmt.Errorf("sse: connection closed")
	case <-s.ctx.Done():
		return fmt.Errorf("sse: context cancelled")
	default:
	}

	s.mu.Lock()
	retry := s.retry
	s.mu.Unlock()

	payload, err := formatEvent(event, retry)
	if err != nil {
		return err
	}

	_, err = io.WriteString(s.w, payload)
	if err != nil {
		return fmt.Errorf("sse: write error: %w", err)
	}

	s.flusher.Flush()
	return nil
}

// SendComment sends a comment (heartbeat/keepalive).
func (s *SSE) SendComment(comment string) error {
	s.ensureWriteToken()
	if !s.acquireWrite(s.currentWriteTimeout()) {
		return fmt.Errorf("sse: write timed out")
	}
	defer s.endWrite()

	s.mu.Lock()
	_ = s.beginWriteLocked(s.writeTimeout, deadlineOwnerDefault)
	s.mu.Unlock()
	return s.sendCommentNow(comment)
}

func (s *SSE) currentWriteTimeout() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeTimeout
}

// sendCommentWithWriteTimeout is SendComment with an explicit write deadline.
// Heartbeats take the same write token as events, so a stalled heartbeat cannot
// hold the stream lock and delay hub broadcasts indefinitely.
func (s *SSE) sendCommentWithWriteTimeout(comment string, timeout time.Duration) error {
	s.ensureWriteToken()
	if !s.acquireWrite(timeout) {
		return fmt.Errorf("sse: write timed out")
	}
	defer s.endWrite()

	s.mu.Lock()
	_ = s.beginWriteLocked(timeout, deadlineOwnerExplicit)
	s.mu.Unlock()
	return s.sendCommentNow(comment)
}

func (s *SSE) sendCommentNow(comment string) error {
	select {
	case <-s.closed:
		return fmt.Errorf("sse: connection closed")
	case <-s.ctx.Done():
		return fmt.Errorf("sse: context cancelled")
	default:
	}

	// Comments start with colon
	_, err := io.WriteString(s.w, formatComment(comment))
	if err != nil {
		return fmt.Errorf("sse: write error: %w", err)
	}

	s.flusher.Flush()
	return nil
}

// ensureWriteToken initializes the write serialization state for an SSE value
// that was not created by New. New initializes it eagerly; this keeps a
// zero-constructed value from blocking forever on a nil channel. A zero
// write timeout keeps the historical unbounded Send behavior.
func (s *SSE) ensureWriteToken() {
	s.writeInit.Do(func() {
		if s.writeToken == nil {
			s.writeToken = make(chan struct{}, 1)
			s.writeToken <- struct{}{}
		}
	})
}

// acquireWrite takes the single write token, waiting at most timeout. A
// non-positive timeout waits until the token is free or the connection closes.
func (s *SSE) acquireWrite(timeout time.Duration) bool {
	if !s.waitWriteToken(timeout) {
		return false
	}
	s.mu.Lock()
	closing := s.closing
	s.mu.Unlock()
	if closing {
		s.releaseWrite()
		return false
	}
	return true
}

func (s *SSE) waitWriteToken(timeout time.Duration) bool {
	if timeout <= 0 {
		select {
		case <-s.writeToken:
			return true
		case <-s.closed:
			return false
		case <-s.ctx.Done():
			return false
		}
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-s.writeToken:
		return true
	case <-s.closed:
		return false
	case <-s.ctx.Done():
		return false
	case <-timer.C:
		return false
	}
}

func (s *SSE) releaseWrite() {
	s.writeToken <- struct{}{}
}

// beginWriteLocked marks a send as active and prepares its deadline. Close's
// abort deadline is never replaced, and an unbounded send clears a stale
// deadline left by an earlier send now that it owns the write token. Caller
// holds s.mu.
func (s *SSE) beginWriteLocked(timeout time.Duration, owner deadlineOwner) error {
	s.writing = true
	if s.closing {
		return nil
	}
	if timeout <= 0 {
		s.clearStaleDeadlineLocked()
		return nil
	}
	return s.armWriteDeadlineLocked(timeout, owner)
}

// armWriteDeadlineLocked arms a deadline owned by owner. Caller holds s.mu.
func (s *SSE) armWriteDeadlineLocked(timeout time.Duration, owner deadlineOwner) error {
	rc := http.NewResponseController(s.w)
	if err := rc.SetWriteDeadline(time.Now().Add(timeout)); err != nil {
		return err
	}
	s.deadlineOwner = owner
	return nil
}

// clearStaleDeadlineLocked clears a deadline left by an earlier send. Caller
// holds s.mu and the write token, so no other send depends on it.
func (s *SSE) clearStaleDeadlineLocked() {
	switch s.deadlineOwner {
	case deadlineOwnerDefault, deadlineOwnerExplicit:
		s.clearWriteDeadlineLocked()
	}
}

// clearWriteDeadlineLocked clears the writer's deadline. Caller holds s.mu.
func (s *SSE) clearWriteDeadlineLocked() {
	rc := http.NewResponseController(s.w)
	_ = rc.SetWriteDeadline(time.Time{})
	s.deadlineOwner = deadlineOwnerNone
}

// endWrite marks the in-flight send finished and releases the write token.
func (s *SSE) endWrite() {
	s.mu.Lock()
	s.writing = false
	s.mu.Unlock()
	s.releaseWrite()
}

// Done returns a channel that is closed when the connection is closed.
// It is closed by Close, including a close initiated by a hub after a failed
// broadcast, and when the request context is cancelled.
func (s *SSE) Done() <-chan struct{} {
	return s.closed
}

// Close signals the SSE connection is done. It waits for an in-flight send to
// finish, aborting a write blocked on a stalled client by setting an immediate
// write deadline. Waiting is required: net/http finishes the response as soon
// as the handler returns, so a hub delivery goroutine still writing to the
// response writer would race with net/http and can crash the process.
func (s *SSE) Close() error {
	s.closeOnce.Do(func() {
		s.ensureWriteToken()

		rc := http.NewResponseController(s.w)
		s.mu.Lock()
		s.closing = true
		// Abort a blocked write so it releases the write token. Writers that
		// do not support deadlines may delay Close until the write returns.
		_ = rc.SetWriteDeadline(time.Now())
		s.deadlineOwner = deadlineOwnerClose
		s.mu.Unlock()

		// Wait for an in-flight write to finish before closing the connection.
		// net/http finishes the response as soon as the handler returns, so a
		// hub delivery goroutine still writing to the response writer would
		// race with net/http and can crash the process. The immediate deadline
		// bounds the wait.
		<-s.writeToken

		s.mu.Lock()
		close(s.closed)
		s.cancel()
		// Restore the deadline for net/http's final flush. The write token is
		// consumed, and acquireWrite rejects later senders.
		_ = rc.SetWriteDeadline(time.Time{})
		s.deadlineOwner = deadlineOwnerNone
		s.mu.Unlock()
	})
	return nil
}

// WaitDone blocks until the monitor goroutine exits.
// This is primarily used for testing to verify goroutine cleanup.
func (s *SSE) WaitDone() {
	<-s.done
}

// SetRetry sets the default reconnection time for this connection.
func (s *SSE) SetRetry(d time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.retry = d
	return nil
}

// IsClientDisconnected checks if the client has disconnected.
// This checks if the request context is done.
func IsClientDisconnected(r *http.Request) bool {
	select {
	case <-r.Context().Done():
		return true
	default:
		return false
	}
}
