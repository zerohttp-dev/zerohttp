package tracer

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestTrace_TargetRedactsCommonCredentialParameters(t *testing.T) {
	mock := &mockTracer{}
	handler := newTracerMiddleware(mock)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet,
		"http://example.com/api/data?page=2"+
			"&api_key=api-key-value"+
			"&apikey=apikey-value"+
			"&token=token-value"+
			"&client_secret=client-secret-value", nil)
	handler.ServeHTTP(httptest.NewRecorder(), req)

	target, _ := attributesOf(mock.spans[0])["http.target"].(string)
	zhtest.AssertContains(t, target, "page=2")
	zhtest.AssertContains(t, target, "REDACTED")
	for _, secret := range []string{"api-key-value", "apikey-value", "token-value", "client-secret-value"} {
		zhtest.AssertFalse(t, strings.Contains(target, secret))
	}
}
