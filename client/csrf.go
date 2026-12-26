package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
)

// CSRFConfig configures double-submit cookie CSRF protection.
//
// TokenPath is the endpoint that issues a CSRF token and, normally, the
// matching cookie. The token is read from the response header named by Header,
// or from a {"token":"..."} response body when the header is absent.
type CSRFConfig struct {
	// TokenPath is the endpoint that returns a CSRF token.
	TokenPath string
	// Header is the request header used to send the token. It defaults to
	// "X-CSRF-Token" and is also the response header inspected for rotation.
	Header string
	// SafeMethods lists methods that do not require a CSRF token. It defaults
	// to GET, HEAD, OPTIONS, and TRACE.
	SafeMethods []string
	// MaxRetries is how many times a request rejected for CSRF is retried
	// after refetching the token. It defaults to 2.
	MaxRetries int
}

const defaultCSRFHeader = "X-CSRF-Token"

// maxCSRFTokenBodyBytes bounds a token response body. It is independent of
// WithMaxErrorBytes, which only limits error bodies.
const maxCSRFTokenBodyBytes = 1 << 16

type csrfManager struct {
	client      *Client
	tokenPath   string
	headerName  string
	safeMethods map[string]bool
	maxRetries  int

	mu    sync.RWMutex
	token string

	fetchMu  sync.Mutex
	fetching *csrfCall
}

type csrfCall struct {
	done    chan struct{}
	err     error
	fetched bool
}

func newCSRFManager(c *Client, cfg CSRFConfig) (*csrfManager, error) {
	if cfg.TokenPath == "" {
		return nil, errors.New("client: CSRF token path is required")
	}
	if !strings.HasPrefix(cfg.TokenPath, "/") {
		return nil, fmt.Errorf("client: CSRF token path %q must start with /", cfg.TokenPath)
	}

	header := cfg.Header
	if header == "" {
		header = defaultCSRFHeader
	}
	if strings.ContainsAny(header, " \t\r\n:") {
		return nil, fmt.Errorf("client: invalid CSRF header name %q", header)
	}

	safeMethods := cfg.SafeMethods
	if len(safeMethods) == 0 {
		safeMethods = []string{
			http.MethodGet,
			http.MethodHead,
			http.MethodOptions,
			http.MethodTrace,
		}
	}
	safe := make(map[string]bool, len(safeMethods))
	for _, method := range safeMethods {
		safe[strings.ToUpper(method)] = true
	}

	maxRetries := cfg.MaxRetries
	if maxRetries == 0 {
		maxRetries = 2
	}
	if maxRetries < 0 {
		return nil, errors.New("client: CSRF max retries cannot be negative")
	}

	return &csrfManager{
		client:      c,
		tokenPath:   cfg.TokenPath,
		headerName:  header,
		safeMethods: safe,
		maxRetries:  maxRetries,
	}, nil
}

func (m *csrfManager) isSafe(method string) bool {
	return m.safeMethods[strings.ToUpper(method)]
}

func (m *csrfManager) tokenValue() string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.token
}

func (m *csrfManager) setToken(token string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.token = token
}

func (m *csrfManager) observe(header http.Header) {
	if token := header.Get(m.headerName); token != "" {
		m.setToken(token)
	}
}

// ensure returns the current token, fetching one if needed. baseURL overrides
// the client base URL for the token request.
func (m *csrfManager) ensure(ctx context.Context, baseURL string) error {
	if m.tokenValue() != "" {
		return nil
	}

	return m.fetch(ctx, false, baseURL)
}

// fetch fetches a token. When force is false, an already known token wins.
// Concurrent calls share one in-flight request. baseURL overrides the client
// base URL for the token request.
func (m *csrfManager) fetch(ctx context.Context, force bool, baseURL string) error {
	for {
		m.fetchMu.Lock()
		if m.fetching != nil {
			call := m.fetching
			m.fetchMu.Unlock()
			select {
			case <-call.done:
				if call.err != nil {
					if errors.Is(call.err, context.Canceled) || errors.Is(call.err, context.DeadlineExceeded) {
						// The initiating request's context ended. Retry with our
						// own context rather than failing every waiter.
						continue
					}
					return call.err
				}
				if !force || call.fetched {
					return nil
				}
				// A non-forced fetch found an existing token. A forced caller
				// needs a fresh one, so start its own fetch.
				continue
			case <-ctx.Done():
				return ctx.Err()
			}
		}

		call := &csrfCall{done: make(chan struct{})}
		m.fetching = call
		m.fetchMu.Unlock()

		fetched, err := m.fetchOnce(ctx, force, baseURL)

		m.fetchMu.Lock()
		m.fetching = nil
		m.fetchMu.Unlock()
		call.err = err
		call.fetched = fetched
		close(call.done)

		return err
	}
}

func (m *csrfManager) fetchOnce(ctx context.Context, force bool, baseURL string) (bool, error) {
	if !force && m.tokenValue() != "" {
		return false, nil
	}

	resp, err := m.client.do(ctx, Request{
		Method:  http.MethodGet,
		Path:    m.tokenPath,
		BaseURL: baseURL,
		Accept:  "application/json",
	}, nil, "", doOptions{
		allowCSRF:    false,
		allowRefresh: false,
		skipRetry:    true,
		skipCSRF:     true,
		maxBodyBytes: maxCSRFTokenBodyBytes,
	})
	if err != nil {
		return false, fmt.Errorf("client: fetch CSRF token: %w", err)
	}
	if !resp.session {
		return false, errors.New("client: CSRF token response was redirected to another origin")
	}

	token := resp.header.Get(m.headerName)
	if token == "" && len(resp.body) > 0 {
		var payload struct {
			Token string `json:"token"`
		}
		if json.Unmarshal(resp.body, &payload) == nil {
			token = payload.Token
		}
	}
	if token == "" {
		return false, errors.New("client: CSRF token endpoint returned no token")
	}

	m.setToken(token)

	return true, nil
}

// csrfBootstrapError marks a failure raised while fetching a CSRF token, so
// refresh can retry without CSRF without mistaking a refresh-endpoint 401 for
// a bootstrap failure.
type csrfBootstrapError struct {
	err error
}

func (e *csrfBootstrapError) Error() string { return e.err.Error() }

func (e *csrfBootstrapError) Unwrap() error { return e.err }

func isCSRFProblem(p *Problem) bool {
	if p == nil {
		return false
	}
	parts := []string{p.Title, p.Detail}
	for _, name := range []string{"message", "error"} {
		if value, ok := p.Extensions[name].(string); ok {
			parts = append(parts, value)
		}
	}

	return strings.Contains(strings.ToLower(strings.Join(parts, " ")), "csrf")
}
