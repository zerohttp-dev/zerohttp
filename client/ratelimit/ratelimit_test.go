package ratelimit

import (
	"net/http"
	"strconv"
	"testing"
	"time"
)

func headers(values map[string]string) http.Header {
	h := make(http.Header, len(values))
	for name, value := range values {
		h.Set(name, value)
	}
	return h
}

func TestFromHeaderStandard(t *testing.T) {
	info, ok := FromHeader(headers(map[string]string{
		HeaderRateLimitPolicy: `"default";q=100;w=60`,
		HeaderRateLimit:       `"default";a=42;w=60`,
		HeaderRetryAfter:      "30",
	}))
	if !ok {
		t.Fatal("FromHeader() ok = false")
	}
	if info.Policy != "default" || info.Limit != 100 || info.Remaining != 42 ||
		info.Window != time.Minute || info.RetryAfter != 30*time.Second {
		t.Fatalf("FromHeader() = %+v", info)
	}
}

func TestFromHeaderLegacy(t *testing.T) {
	reset := time.Now().Add(time.Minute).Unix()
	info, ok := FromHeader(headers(map[string]string{
		HeaderXRateLimitLimit:     "10",
		HeaderXRateLimitRemaining: "3",
		HeaderXRateLimitReset:     strconv.FormatInt(reset, 10),
		HeaderXRateLimitWindow:    "1m0s",
	}))
	if !ok {
		t.Fatal("FromHeader() ok = false")
	}
	if info.Limit != 10 || info.Remaining != 3 || info.Reset.Unix() != reset || info.Window != time.Minute {
		t.Fatalf("FromHeader() = %+v", info)
	}
}

func TestFromHeaderRetryAfterDate(t *testing.T) {
	when := time.Now().Add(90 * time.Second).UTC().Truncate(time.Second)
	info, ok := FromHeader(headers(map[string]string{"Retry-After": when.Format(http.TimeFormat)}))
	if !ok {
		t.Fatal("FromHeader() ok = false")
	}
	if info.RetryAfter <= 0 || info.RetryAfter > 91*time.Second {
		t.Fatalf("RetryAfter = %v", info.RetryAfter)
	}
}

func TestFromHeaderEmptyAndInvalid(t *testing.T) {
	if _, ok := FromHeader(nil); ok {
		t.Fatal("FromHeader(nil) ok = true")
	}
	if _, ok := FromHeader(http.Header{}); ok {
		t.Fatal("FromHeader(empty) ok = true")
	}
	info, ok := FromHeader(headers(map[string]string{
		HeaderRateLimitPolicy: "not-structured",
		HeaderRateLimit:       `"default";a=bad`,
	}))
	if !ok {
		t.Fatal("FromHeader() ok = false for malformed headers")
	}
	if info.Policy != "default" || info.Remaining != 0 {
		t.Fatalf("FromHeader() = %+v", info)
	}
	info, ok = FromHeader(headers(map[string]string{"Retry-After": "invalid"}))
	if !ok || info.RetryAfter != 0 {
		t.Fatalf("invalid Retry-After = %+v, %v", info, ok)
	}
	info, ok = FromHeader(headers(map[string]string{"Retry-After": "9223372037"}))
	if !ok || info.RetryAfter != 0 {
		t.Fatalf("overflowing Retry-After = %+v, %v", info, ok)
	}
	info, ok = FromHeader(headers(map[string]string{
		HeaderRateLimitPolicy: `"default";q=1;w=9223372037`,
	}))
	if !ok || info.Window != 0 {
		t.Fatalf("overflowing window = %+v, %v", info, ok)
	}
}
