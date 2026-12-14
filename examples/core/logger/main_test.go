package main

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestDemoLogsAllLevels(t *testing.T) {
	var logs bytes.Buffer
	app := newApp(&logs)

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/demo").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "Check your console for log output")

	output := logs.String()
	for _, message := range []string{
		"This is a debug message",
		"This is an info message",
		"This is a warning message",
		"This is an error message",
	} {
		if !strings.Contains(output, message) {
			t.Errorf("missing log message %q in output:\n%s", message, output)
		}
	}
}

func TestFilterSuppressesLowerLevels(t *testing.T) {
	var logs bytes.Buffer
	app := newApp(&logs)

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/filter").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "Check your console - only Warn and Error should appear")

	output := logs.String()
	if !strings.Contains(output, "This warning message WILL be logged") {
		t.Errorf("missing warning log in output:\n%s", output)
	}
	if !strings.Contains(output, "This error message WILL be logged") {
		t.Errorf("missing error log in output:\n%s", output)
	}
	if strings.Contains(output, "This debug message will NOT be logged") {
		t.Errorf("debug log was not suppressed:\n%s", output)
	}
	if strings.Contains(output, "This info message will NOT be logged") {
		t.Errorf("info log was not suppressed:\n%s", output)
	}
}
