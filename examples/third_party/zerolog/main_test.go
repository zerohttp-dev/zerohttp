package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"testing"

	"github.com/rs/zerolog"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestRequestIsLogged(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(NewZerologAdapter(zerolog.New(&logs).Level(zerolog.InfoLevel)))

	w := zhtest.Serve(newApp(logger), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "Hello, World!")

	output := logs.String()
	for _, want := range []string{"I'm a log!", `"method":"GET"`, `"path":"/"`} {
		zhtest.AssertContains(t, output, want)
	}
}

func TestAdapterLevelFiltering(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(NewZerologAdapter(zerolog.New(&logs).Level(zerolog.WarnLevel)))

	logger.Info("hidden")
	logger.Warn("shown")

	output := logs.String()
	zhtest.AssertContains(t, output, "shown")
	zhtest.AssertNotContains(t, output, "hidden")
}

func TestAdapterFields(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(NewZerologAdapter(zerolog.New(&logs).Level(zerolog.DebugLevel))).
		With("component", "test")

	logger.Warn("warning", "answer", 42, "error", assertionError{})

	var record map[string]any
	if err := json.Unmarshal(logs.Bytes(), &record); err != nil {
		t.Fatalf("decode zerolog output: %v\n%s", err, logs.String())
	}
	if record["level"] != "warn" || record["message"] != "warning" {
		t.Fatalf("unexpected record: %v", record)
	}
	if record["component"] != "test" {
		t.Fatalf("missing component attribute: %v", record)
	}
	if record["answer"] != float64(42) {
		t.Fatalf("missing answer attribute: %v", record)
	}
	if record["error"] == "" {
		t.Fatalf("missing error attribute: %v", record)
	}
}

type assertionError struct{}

func (assertionError) Error() string { return "boom" }
