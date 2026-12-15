package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/lestrrat-go/jwx/v3/jwa"
	"github.com/lestrrat-go/jwx/v3/jwk"
	"github.com/lestrrat-go/jwx/v3/jwt"
	"go.zerohttp.dev/zerohttp/v2/middleware/jwtauth"

	zh "go.zerohttp.dev/zerohttp/v2"
)

// LestrratTokenStore implements jwtauth.Store using github.com/lestrrat-go/jwx
type LestrratTokenStore struct {
	keySet   jwk.Set
	mu       sync.RWMutex
	revoked  map[string]bool // map of exp:sub -> revoked
	sessions map[string]bool // map of sid -> revoked
}

// NewLestrratTokenStore creates a new TokenStore using lestrrat-go/jwx
func NewLestrratTokenStore(keySet jwk.Set) *LestrratTokenStore {
	return &LestrratTokenStore{
		keySet:   keySet,
		revoked:  make(map[string]bool),
		sessions: make(map[string]bool),
	}
}

// Validate parses and validates a JWT token
func (s *LestrratTokenStore) Validate(ctx context.Context, tokenString string) (jwtauth.JWTClaims, error) {
	// Get the key directly from the keyset (we only have one key)
	key, _ := s.keySet.Key(0)

	token, err := jwt.ParseString(tokenString,
		jwt.WithKey(jwa.HS256(), key),
		jwt.WithValidate(true),
	)
	if err != nil {
		return nil, err
	}

	// Convert jwt.Token to map[string]any for middleware compatibility
	claims := tokenToMap(token)
	return claims, nil
}

// tokenToMap converts a jwt.Token to map[string]any
func tokenToMap(token jwt.Token) map[string]any {
	m := make(map[string]any)

	// Copy standard claims
	if sub, ok := token.Subject(); ok {
		m["sub"] = sub
	}
	if iss, ok := token.Issuer(); ok {
		m["iss"] = iss
	}
	if aud, ok := token.Audience(); ok {
		m["aud"] = aud
	}
	if exp, ok := token.Expiration(); ok {
		m["exp"] = exp.Unix()
	}
	if iat, ok := token.IssuedAt(); ok {
		m["iat"] = iat.Unix()
	}
	if nbf, ok := token.NotBefore(); ok {
		m["nbf"] = nbf.Unix()
	}
	if jti, ok := token.JwtID(); ok {
		m["jti"] = jti
	}

	// Copy custom claims we care about
	var sid string
	if err := token.Get("sid", &sid); err == nil {
		m["sid"] = sid
	}
	var scope string
	if err := token.Get("scope", &scope); err == nil {
		m["scope"] = scope
	}
	var typ string
	if err := token.Get("type", &typ); err == nil {
		m["type"] = typ
	}

	return m
}

// Generate creates a new JWT token for the given claims
func (s *LestrratTokenStore) Generate(_ context.Context, claims jwtauth.JWTClaims, tokenType jwtauth.TokenType, ttl time.Duration) (string, error) {
	// Build JWT token
	builder := jwt.NewBuilder()

	// Add claims from map
	if m, ok := claims.(map[string]any); ok {
		for k, v := range m {
			switch k {
			// lestrrat-go/jwx has specific methods for standard claims
			case "sub":
				if s, ok := v.(string); ok {
					builder.Subject(s)
				}
			case "iss":
				if s, ok := v.(string); ok {
					builder.Issuer(s)
				}
			case "aud":
				if s, ok := v.(string); ok {
					builder.Audience([]string{s})
				} else if a, ok := v.([]string); ok {
					builder.Audience(a)
				}
			case "iat":
				if i, ok := v.(int64); ok {
					builder.IssuedAt(time.Unix(i, 0))
				} else if f, ok := v.(float64); ok {
					builder.IssuedAt(time.Unix(int64(f), 0))
				}
			case "nbf":
				if i, ok := v.(int64); ok {
					builder.NotBefore(time.Unix(i, 0))
				} else if f, ok := v.(float64); ok {
					builder.NotBefore(time.Unix(int64(f), 0))
				}
			case "exp":
				switch expVal := v.(type) {
				case int64:
					builder.Expiration(time.Unix(expVal, 0))
				case int:
					builder.Expiration(time.Unix(int64(expVal), 0))
				case float64:
					builder.Expiration(time.Unix(int64(expVal), 0))
				}
			case "jti":
				if s, ok := v.(string); ok {
					builder.JwtID(s)
				}
			default:
				builder.Claim(k, v)
			}
		}
	}

	// Add type claim for refresh tokens
	if tokenType == jwtauth.RefreshToken {
		builder.Claim("type", jwtauth.TokenTypeRefresh)
	}

	token, err := builder.Build()
	if err != nil {
		return "", err
	}

	// Get the signing key from the keyset
	key, _ := s.keySet.Key(0)

	// Sign the token
	signed, err := jwt.Sign(token, jwt.WithKey(jwa.HS256(), key))
	if err != nil {
		return "", err
	}

	return string(signed), nil
}

// Revoke marks a token and its session as revoked
func (s *LestrratTokenStore) Revoke(_ context.Context, claims map[string]any) error {
	key := revocationKey(claims)
	sid, _ := claims["sid"].(string)

	s.mu.Lock()
	defer s.mu.Unlock()
	if key != "" {
		s.revoked[key] = true
	}
	if sid != "" {
		s.sessions[sid] = true
	}
	return nil
}

// IsRevoked checks if a token has been revoked
func (s *LestrratTokenStore) IsRevoked(_ context.Context, claims map[string]any) (bool, error) {
	key := revocationKey(claims)
	sid, _ := claims["sid"].(string)

	s.mu.RLock()
	defer s.mu.RUnlock()
	if sid != "" && s.sessions[sid] {
		return true, nil
	}
	return key != "" && s.revoked[key], nil
}

// Consume atomically checks and revokes a token by its jti. The access and
// refresh token in a pair share a jti, so consuming the refresh token also
// invalidates its access token. Freshly refreshed tokens carry a new jti and
// stay valid. Session revocation remains the job of Revoke.
func (s *LestrratTokenStore) Consume(_ context.Context, claims map[string]any) (bool, error) {
	key := revocationKey(claims)
	sid, _ := claims["sid"].(string)
	if key == "" {
		return false, jwtauth.ErrTokenNotConsumable
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if sid != "" && s.sessions[sid] {
		return false, nil
	}
	if s.revoked[key] {
		return false, nil
	}
	s.revoked[key] = true
	return true, nil
}

// revocationKey builds the per-token revocation key. A jti is used when
// present. The login handler gives the pair a shared sid, which revokes both
// tokens as a session. Legacy tokens without a jti fall back to sub and exp.
func revocationKey(claims map[string]any) string {
	if jti, _ := claims["jti"].(string); jti != "" {
		return "jti:" + jti
	}
	sub, _ := claims["sub"].(string)
	if sub == "" {
		return ""
	}
	switch exp := claims["exp"].(type) {
	case int64:
		return fmt.Sprintf("sub:%s:%d", sub, exp)
	case float64:
		return fmt.Sprintf("sub:%s:%d", sub, int64(exp))
	default:
		return ""
	}
}

// Close releases resources associated with the store.
// For LestrratTokenStore, this is a no-op.
func (s *LestrratTokenStore) Close() error {
	return nil
}

func main() {
	// Load the symmetric key from JWT_SECRET; set it to a random value of at
	// least 32 bytes for local development and never commit a real secret.
	rawKey := []byte(os.Getenv("JWT_SECRET"))
	if len(rawKey) < 32 {
		log.Fatal("JWT_SECRET must be set to a random value of at least 32 bytes")
	}
	log.Fatal(newApp(rawKey).Start(context.Background()))
}

func newApp(rawKey []byte) *zh.Server {
	key, err := jwk.Import(rawKey)
	if err != nil {
		panic("failed to import key: " + err.Error())
	}
	keySet := jwk.NewSet()
	keySet.AddKey(key)

	app := zh.New()

	// Create TokenStore using lestrrat-go/jwx
	tokenStore := NewLestrratTokenStore(keySet)

	jwtCfg := jwtauth.Config{
		Store:           tokenStore,
		RequiredClaims:  []string{"sub"},
		ExcludedPaths:   []string{"/login", "/auth/refresh"},
		AccessTokenTTL:  15 * time.Minute,
		RefreshTokenTTL: 7 * 24 * time.Hour,
	}

	// Authenticate all routes; ExcludedPaths keeps the public endpoints
	// open without authentication.
	app.Use(jwtauth.New(jwtCfg))

	// Public login endpoint
	app.POST("/login", loginHandlerLestrrat(jwtCfg, key))

	// Refresh token endpoint
	app.POST("/auth/refresh", jwtauth.RefreshTokenHandler(jwtCfg))

	app.GET("/api/profile", zh.HandlerFunc(profileHandlerLestrrat))

	return app
}

func loginHandlerLestrrat(cfg jwtauth.Config, _ jwk.Key) zh.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		var req struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}

		if err := zh.Bind.JSON(r.Body, &req); err != nil {
			return zh.Render.JSON(w, http.StatusBadRequest, zh.M{"error": "invalid request"})
		}

		// Demo credentials
		if req.Username != "alice" || req.Password != "secret" {
			return zh.Render.JSON(w, http.StatusUnauthorized, zh.M{"error": "invalid credentials"})
		}

		// Generate a session ID that links access and refresh tokens
		sessionID := fmt.Sprintf("%s_%d", req.Username, time.Now().UnixNano())

		claims := map[string]any{
			"sub":   req.Username,
			"scope": "read write",
			"sid":   sessionID,
		}

		accessToken, err := jwtauth.GenerateAccessToken(r, claims, cfg)
		if err != nil {
			return zh.Render.JSON(w, http.StatusInternalServerError, zh.M{"error": "failed to generate token"})
		}

		refreshToken, err := jwtauth.GenerateRefreshToken(r, claims, cfg)
		if err != nil {
			return zh.Render.JSON(w, http.StatusInternalServerError, zh.M{"error": "failed to generate token"})
		}

		return zh.Render.JSON(w, http.StatusOK, zh.M{
			"access_token":  accessToken,
			"refresh_token": refreshToken,
			"token_type":    "Bearer",
			"expires_in":    int(cfg.AccessTokenTTL.Seconds()),
		})
	}
}

func profileHandlerLestrrat(w http.ResponseWriter, r *http.Request) error {
	jwtWrapper := jwtauth.GetClaims(r)

	// Type assert to map (Validate now returns map[string]any)
	claims := jwtWrapper.Raw()
	if claims == nil {
		return zh.Render.JSON(w, http.StatusUnauthorized, zh.M{"error": "no claims found"})
	}

	m, ok := claims.(map[string]any)
	if !ok {
		return zh.Render.JSON(w, http.StatusInternalServerError, zh.M{"error": "invalid claims type"})
	}

	subject, _ := m["sub"].(string)
	return zh.Render.JSON(w, http.StatusOK, zh.M{
		"subject": subject,
		"message": "Hello from lestrrat-go/jwx v3 example",
		"scopes":  jwtWrapper.Scopes(),
	})
}
