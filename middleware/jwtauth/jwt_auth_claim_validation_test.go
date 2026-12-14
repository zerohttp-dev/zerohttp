package jwtauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

const lowJWTSecret = "my-secret-key-that-is-32-bytes-for-jwt!"

func TestJWTAuth_EnforcesExpirationWithCustomValidator(t *testing.T) {
	middleware := New(Config{
		Validator: validatorFunc(func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				JWTClaimSubject:    "user-1",
				JWTClaimExpiration: time.Now().Add(-time.Minute).Unix(),
			}, nil
		}),
	})

	rr := httptest.NewRecorder()
	middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, protectedRequest("token"))

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
	zhtest.AssertContains(t, rr.Body.String(), "exp claim is in the past")
}

func TestJWTAuth_EnforcesNotBeforeWithCustomValidator(t *testing.T) {
	middleware := New(Config{
		Validator: validatorFunc(func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				JWTClaimSubject:    "user-1",
				JWTClaimExpiration: time.Now().Add(time.Hour).Unix(),
				JWTClaimNotBefore:  time.Now().Add(time.Hour).Unix(),
			}, nil
		}),
	})

	rr := httptest.NewRecorder()
	middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, protectedRequest("token"))

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
	zhtest.AssertContains(t, rr.Body.String(), "nbf claim is in the future")
}

func TestJWTAuth_RejectsMalformedNotBeforeWithCustomValidator(t *testing.T) {
	middleware := New(Config{
		Validator: validatorFunc(func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				JWTClaimSubject:    "user-1",
				JWTClaimExpiration: time.Now().Add(time.Hour).Unix(),
				JWTClaimNotBefore:  "soon",
			}, nil
		}),
	})

	rr := httptest.NewRecorder()
	middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, protectedRequest("token"))

	zhtest.AssertEqual(t, http.StatusUnauthorized, rr.Code)
}

func TestJWTAuth_AcceptsValidTimeClaimsWithCustomValidator(t *testing.T) {
	middleware := New(Config{
		Validator: validatorFunc(func(context.Context, string) (JWTClaims, error) {
			return map[string]any{
				JWTClaimSubject:    "user-1",
				JWTClaimExpiration: time.Now().Add(time.Hour).Unix(),
				JWTClaimNotBefore:  time.Now().Add(-time.Minute).Unix(),
			}, nil
		}),
	})

	rr := httptest.NewRecorder()
	middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, protectedRequest("token"))

	zhtest.AssertEqual(t, http.StatusOK, rr.Code)
}

func TestHS256Validator_EmptyIssuerFailsClosed(t *testing.T) {
	generator := HS256Generator([]byte(lowJWTSecret), HS256Config{})
	token, err := generator(HS256Claims{
		JWTClaimSubject:    "user-1",
		JWTClaimExpiration: time.Now().Add(time.Hour).Unix(),
	}, AccessToken)
	zhtest.AssertNoError(t, err)

	validator := HS256Validator([]byte(lowJWTSecret), HS256Config{ValidateIssuer: true})
	_, err = validator(token)
	zhtest.AssertErrorContains(t, err, "issuer validation requires a configured issuer")
}

func TestHS256Validator_EmptyAudienceFailsClosed(t *testing.T) {
	generator := HS256Generator([]byte(lowJWTSecret), HS256Config{})
	token, err := generator(HS256Claims{
		JWTClaimSubject:    "user-1",
		JWTClaimExpiration: time.Now().Add(time.Hour).Unix(),
	}, AccessToken)
	zhtest.AssertNoError(t, err)

	validator := HS256Validator([]byte(lowJWTSecret), HS256Config{ValidateAudience: true})
	_, err = validator(token)
	zhtest.AssertErrorContains(t, err, "audience validation requires a configured audience")
}

func TestHS256Validator_RejectsNonCanonicalSignature(t *testing.T) {
	store := NewHS256Store([]byte(lowJWTSecret), HS256Config{})
	token, err := store.Generate(context.Background(), HS256Claims{
		JWTClaimSubject:    "user-1",
		JWTClaimExpiration: time.Now().Add(time.Hour).Unix(),
	}, AccessToken, time.Hour)
	zhtest.AssertNoError(t, err)

	t.Run("line break", func(t *testing.T) {
		parts := strings.Split(token, ".")
		signature := parts[2]
		parts[2] = signature[:4] + "\n" + signature[4:]
		_, err := store.Validate(context.Background(), strings.Join(parts, "."))
		zhtest.AssertErrorContains(t, err, "invalid signature")
	})

	t.Run("nonzero trailing bits", func(t *testing.T) {
		parts := strings.Split(token, ".")
		parts[2] = flipLastRawURLBit(parts[2])
		_, err := store.Validate(context.Background(), strings.Join(parts, "."))
		zhtest.AssertErrorContains(t, err, "invalid signature")
	})
}

const rawURLBase64Alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

// flipLastRawURLBit changes only the padding bits of the final base64url
// character. A non-strict decoder returns the same signature bytes, so the
// token used to be accepted.
func flipLastRawURLBit(value string) string {
	i := len(value) - 1
	pos := strings.IndexByte(rawURLBase64Alphabet, value[i])
	return value[:i] + string(rawURLBase64Alphabet[pos^1])
}
