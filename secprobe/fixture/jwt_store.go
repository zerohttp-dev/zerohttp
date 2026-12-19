package fixture

import (
	"context"
	"sync"
	"time"

	"go.zerohttp.dev/zerohttp/v2/middleware/jwtauth"
)

// resettableJWTStore wraps HS256Store so token revocation and refresh-token
// consumption state can be dropped by /tests/meta/reset. The middleware and
// token handlers all share one wrapper, and reset swaps the inner store while
// no request is in flight.
type resettableJWTStore struct {
	mu     sync.RWMutex
	secret []byte
	opts   jwtauth.HS256Config
	inner  *jwtauth.HS256Store
}

func newResettableJWTStore(secret []byte, opts jwtauth.HS256Config) *resettableJWTStore {
	return &resettableJWTStore{
		secret: secret,
		opts:   opts,
		inner:  jwtauth.NewHS256Store(secret, opts),
	}
}

func (s *resettableJWTStore) Validate(ctx context.Context, token string) (jwtauth.JWTClaims, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.inner.Validate(ctx, token)
}

func (s *resettableJWTStore) Generate(
	ctx context.Context,
	claims jwtauth.JWTClaims,
	tokenType jwtauth.TokenType,
	ttl time.Duration,
) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.inner.Generate(ctx, claims, tokenType, ttl)
}

func (s *resettableJWTStore) Revoke(ctx context.Context, claims map[string]any) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.inner.Revoke(ctx, claims)
}

func (s *resettableJWTStore) IsRevoked(ctx context.Context, claims map[string]any) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.inner.IsRevoked(ctx, claims)
}

func (s *resettableJWTStore) Consume(ctx context.Context, claims map[string]any) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.inner.Consume(ctx, claims)
}

// Reset drops all revocation and consumption state.
func (s *resettableJWTStore) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inner = jwtauth.NewHS256Store(s.secret, s.opts)
}
