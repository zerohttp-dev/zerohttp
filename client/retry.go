package client

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// RetryConfig configures opt-in request retries.
//
// Retries apply to idempotent methods, and to any method carrying an
// Idempotency-Key header, unless RetryNonIdempotent is set. Requests are
// retried on the listed status codes and on transport errors, with exponential
// backoff and full jitter. A Retry-After response header takes precedence.
type RetryConfig struct {
	// MaxAttempts is the total number of attempts, including the first. It
	// defaults to 3.
	MaxAttempts int
	// BaseDelay is the first backoff interval. It defaults to 100ms.
	BaseDelay time.Duration
	// MaxDelay caps the exponential backoff interval. It does not cap a
	// Retry-After delay.
	MaxDelay time.Duration
	// Statuses are status codes to retry. It defaults to 429, 502, 503, and
	// 504.
	Statuses []int
	// RetryNonIdempotent also retries POST and PATCH without an
	// Idempotency-Key header.
	RetryNonIdempotent bool
}

type retryPolicy struct {
	maxAttempts        int
	baseDelay          time.Duration
	maxDelay           time.Duration
	statuses           map[int]bool
	retryNonIdempotent bool
}

func newRetryPolicy(cfg RetryConfig) (*retryPolicy, error) {
	maxAttempts := cfg.MaxAttempts
	if maxAttempts == 0 {
		maxAttempts = 3
	}
	if maxAttempts < 1 {
		return nil, errors.New("client: retry max attempts must be at least 1")
	}

	baseDelay := cfg.BaseDelay
	if baseDelay <= 0 {
		baseDelay = 100 * time.Millisecond
	}
	maxDelay := cfg.MaxDelay
	if maxDelay <= 0 {
		maxDelay = 2 * time.Second
	}
	if maxDelay < baseDelay {
		maxDelay = baseDelay
	}

	statuses := cfg.Statuses
	if len(statuses) == 0 {
		statuses = []int{
			http.StatusTooManyRequests,
			http.StatusBadGateway,
			http.StatusServiceUnavailable,
			http.StatusGatewayTimeout,
		}
	}
	set := make(map[int]bool, len(statuses))
	for _, status := range statuses {
		set[status] = true
	}

	return &retryPolicy{
		maxAttempts:        maxAttempts,
		baseDelay:          baseDelay,
		maxDelay:           maxDelay,
		statuses:           set,
		retryNonIdempotent: cfg.RetryNonIdempotent,
	}, nil
}

func (p *retryPolicy) retryableStatus(status int, req Request) bool {
	return p.statuses[status] && p.idempotent(req)
}

func (p *retryPolicy) retryableError(err error, req Request) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if _, ok := errors.AsType[*nonRetryableError](err); ok {
		return false
	}

	return p.idempotent(req)
}

// nonRetryableError marks a failure that resending the request cannot fix,
// such as a request editor rejecting it or a token source failing. The
// original error remains available through errors.Is and errors.As.
type nonRetryableError struct {
	err error
}

func (e *nonRetryableError) Error() string { return e.err.Error() }
func (e *nonRetryableError) Unwrap() error { return e.err }

func nonRetryable(err error) error {
	if err == nil {
		return nil
	}
	return &nonRetryableError{err: err}
}

func (p *retryPolicy) idempotent(req Request) bool {
	if p.retryNonIdempotent || req.Header.Get("Idempotency-Key") != "" {
		return true
	}
	switch strings.ToUpper(req.Method) {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace, http.MethodPut, http.MethodDelete:
		return true
	default:
		return false
	}
}

func (p *retryPolicy) wait(ctx context.Context, attempt int, retryAfter time.Duration) error {
	delay := retryAfter
	if delay <= 0 {
		delay = p.backoff(attempt)
		if delay > 0 {
			delay = time.Duration(rand.Int64N(int64(delay)) + 1) //nolint:gosec // retry jitter does not require cryptographic randomness
		}
	}

	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (p *retryPolicy) backoff(attempt int) time.Duration {
	delay := p.baseDelay
	for range attempt {
		if delay >= p.maxDelay/2 {
			return p.maxDelay
		}
		delay *= 2
	}

	return min(delay, p.maxDelay)
}

func retryAfter(header http.Header) time.Duration {
	value := strings.TrimSpace(header.Get("Retry-After"))
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil {
		if seconds <= 0 || int64(seconds) > math.MaxInt64/int64(time.Second) {
			return 0
		}
		return time.Duration(seconds) * time.Second
	}
	when, err := http.ParseTime(value)
	if err != nil {
		return 0
	}
	delay := time.Until(when)
	if delay <= 0 {
		return 0
	}

	return delay
}
