// Package jwtauth provides JWT authentication middleware.
//
// The middleware provides pluggable JWT authentication. Users bring their own
// JWT library by implementing Validator, and optionally Generator, Revoker, and
// Consumer. Store is a convenience interface that provides all four.
//
// Tokens must contain a valid exp claim by default. Set
// Config.AllowMissingExpiration to accept tokens without exp when integrating
// with a store that enforces lifetime elsewhere. The built-in HS256 store
// always requires exp.
//
// The middleware always enforces the registered exp and nbf claims, even when
// a custom Validator does not check them. A token whose exp is at or before
// the current time is rejected, as is a token whose nbf is in the future or
// whose nbf is malformed.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/jwtauth"
//
//	app.Use(jwtauth.New(jwtauth.Config{
//	    Validator: myValidator,
//	    Revoker: myRevoker, // optional
//	    RequiredClaims: []string{"sub"},
//	}))
//
// Config.Store remains available when one value implements Validator,
// Generator, Revoker, and Consumer. Explicit Validator, Generator, and Revoker
// fields take precedence over Store. RefreshTokenHandler requires the
// configured Revoker to implement Consumer.
//
// # Built-in HS256
//
// For a zero-dependency option, use the built-in HS256 implementation:
//
//	app.Use(jwtauth.New(jwtauth.Config{
//	    Store: jwtauth.NewHS256Store(secret, opts),
//	}))
//
// # Token Revocation
//
// For token revocation (logout/refresh), configure a Revoker or implement
// Revoke and IsRevoked on your Store. Use NewStorageAdapter to back them with
// a storage.Storage that implements storage.Claimer:
//
//	// Share storage between idempotency, cache, and jwtauth
//	redisStorage := storage.NewRedisStorage(redisClient, storage.RedisStorageConfig{})
//	revocations, err := jwtauth.NewStorageAdapter(redisStorage)
//	if err != nil {
//	    log.Fatal(err)
//	}
//	myStore := &myStoreImpl{StorageAdapter: revocations}
//
// GenerateAccessToken and GenerateRefreshToken add a random jti and exp when
// the claims do not already contain them, so revocation by jti works without
// extra setup. This includes named string-keyed map types such as jwt.MapClaims.
// RefreshTokenHandler preserves the validated refresh token's application
// claims by default, or replaces them through Config.RefreshClaims, then
// consumes the presented token and issues a new pair with a fresh shared jti.
// It can respond with 204 and no body when CookieOnly is enabled.
// LogoutTokenHandler is idempotent for a presented token: an invalid, expired,
// or already revoked token still clears both cookies and returns 204.
// A request without a token returns 204 without changing cookies; mount the
// handler behind CSRF protection when cookies are enabled.
//
// RefreshTokenHandler requires a Consumer. It panics at construction
// unless the configured Revoker implements Consume. Consume must atomically
// claim the token, so two concurrent refreshes cannot both rotate it.
// NewStorageAdapter provides this using storage.Claimer. HS256Store does this
// in memory; use a shared store for multiple instances.
//
// LogoutTokenHandler uses Consume when the Revoker implements it and falls
// back to Revoke otherwise, because logout is idempotent.
//
// RefreshTokenHandler and LogoutTokenHandler require RefreshTokenTTL to be at
// least AccessTokenTTL. Refresh tokens without exp are rejected. Wrappers
// around a Consumer must forward Consume explicitly; embedding only
// Revoker hides it and makes RefreshTokenHandler panic.
//
// # Accessing Claims
//
// Retrieve validated claims in handlers:
//
//	claims := jwtauth.GetClaims(r)
//	sub := claims.Subject()
//
// The middleware deep-copies claims before passing them to OnSuccess and the
// request context, so mutating one does not affect the other or the store.
//
// Security Note: The built-in HS256 uses HMAC-SHA256 symmetric signing.
// For asymmetric keys (RS256, ES256, EdDSA), use golang-jwt/jwt or lestrrat-go/jwx.
//
// HS256Config.ValidateIssuer and HS256Config.ValidateAudience fail closed: if
// the corresponding expected Issuer or Audience is empty, every token is
// rejected instead of skipping the check. HS256 signatures must use canonical
// unpadded base64url; alternate encodings of the same bytes are rejected.
package jwtauth
