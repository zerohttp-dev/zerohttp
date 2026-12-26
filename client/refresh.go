package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
)

// RefreshConfig configures transparent session refresh.
//
// When a request on a non-auth path receives 401, the runtime calls Path once
// and retries the original request. Concurrent 401 responses share one refresh
// request. A 401 from the refresh endpoint invokes the client unauthorized
// handler, if one is configured.
type RefreshConfig struct {
	// Path is the endpoint that rotates the session.
	Path string
	// AuthPaths are path prefixes that never trigger a refresh. They normally
	// cover login and registration endpoints. Entries match the exact path and
	// its children. The refresh Path itself is always excluded. When AuthPaths
	// is empty, only Path is excluded, so a refresh endpoint outside a
	// dedicated auth directory does not disable refresh for its siblings.
	AuthPaths []string
}

type refreshManager struct {
	client    *Client
	path      string
	authPaths []string

	mu         sync.Mutex
	generation uint64
	refreshing *refreshCall
}

type refreshCall struct {
	done chan struct{}
	err  error
}

func newRefreshManager(c *Client, cfg RefreshConfig) (*refreshManager, error) {
	if cfg.Path == "" {
		return nil, errors.New("client: refresh path is required")
	}
	if !strings.HasPrefix(cfg.Path, "/") {
		return nil, fmt.Errorf("client: refresh path %q must start with /", cfg.Path)
	}

	authPaths := append([]string(nil), cfg.AuthPaths...)
	// The refresh endpoint never triggers a refresh.
	authPaths = append(authPaths, cfg.Path)
	for i, prefix := range authPaths {
		if !strings.HasPrefix(prefix, "/") {
			return nil, fmt.Errorf("client: auth path %q must start with /", prefix)
		}
		if prefix != "/" {
			authPaths[i] = strings.TrimSuffix(prefix, "/")
		}
	}

	return &refreshManager{
		client:    c,
		path:      cfg.Path,
		authPaths: authPaths,
	}, nil
}

func (m *refreshManager) isAuthPath(reqPath string) bool {
	reqPath = strings.TrimSuffix(reqPath, "/")
	for _, prefix := range m.authPaths {
		if prefix == "/" || reqPath == prefix || strings.HasPrefix(reqPath, prefix+"/") {
			return true
		}
	}

	return false
}

// revision returns the current successful-refresh generation.
func (m *refreshManager) revision() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.generation
}

// refresh refreshes the session unless a successful refresh has already
// happened since the caller's request was sent, which is indicated by since.
// Concurrent callers share one in-flight request. force ignores since. baseURL
// overrides the client base URL for the refresh request.
func (m *refreshManager) refresh(ctx context.Context, since uint64, force bool, baseURL string) error {
	return m.doRefresh(ctx, since, force, baseURL, true)
}

// refreshWithoutCSRF refreshes the session without bootstrapping a CSRF token.
// It is used when the token endpoint itself requires an authenticated session,
// which would otherwise make refresh and CSRF recovery wait on each other.
func (m *refreshManager) refreshWithoutCSRF(ctx context.Context, since uint64, force bool, baseURL string) error {
	return m.doRefresh(ctx, since, force, baseURL, false)
}

func (m *refreshManager) doRefresh(
	ctx context.Context,
	since uint64,
	force bool,
	baseURL string,
	allowCSRF bool,
) error {
	for {
		m.mu.Lock()
		if !force && m.generation > since {
			m.mu.Unlock()
			return nil
		}
		if m.refreshing != nil {
			call := m.refreshing
			m.mu.Unlock()
			select {
			case <-call.done:
				if call.err != nil {
					if errors.Is(call.err, context.Canceled) || errors.Is(call.err, context.DeadlineExceeded) {
						// The initiating request's context ended. Try again with
						// our own context rather than failing every waiter.
						continue
					}
					return call.err
				}
				// A refresh completed. The loop re-checks the generation and
				// returns without another request when it covered our caller.
				continue
			case <-ctx.Done():
				return ctx.Err()
			}
		}

		call := &refreshCall{done: make(chan struct{})}
		m.refreshing = call
		m.mu.Unlock()

		err := m.sendRefresh(ctx, baseURL, allowCSRF)
		var bootstrapErr *csrfBootstrapError
		if err != nil && allowCSRF && errors.As(err, &bootstrapErr) &&
			isUnauthorizedProblem(bootstrapErr) {
			// The CSRF bootstrap was rejected. Try the refresh once without a
			// CSRF token so an authenticated token endpoint cannot deadlock
			// session recovery. A 401 from the refresh endpoint itself is not
			// retried, so it still reaches the unauthorized handler.
			err = m.sendRefresh(ctx, baseURL, false)
		}

		m.mu.Lock()
		if err == nil {
			m.generation++
		}
		m.refreshing = nil
		m.mu.Unlock()
		call.err = err
		close(call.done)

		return err
	}
}

func (m *refreshManager) sendRefresh(ctx context.Context, baseURL string, allowCSRF bool) error {
	resp, err := m.client.do(ctx, Request{
		Method:  http.MethodPost,
		Path:    m.path,
		BaseURL: baseURL,
	}, nil, "", doOptions{
		allowCSRF:      allowCSRF,
		allowRefresh:   false,
		skipRetry:      true,
		skipCSRF:       !allowCSRF,
		refreshRequest: true,
		maxBodyBytes:   m.client.maxErrorBytes,
	})
	if err == nil && !resp.session {
		err = errors.New("client: refresh response was redirected to another origin")
	}
	return err
}
