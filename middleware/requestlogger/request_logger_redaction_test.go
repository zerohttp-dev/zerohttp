package requestlogger

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/log"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestLog_RedactsDefaultSigningQueryParams(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet,
		"/files/report?page=2"+
			"&sig=signed-url-value"+
			"&X-HMAC-Signature=hmac-signature-value"+
			"&X-HMAC-Credential=hmac-credential-value"+
			"&client_secret=client-secret-value"+
			"&username=alice", nil)

	capture := newCaptureLogger()
	Log(log.FromContext(req.Context()), DefaultConfig(), nil, req, http.StatusOK, time.Millisecond, "", "")

	attrs := capture.Attrs(slog.LevelInfo, requestCompletedMessage)
	value, found := findFieldValue(attrs, "uri")
	zhtest.AssertTrue(t, found)
	uri := value.(string)

	zhtest.AssertContains(t, uri, "page=2")
	zhtest.AssertContains(t, uri, "username=alice")
	zhtest.AssertContains(t, uri, "REDACTED")
	for _, secret := range []string{
		"signed-url-value",
		"hmac-signature-value",
		"hmac-credential-value",
		"client-secret-value",
	} {
		zhtest.AssertNotContains(t, uri, secret)
	}
}

func TestMaskSensitiveData_MultipartBodies(t *testing.T) {
	body := "--boundary123\r\n" +
		"Content-Disposition: form-data; name=\"username\"\r\n" +
		"\r\n" +
		"alice\r\n" +
		"--boundary123\r\n" +
		"Content-Disposition: form-data; name=\"password\"\r\n" +
		"\r\n" +
		"plain-secret\r\n" +
		"--boundary123\r\n" +
		"Content-Disposition: form-data; name=\"user[password]\"\r\n" +
		"\r\n" +
		"nested-secret\r\n" +
		"--boundary123\r\n" +
		"Content-Disposition: form-data; name=\"client_secret\"\r\n" +
		"\r\n" +
		"client-secret\r\n" +
		"--boundary123--\r\n"

	out := maskSensitiveData(body, DefaultSensitiveFields())

	zhtest.AssertContains(t, out, "alice")
	zhtest.AssertEqual(t, 3, strings.Count(out, redactedQueryValue))
	for _, secret := range []string{"plain-secret", "nested-secret", "client-secret"} {
		zhtest.AssertNotContains(t, out, secret)
	}
}

func TestMaskSensitiveData_TruncatedMultipartBody(t *testing.T) {
	body := "--boundary123\r\n" +
		"Content-Disposition: form-data; name=\"password\"\r\n" +
		"\r\n" +
		"truncated-secret"

	out := maskSensitiveData(body, DefaultSensitiveFields())

	zhtest.AssertNotContains(t, out, "truncated-secret")
	zhtest.AssertContains(t, out, redactedQueryValue)
}

func TestMaskSensitiveData_NestedJSONKey(t *testing.T) {
	out := maskSensitiveData(`{"user[password]":"nested-secret","name":"alice"}`, DefaultSensitiveFields())

	zhtest.AssertNotContains(t, out, "nested-secret")
	zhtest.AssertContains(t, out, "alice")
	zhtest.AssertContains(t, out, redactedValue)
}

func TestRequestLogger_MasksMultipartBody(t *testing.T) {
	body := "--boundary123\r\n" +
		"Content-Disposition: form-data; name=\"user[password]\"\r\n" +
		"\r\n" +
		"logged-secret\r\n" +
		"--boundary123--\r\n"

	capture := newCaptureLogger()
	middleware := New(Config{
		Fields:         []LogField{FieldRequestBody},
		LogRequestBody: true,
	})(bodyReadingHandler())

	req := zhtest.NewRequest(http.MethodPost, "/upload").
		WithHeader("Content-Type", "multipart/form-data; boundary=boundary123").
		WithBytes([]byte(body)).
		Build()
	zhtest.Serve(middleware, req)

	value, found := findFieldValue(capture.Attrs(slog.LevelInfo, requestCompletedMessage), "request_body")
	zhtest.AssertTrue(t, found)
	logged := value.(string)
	zhtest.AssertNotContains(t, logged, "logged-secret")
	zhtest.AssertContains(t, logged, redactedQueryValue)
}

func TestMaskSensitiveData_FormNestedKeys(t *testing.T) {
	tests := []struct {
		name   string
		body   string
		secret string
	}{
		{
			name:   "literal brackets",
			body:   "user[password]=literal-secret&name=alice",
			secret: "literal-secret",
		},
		{
			name:   "percent-encoded brackets",
			body:   "user%5Bpassword%5D=encoded-secret&name=alice",
			secret: "encoded-secret",
		},
		{
			name:   "dot nesting",
			body:   "user.password=dot-secret&name=alice",
			secret: "dot-secret",
		},
		{
			name:   "plain key",
			body:   "password=plain-secret&name=alice",
			secret: "plain-secret",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := maskSensitiveData(tt.body, DefaultSensitiveFields())
			zhtest.AssertNotContains(t, out, tt.secret)
			zhtest.AssertContains(t, out, redactedQueryValue)
			zhtest.AssertContains(t, out, "name=alice")
		})
	}

	out := maskSensitiveData("user[note]=visible&name=alice", DefaultSensitiveFields())
	zhtest.AssertContains(t, out, "user[note]=visible")
}

func TestMaskSensitiveData_MultipartPreamble(t *testing.T) {
	const boundary = "--a1b2c3"
	body := "This is a preamble line.\r\n" +
		boundary + "\r\n" +
		"Content-Disposition: form-data; name=\"password\"\r\n" +
		"\r\n" +
		"preamble-secret\r\n" +
		boundary + "--\r\n"

	out := maskSensitiveData(body, DefaultSensitiveFields())
	zhtest.AssertNotContains(t, out, "preamble-secret")
	zhtest.AssertContains(t, out, redactedQueryValue)
	zhtest.AssertContains(t, out, "This is a preamble line.")
}

func TestMaskSensitiveData_FormArraysCustomKeysAndQuestionSeparator(t *testing.T) {
	bodies := []struct {
		body   string
		secret string
	}{
		{body: "password[]=array-secret&name=alice", secret: "array-secret"},
		{body: "password[0]=index-secret&name=alice", secret: "index-secret"},
		{body: "password%5B%5D=encoded-array-secret&name=alice", secret: "encoded-array-secret"},
		{body: "user[password][]=tail-array-secret&name=alice", secret: "tail-array-secret"},
	}
	for _, tt := range bodies {
		out := maskSensitiveData(tt.body, DefaultSensitiveFields())
		zhtest.AssertNotContains(t, out, tt.secret)
		zhtest.AssertContains(t, out, redactedQueryValue)
	}

	custom := []struct {
		fields []string
		body   string
		secret string
	}{
		{fields: []string{"user.password"}, body: "user.password=custom-path-secret&name=alice", secret: "custom-path-secret"},
		{fields: []string{"user[password]"}, body: "user[password]=custom-bracket-secret&name=alice", secret: "custom-bracket-secret"},
	}
	for _, tt := range custom {
		out := maskSensitiveData(tt.body, tt.fields)
		zhtest.AssertNotContains(t, out, tt.secret)
		zhtest.AssertContains(t, out, redactedQueryValue)
	}

	// A '?' after a non-sensitive value must not swallow the following pair.
	out := maskSensitiveData("next=/login?password=redirect-secret&name=alice", DefaultSensitiveFields())
	zhtest.AssertNotContains(t, out, "redirect-secret")
	zhtest.AssertContains(t, out, "next=/login")
	zhtest.AssertContains(t, out, "password=REDACTED")
	zhtest.AssertContains(t, out, "name=alice")
}

func TestMaskSensitiveData_NonMultipartDoubleDashLinesFallBack(t *testing.T) {
	cases := []struct {
		body   string
		secret string
	}{
		{body: "notes about the request\r\n---\r\npassword=fallback-secret\r\n", secret: "fallback-secret"},
		{body: "results\r\n-- summary --\r\npassword=response-secret\r\n", secret: "response-secret"},
	}
	for _, tt := range cases {
		out := maskSensitiveData(tt.body, DefaultSensitiveFields())
		zhtest.AssertNotContains(t, out, tt.secret)
		zhtest.AssertContains(t, out, redactedQueryValue)
	}
}

func TestMaskSensitiveData_MultipartPreambleKeyValuesAndPoisonBoundary(t *testing.T) {
	const boundary = "--b123"
	preambleBody := "password=preamble-keyvalue-secret\r\n" +
		boundary + "\r\n" +
		"Content-Disposition: form-data; name=\"password\"\r\n" +
		"\r\n" +
		"part-secret\r\n" +
		boundary + "--\r\n"

	out := maskSensitiveData(preambleBody, DefaultSensitiveFields())
	zhtest.AssertNotContains(t, out, "preamble-keyvalue-secret")
	zhtest.AssertNotContains(t, out, "part-secret")
	zhtest.AssertContains(t, out, redactedQueryValue)

	poisonBody := "--not-the-boundary\r\n" +
		"\r\n" +
		boundary + "\r\n" +
		"Content-Disposition: form-data; name=\"password\"\r\n" +
		"\r\n" +
		"poisoned-preamble-secret\r\n" +
		boundary + "--\r\n"

	out = maskSensitiveData(poisonBody, DefaultSensitiveFields())
	zhtest.AssertNotContains(t, out, "poisoned-preamble-secret")
	zhtest.AssertContains(t, out, redactedQueryValue)
}
