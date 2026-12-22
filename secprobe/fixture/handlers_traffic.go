package fixture

import (
	"io"
	"net/http"
	"time"

	"go.zerohttp.dev/zerohttp/v2/middleware/requestid"
	"go.zerohttp.dev/zerohttp/v2/middleware/value"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

func (s *State) bodyEcho(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		_ = problem.NewDetail(http.StatusRequestEntityTooLarge, "Request body exceeds maximum allowed size").Render(w)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (s *State) rateEcho(w http.ResponseWriter, _ *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call": s.rateLimitCalls.next(),
		"ok":   true,
	})
}

func (s *State) timeoutEcho(w http.ResponseWriter, _ *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call": s.timeoutCalls.next(),
		"ok":   true,
	})
}

func (s *State) timeoutWait(w http.ResponseWriter, r *http.Request) {
	select {
	case <-r.Context().Done():
		return
	case <-time.After(300 * time.Millisecond):
	}
	s.timeoutEcho(w, r)
}

// timeoutWaitLong is the fallback for routes that must time out. The long
// fallback keeps the handler waiting until the middleware cancels the context,
// even when the test runner is briefly starved and the timer callback is late.
func (s *State) timeoutWaitLong(w http.ResponseWriter, r *http.Request) {
	select {
	case <-r.Context().Done():
		return
	case <-time.After(10 * time.Second):
	}
	s.timeoutEcho(w, r)
}

func (s *State) timeoutIgnore(w http.ResponseWriter, r *http.Request) {
	time.Sleep(300 * time.Millisecond)
	s.timeoutEcho(w, r)
}

func (s *State) timeoutCommitted(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Length", "9")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "committed")
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	time.Sleep(300 * time.Millisecond)
}

func (s *State) requestIDEcho(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call":           s.requestIDCalls.next(),
		"id":             requestid.Get(r.Context()),
		"request_id":     r.Header.Get("X-Request-Id"),
		"correlation_id": r.Header.Get("X-Correlation-Id"),
	})
}

func (s *State) recoverPanic(_ http.ResponseWriter, _ *http.Request) {
	s.recoverCalls.next()
	panic("secprobe secret panic")
}

func (s *State) recoverCommitted(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Length", "9")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "committed")
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	s.recoverCalls.next()
	panic("secprobe secret panic after commit")
}

func (s *State) recoverOK(w http.ResponseWriter, _ *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call": s.recoverCalls.next(),
		"ok":   true,
	})
}

// framingTrailer declares two response trailers and fills them after the body.
func (s *State) framingTrailer(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Trailer", "X-Checksum, X-Note")
	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "trailer-body")
	w.Header().Set("X-Checksum", "abc123")
	w.Header().Set("X-Note", "done")
}

// recoverFraming sets headers that describe a body that is never written, so
// the recovery path must clear them before rendering the error response.
func (s *State) recoverFraming(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Length", "999")
	w.Header().Set("Trailer", "X-Checksum")
	s.recoverCalls.next()
	panic("secprobe secret panic with framing headers")
}

// recoverPanicNil panics with a nil value, which Go turns into a non-nil
// runtime.PanicNilError. Recovery must still produce a generic 500.
func (s *State) recoverPanicNil(w http.ResponseWriter, _ *http.Request) {
	s.recoverCalls.next()
	panic(nil)
}

func (s *State) setHeaderEcho(w http.ResponseWriter, _ *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call":                 s.setHeaderCalls.next(),
		"frame":                w.Header().Get("X-Frame-Options"),
		"content_type_options": w.Header().Get("X-Content-Type-Options"),
		"test":                 w.Header().Get("X-Test"),
	})
}

func (s *State) setHeaderOverride(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call":  s.setHeaderCalls.next(),
		"frame": w.Header().Get("X-Frame-Options"),
	})
}

func (s *State) valueEcho(w http.ResponseWriter, r *http.Request) {
	version, hasVersion := value.Get(r, valueVersionKey)
	callValue, hasCall := value.Get(r, valueCallKey)
	pointer, hasPointer := value.Get(r, valuePointerKey)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call":        s.valueCalls.next(),
		"version":     version,
		"has_version": hasVersion,
		"call_value":  callValue,
		"has_call":    hasCall,
		"has_pointer": hasPointer,
		"pointer_nil": hasPointer && pointer == nil,
	})
}
