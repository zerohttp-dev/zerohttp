package fixture

import (
	"io"
	"net/http"
	"strings"
)

func (s *State) encodingEcho(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call":     s.encodingCalls.next(),
		"bytes":    len(body),
		"body":     string(body),
		"encoding": r.Header.Get("Content-Encoding"),
	})
}

func (s *State) mediaTypeEcho(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call":         s.mediaTypeCalls.next(),
		"accept":       r.Header.Get("Accept"),
		"content_type": r.Header.Get("Content-Type"),
	})
}

func (s *State) compressEcho(w http.ResponseWriter, _ *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call": s.compressCalls.next(),
		"ok":   true,
	})
}

func (s *State) compressPNG(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write([]byte("PNGDATA"))
}

func (s *State) compressPreencoded(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Encoding", "gzip")
	_, _ = w.Write([]byte("PRECOMPRESSED"))
}

// compositionDigestBody is large enough to compress and predictable enough to
// assert digest presence without depending on the encoded bytes.
func (s *State) compositionDigestBody(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, strings.Repeat("composition-digest-compress-", 64))
}

func (s *State) compressNotFound(w http.ResponseWriter, _ *http.Request) {
	s.writeJSON(w, http.StatusNotFound, map[string]any{"call": s.compressCalls.next()})
}

func (s *State) slashEcho(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call": s.slashCalls.next(),
		"path": r.URL.Path,
	})
}

func (s *State) etagEcho(w http.ResponseWriter, _ *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call": s.etagCalls.next(),
		"ok":   true,
	})
}

func (s *State) etagDatedEcho(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Last-Modified", "Wed, 21 Oct 2015 07:28:00 GMT")
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *State) etagDatedGone(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Last-Modified", "Wed, 21 Oct 2015 07:28:00 GMT")
	s.writeJSON(w, http.StatusGone, map[string]any{"call": s.etagCalls.next()})
}

// etagStableEcho returns an identical body on every call so conditional
// requests can capture and reuse its generated validator.
func (s *State) etagStableEcho(w http.ResponseWriter, _ *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *State) etagNotFound(w http.ResponseWriter, _ *http.Request) {
	s.writeJSON(w, http.StatusNotFound, map[string]any{"call": s.etagCalls.next()})
}

func (s *State) noCacheEcho(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("ETag", `"handler-v1"`)
	w.Header().Set("Last-Modified", "Wed, 21 Oct 2015 07:28:00 GMT")
	s.writeJSON(w, http.StatusOK, map[string]any{
		"call": s.noCacheCalls.next(),
		"inm":  r.Header.Get("If-None-Match"),
		"ims":  r.Header.Get("If-Modified-Since"),
	})
}
