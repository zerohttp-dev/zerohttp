package timeout

import (
	"bufio"
	"context"
	"errors"
	"io"
	"maps"
	"math"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/log"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

// ErrTimeoutWrite is returned when the timeout middleware fails to write response data.
var ErrTimeoutWrite = errors.New("zerohttp: timeout middleware write failed")

// New creates a timeout middleware with the provided configuration that enforces request timeouts by canceling the context
// after a specified duration. When the timeout is exceeded, it returns an HTTP 504
// Gateway Timeout response to the client.
//
// Important: Your handler must monitor the ctx.Done() channel to detect when the
// context deadline has been reached. If you don't check this channel and return
// appropriately, the timeout mechanism will be ineffective and the request will
// continue processing beyond the intended timeout period.
//
// Response data is buffered up to Config.MaxBufferSize so a timeout can still
// replace the response with the configured status. Once the buffer overflows or
// the handler flushes, the response is committed and a later timeout cannot
// append another response.
//
// New panics when Duration is not positive or StatusCode is outside the
// 400-599 range.
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("timeout.New", cfg); ok {
		c = user.withDefaults()
	}
	validateConfig(c)
	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "timeout")

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			reg := metrics.SafeRegistry(metrics.GetRegistry(r.Context()))

			// Use a stoppable timer rather than context.WithTimeout so a
			// successful Hijack can end the request deadline without canceling
			// the handler's context.
			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			var timedOut atomic.Bool
			timer := time.AfterFunc(c.Duration, func() {
				timedOut.Store(true)
				cancel()
			})
			defer timer.Stop()

			done := make(chan struct{})
			panicChan := make(chan any)
			stop := make(chan struct{})
			defer close(stop)

			tw := newTimeoutWriter(w, r, timer, *c.MaxBufferSize)

			go func() {
				defer func() {
					if p := recover(); p != nil {
						select {
						case panicChan <- p:
						case <-stop:
							// The middleware already returned, so there is no
							// caller left to re-panic to. Report the panic
							// instead of silently swallowing it.
							if p != http.ErrAbortHandler { //nolint:errorlint // panic sentinel, not a wrapped error
								log.FromContext(r.Context()).ErrorContext(r.Context(), "timeout: handler panicked after the timeout response",
									"panic", p,
									"method", r.Method,
									"path", r.URL.Path,
								)
							}
						}
					}
				}()
				next.ServeHTTP(tw, r.WithContext(ctx))
				close(done)
			}()

			select {
			case p := <-panicChan:
				panic(p)
			case <-done:
				tw.mu.Lock()
				defer tw.mu.Unlock()

				if tw.Hijacked {
					return
				}

				// A handler that gave up because of the deadline without
				// producing a response must not turn into an empty 200.
				if timedOut.Load() && !tw.hasResponseLocked() {
					tw.err = ErrTimeoutWrite
					metrics.CounterInc(r.Context(), reg.Counter("timeout_requests_total"))
					renderTimeout(w, r, c)
					return
				}

				tw.flushBufferedLocked()
			case <-ctx.Done():
				tw.mu.Lock()
				defer tw.mu.Unlock()

				if tw.Hijacked {
					return
				}

				tw.err = ErrTimeoutWrite

				// If the handler completed at the same moment as the deadline,
				// prefer its response over the timeout.
				select {
				case <-done:
					if tw.hasResponseLocked() {
						tw.flushBufferedLocked()
						return
					}
				default:
				}

				if !timedOut.Load() {
					// The caller canceled the request. The handler may still be
					// running, but its writes now fail fast.
					return
				}

				metrics.CounterInc(r.Context(), reg.Counter("timeout_requests_total"))

				// A response that already reached the client cannot be
				// replaced, and appending a 504 would corrupt the stream.
				if tw.HeaderWritten {
					return
				}

				renderTimeout(w, r, c)
			}
		})
	}
}

func renderTimeout(w http.ResponseWriter, r *http.Request, c Config) {
	if c.RetryAfter != nil && *c.RetryAfter > 0 {
		seconds := max(int(math.Ceil(c.RetryAfter.Seconds())), 1)
		w.Header().Set(httpx.HeaderRetryAfter, strconv.Itoa(seconds))
	}
	_ = problem.NewDetail(c.StatusCode, c.Message).RenderAuto(w, r) // Best effort - client may have disconnected
}

type timeoutWriter struct {
	*rwutil.ResponseBuffer
	h     http.Header
	req   *http.Request
	timer *time.Timer

	mu  sync.Mutex
	err error
}

func newTimeoutWriter(w http.ResponseWriter, r *http.Request, timer *time.Timer, maxBufferSize int64) *timeoutWriter {
	tw := &timeoutWriter{
		ResponseBuffer: rwutil.NewResponseBuffer(w, maxBufferSize),
		h:              make(http.Header),
		req:            r,
		timer:          timer,
	}
	tw.BeforeCommit = func() {
		maps.Copy(tw.ResponseWriter.Header(), tw.h)
	}
	return tw
}

var (
	_ http.ResponseWriter                       = (*timeoutWriter)(nil)
	_ http.Flusher                              = (*timeoutWriter)(nil)
	_ http.Hijacker                             = (*timeoutWriter)(nil)
	_ http.Pusher                               = (*timeoutWriter)(nil)
	_ io.ReaderFrom                             = (*timeoutWriter)(nil)
	_ interface{ Unwrap() http.ResponseWriter } = (*timeoutWriter)(nil)
)

func (tw *timeoutWriter) Header() http.Header {
	return tw.h
}

func (tw *timeoutWriter) Write(p []byte) (int, error) {
	tw.mu.Lock()
	defer tw.mu.Unlock()

	if tw.err != nil {
		return 0, tw.err
	}
	return tw.ResponseBuffer.Write(p)
}

// flushBufferedLocked commits the status, headers, and buffered body. The
// caller must hold tw.mu.
func (tw *timeoutWriter) flushBufferedLocked() {
	tw.Commit()
}

// hasResponseLocked reports whether the handler produced any part of a
// response. The caller must hold tw.mu.
func (tw *timeoutWriter) hasResponseLocked() bool {
	return tw.HasWritten || tw.Buf.Len() > 0
}

func (tw *timeoutWriter) WriteHeader(code int) {
	tw.mu.Lock()
	defer tw.mu.Unlock()

	if tw.err != nil {
		return
	}
	if rwutil.IsInformational(code) {
		// Informational responses never commit the final status, but a final
		// status that was already captured has priority over a late 1xx.
		if tw.HasWritten || tw.HeaderWritten || tw.Hijacked {
			return
		}
	}
	tw.ResponseBuffer.WriteHeader(code)
}

// Flush implements http.Flusher. Flushes buffered content to the underlying writer.
func (tw *timeoutWriter) Flush() {
	tw.mu.Lock()
	defer tw.mu.Unlock()

	if tw.err != nil || tw.Hijacked {
		return
	}

	tw.flushBufferedLocked()
	if f, ok := tw.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap returns the underlying ResponseWriter for http.ResponseController.
func (tw *timeoutWriter) Unwrap() http.ResponseWriter {
	return tw.ResponseWriter
}

// Hijack flushes the buffered response and hands the connection to the
// handler. Timeout enforcement stops after a successful hijack.
func (tw *timeoutWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	tw.mu.Lock()
	defer tw.mu.Unlock()

	if tw.err != nil {
		return nil, nil, tw.err
	}

	// Commit a response the handler already produced. A bare hijack, such as
	// a WebSocket upgrade, must not get a status line written before the
	// handler sends its own handshake.
	if tw.HasWritten || tw.Buf.Len() > 0 {
		tw.flushBufferedLocked()
	}

	conn, rw, err := tw.ResponseBuffer.Hijack()
	if err != nil {
		return nil, nil, err
	}
	if tw.timer != nil {
		tw.timer.Stop()
	}
	tw.err = ErrTimeoutWrite
	return conn, rw, nil
}

// Push implements http.Pusher.
func (tw *timeoutWriter) Push(target string, opts *http.PushOptions) error {
	if ps, ok := tw.ResponseWriter.(http.Pusher); ok {
		return ps.Push(target, opts)
	}
	return errors.New("timeout: underlying ResponseWriter does not support push")
}

// ReadFrom implements io.ReaderFrom through the buffered writer.
func (tw *timeoutWriter) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{tw}, r)
}
