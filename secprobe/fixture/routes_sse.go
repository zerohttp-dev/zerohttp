package fixture

import (
	"net/http"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/sse"
)

// registerSSE wires the Server-Sent Events fixtures. Every endpoint sends a
// bounded set of events and returns, so a plain test client can read the
// response to EOF without a streaming reader.
func (s *State) registerSSE(app *zh.Server) {
	provider := app.SSEProvider()

	replay := sse.NewMemoryReplayer(100, time.Hour)
	replay.Store(sse.Event{Name: "message", Data: []byte("one")})
	replay.Store(sse.Event{Name: "message", Data: []byte("two")})
	replay.Store(sse.Event{Name: "message", Data: []byte("three")})

	topics := sse.NewMemoryReplayer(100, time.Hour)
	topics.StoreTopic("alpha", sse.Event{Name: "message", Data: []byte("alpha-one")})
	topics.StoreTopic("beta", sse.Event{Name: "message", Data: []byte("beta-one")})
	topics.StoreTopic("alpha", sse.Event{Name: "message", Data: []byte("alpha-two")})
	topics.StoreTopic("beta", sse.Event{Name: "message", Data: []byte("beta-two")})

	retention := sse.NewMemoryReplayer(2, time.Hour)
	for _, data := range []string{"one", "two", "three", "four", "five"} {
		retention.Store(sse.Event{Name: "message", Data: []byte(data)})
	}

	// The one nanosecond TTL guarantees the stored events are expired by the
	// time a request reaches the handler.
	expired := sse.NewMemoryReplayer(10, time.Nanosecond)
	expired.Store(sse.Event{Name: "message", Data: []byte("one")})
	expired.Store(sse.Event{Name: "message", Data: []byte("two")})

	app.GET("/tests/sse/basic", s.sseEnabled(s.sseBasic(provider)))
	app.GET("/tests/sse/retry", s.sseEnabled(s.sseRetry(provider)))
	app.GET("/tests/sse/nul", s.sseEnabled(s.sseNUL(provider)))
	app.GET("/tests/sse/injection", s.sseEnabled(s.sseInjection(provider)))
	app.GET("/tests/sse/replay", s.sseEnabled(s.sseReplay(replay)))
	app.GET("/tests/sse/replay-topics", s.sseEnabled(s.sseReplay(topics, sse.WithTopics("alpha"))))
	app.GET("/tests/sse/replay-retention", s.sseEnabled(s.sseReplay(retention)))
	app.GET("/tests/sse/replay-expired", s.sseEnabled(s.sseReplay(expired)))
}

// sseEnabled replaces every SSE route with a plain JSON response when the
// group is disabled for the negative control.
func (s *State) sseEnabled(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.groupDisabled("sse") {
			s.writeJSON(w, http.StatusOK, map[string]any{"sse": "disabled"})
			return
		}
		h.ServeHTTP(w, r)
	})
}
