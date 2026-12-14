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
	exp, _ := numericDateFromClaim(claims[JWTClaimExpiration])
	return exp
}

// numericDateFromClaim reads a NumericDate claim as a time.Time. It reports
// false when the value is absent or is not a supported representation.
func numericDateFromClaim(value any) (time.Time, bool) {
	switch date := value.(type) {
	case float64:
		return time.Unix(int64(date), 0), true
	case int64:
		return time.Unix(date, 0), true
	case int:
		return time.Unix(int64(date), 0), true
	case json.Number:
		if i, err := date.Int64(); err == nil {
			return time.Unix(i, 0), true
		}
		if f, err := date.Float64(); err == nil {
			return time.Unix(int64(f), 0), true
		}
	case time.Time:
		return date, true
	}
	return time.Time{}, false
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
