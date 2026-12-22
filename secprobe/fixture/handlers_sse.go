package fixture

import (
	"net/http"
	"time"

	"go.zerohttp.dev/zerohttp/v2/problem"
	"go.zerohttp.dev/zerohttp/v2/sse"
)

func (s *State) sseBasic(provider sse.Provider) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stream, ok := s.openSSE(w, r, provider)
		if !ok {
			return
		}
		defer closeSSE(stream)

		for _, event := range []sse.Event{
			{ID: "1", Name: "message", Data: []byte("hello")},
			{Name: "message", Data: []byte("line1\nline2")},
			{Name: "message", Data: []byte("a\r\nb\rc")},
			{Data: []byte("tail")},
		} {
			if err := stream.Send(event); err != nil {
				return
			}
		}
	})
}

func (s *State) sseRetry(provider sse.Provider) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stream, ok := s.openSSE(w, r, provider)
		if !ok {
			return
		}
		defer closeSSE(stream)

		if err := stream.SetRetry(5 * time.Second); err != nil {
			return
		}
		if err := stream.Send(sse.Event{Data: []byte("default")}); err != nil {
			return
		}
		if err := stream.Send(sse.Event{Data: []byte("explicit"), Retry: 2500 * time.Millisecond}); err != nil {
			return
		}
	})
}

func (s *State) sseNUL(provider sse.Provider) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stream, ok := s.openSSE(w, r, provider)
		if !ok {
			return
		}
		defer closeSSE(stream)

		if err := stream.Send(sse.Event{Data: []byte("a\x00b")}); err != nil {
			return
		}
	})
}

// sseInjection attempts events whose ID and name contain line breaks. The
// encoder must reject them before writing, so the response contains only the
// valid event and the rejection comments.
func (s *State) sseInjection(provider sse.Provider) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stream, ok := s.openSSE(w, r, provider)
		if !ok {
			return
		}
		defer closeSSE(stream)

		if err := stream.Send(sse.Event{Data: []byte("ok")}); err != nil {
			return
		}
		if err := stream.Send(sse.Event{ID: "2\nid: 999", Data: []byte("bad-id")}); err != nil {
			_ = stream.SendComment("id rejected")
		}
		if err := stream.Send(sse.Event{Name: "message\nevent: injected", Data: []byte("bad-name")}); err != nil {
			_ = stream.SendComment("name rejected")
		}
	})
}

func (s *State) sseReplay(replayer sse.Replayer, opts ...sse.ReplayOption) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stream, err := sse.WithReplay(w, r, replayer, opts...)
		if err != nil {
			// Replay validation runs before the response is committed, so a
			// malformed Last-Event-ID can still return a normal Problem Details
			// response instead of an event stream.
			_ = problem.NewDetail(http.StatusBadRequest, "Invalid Last-Event-ID").Render(w)
			return
		}
		defer closeSSE(stream)

		if err := stream.Send(sse.Event{Name: "done", Data: []byte("done")}); err != nil {
			return
		}
	})
}

func (s *State) openSSE(w http.ResponseWriter, r *http.Request, provider sse.Provider) (sse.Connection, bool) {
	stream, err := provider.New(w, r)
	if err != nil {
		_ = problem.NewDetail(http.StatusInternalServerError, "SSE stream unavailable").Render(w)
		return nil, false
	}
	return stream, true
}

func closeSSE(stream sse.Connection) {
	_ = stream.Close()
}
