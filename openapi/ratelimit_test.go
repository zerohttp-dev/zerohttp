package openapi

import (
	"net/http"
	"testing"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/httpx"
)

func TestCollectRateLimited(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/items", Handler[NoBody, []testUserResp](
		Endpoint{OperationID: "listItems", RateLimited: true},
		func(w http.ResponseWriter, r *http.Request, req *NoBody) (*[]testUserResp, error) {
			return &[]testUserResp{}, nil
		},
	))
	doc, err := Collect(router, Config{Info: Info{Title: "Rate Limit API", Version: "1.0.0"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	rateHeaders := []string{
		httpx.HeaderRateLimitPolicy,
		httpx.HeaderRateLimit,
		httpx.HeaderXRateLimitLimit,
		httpx.HeaderXRateLimitRemaining,
		httpx.HeaderXRateLimitReset,
		httpx.HeaderXRateLimitWindow,
	}
	headers := doc.Paths["/items"].Get.Responses["200"].Headers
	for _, name := range rateHeaders {
		if headers[name] == nil {
			t.Fatalf("missing rate limit header %s: %+v", name, headers)
		}
	}
	if headers[httpx.HeaderRetryAfter] != nil {
		t.Fatalf("Retry-After documented on success: %+v", headers)
	}
	limited := doc.Paths["/items"].Get.Responses["429"]
	if limited == nil {
		t.Fatal("missing 429 response")
	}
	for _, name := range append(rateHeaders, httpx.HeaderRetryAfter) {
		if limited.Headers[name] == nil {
			t.Fatalf("missing rejection header %s: %+v", name, limited.Headers)
		}
	}
}
