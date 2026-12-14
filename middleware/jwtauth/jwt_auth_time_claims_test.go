package jwtauth

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestNumericDateFromClaimRejectsNonFiniteAndOverflow(t *testing.T) {
	invalid := []any{
		math.NaN(),
		math.Inf(1),
		math.Inf(-1),
		1e300,
		-1e300,
		float64(math.MaxInt64),
		json.Number("1e300"),
		json.Number("Inf"),
		json.Number("NaN"),
	}
	for _, claim := range invalid {
		if _, ok := numericDateFromClaim(claim); ok {
			t.Fatalf("numericDateFromClaim(%v) accepted an out-of-range value", claim)
		}
	}

	if _, ok := numericDateFromClaim(float64(math.MinInt64)); !ok {
		t.Fatal("numericDateFromClaim rejected the minimum representable second")
	}
	got, ok := numericDateFromClaim(json.Number("1700000000"))
	if !ok || got.Unix() != 1700000000 {
		t.Fatalf("numericDateFromClaim(1700000000) = %v, %v", got, ok)
	}
}

func TestCheckRegisteredTimeClaimsRejectsOverflowingNotBefore(t *testing.T) {
	now := time.Now()
	claims := map[string]any{
		JWTClaimExpiration: now.Add(time.Hour).Unix(),
		JWTClaimNotBefore:  1e300,
	}
	if err := checkRegisteredTimeClaims(claims, now); err == nil {
		t.Fatal("checkRegisteredTimeClaims accepted an overflowing nbf")
	}
}

func TestRefreshTokenHandler_RejectsOverflowingNotBefore(t *testing.T) {
	generated := false
	consumed := false
	cfg := Config{
		Validator: &mockTokenStore{
			validateFunc: func(context.Context, string) (JWTClaims, error) {
				// A custom validator that verifies only the signature and leaves
				// registered time enforcement to the handler.
				return map[string]any{
					JWTClaimSubject:    "user-1",
					JWTClaimType:       TokenTypeRefresh,
					JWTClaimJWTID:      "old-jti",
					JWTClaimExpiration: time.Now().Add(time.Hour).Unix(),
					JWTClaimNotBefore:  1e300,
				}, nil
			},
		},
		Generator: &mockTokenStore{
			generateFunc: func(context.Context, JWTClaims, TokenType, time.Duration) (string, error) {
				generated = true
				return "token", nil
			},
		},
		Revoker: &mockTokenStoreWithConsume{
			mockTokenStore: &mockTokenStore{},
			consumeFunc: func(context.Context, map[string]any) (bool, error) {
				consumed = true
				return true, nil
			},
		},
	}

	handler := RefreshTokenHandler(cfg)
	req := httptest.NewRequest(http.MethodPost, "/auth/refresh",
		strings.NewReader(`{"refresh_token":"overflowing-nbf-token"}`))
	req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
	zhtest.AssertFalse(t, generated)
	zhtest.AssertFalse(t, consumed)
}
