package main

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestDemoWritesJSONLogs(t *testing.T) {
	var logs bytes.Buffer
	app := newApp(&logs)

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/demo").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "check the JSON log output")

	output := logs.String()
	for _, want := range []string{
		`"request_id":"demo-123"`,
		`"msg":"debug message"`,
		`"msg":"info message"`,
		`"msg":"warning message"`,
		`"msg":"error message"`,
	} {
		if !strings.Contains(output, want) {
			t.Errorf("missing %q in log output:\n%s", want, output)
		}
	}
}
