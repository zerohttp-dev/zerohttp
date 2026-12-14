package jwtauth

import (
	"encoding/json"
	"errors"
	"math"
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
// false when the value is absent, is not a supported representation, or cannot
// be represented as Unix seconds without overflow. A non-finite or out-of-range
// value is rejected instead of being truncated into an unrelated time.
func numericDateFromClaim(value any) (time.Time, bool) {
	switch date := value.(type) {
	case float64:
		return numericDateFromFloat(date)
	case int64:
		return time.Unix(date, 0), true
	case int:
		return time.Unix(int64(date), 0), true
	case json.Number:
		if i, err := date.Int64(); err == nil {
			return time.Unix(i, 0), true
		}
		if f, err := date.Float64(); err == nil {
			return numericDateFromFloat(f)
		}
	case time.Time:
		return date, true
	}
	return time.Time{}, false
}

// numericDateFromFloat converts seconds since the Unix epoch, rejecting values
// that cannot be represented as int64 without overflow.
func numericDateFromFloat(seconds float64) (time.Time, bool) {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return time.Time{}, false
	}
	if seconds < float64(math.MinInt64) || seconds >= float64(math.MaxInt64) {
		return time.Time{}, false
	}
	return time.Unix(int64(seconds), 0), true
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
