package jwtauth

import (
	"encoding/json"
	"errors"
	"time"
)

// ErrTokenNotConsumable is returned when Consume cannot identify or expire the
// token, so single-use revocation cannot be enforced.
var ErrTokenNotConsumable = errors.New("jwtauth: token cannot be consumed")

// expirationFromClaims reads the exp claim as a time.Time. It accepts the
// numeric types produced by common JWT libraries.
func expirationFromClaims(claims map[string]any) time.Time {
	switch exp := claims[JWTClaimExpiration].(type) {
	case float64:
		return time.Unix(int64(exp), 0)
	case int64:
		return time.Unix(exp, 0)
	case int:
		return time.Unix(int64(exp), 0)
	case json.Number:
		if i, err := exp.Int64(); err == nil {
			return time.Unix(i, 0)
		}
		if f, err := exp.Float64(); err == nil {
			return time.Unix(int64(f), 0)
		}
	case time.Time:
		return exp
	}
	return time.Time{}
}

// GetJTI extracts the JWT ID (jti) claim from the claims map.
// Returns empty string if jti is not present or not a string.
func GetJTI(claims map[string]any) string {
	if claims == nil {
		return ""
	}
	if jti, ok := claims[JWTClaimJWTID].(string); ok {
		return jti
	}
	return ""
}
