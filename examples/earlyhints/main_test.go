package main

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

type captureWriter struct {
	header     http.Header
	statuses   []int
	earlyLinks [][]string
	body       bytes.Buffer
}

func newCaptureWriter() *captureWriter {
	return &captureWriter{header: make(http.Header)}
}

func (w *captureWriter) Header() http.Header { return w.header }

func (w *captureWriter) WriteHeader(code int) {
	w.statuses = append(w.statuses, code)
	if code == http.StatusEarlyHints {
		w.earlyLinks = append(w.earlyLinks, append([]string(nil), w.header.Values("Link")...))
	}
}

func (w *captureWriter) Write(p []byte) (int, error) {
	if len(w.statuses) == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.body.Write(p)
}

func TestIndex(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).IsSuccess().JSONPathExists("endpoints")
}

func TestTypedEarlyHints(t *testing.T) {
	cw := newCaptureWriter()
	newApp().ServeHTTP(cw, zhtest.NewRequest(http.MethodGet, "/page").Build())

	if len(cw.statuses) < 2 || cw.statuses[0] != http.StatusEarlyHints || cw.statuses[len(cw.statuses)-1] != http.StatusOK {
		t.Fatalf("unexpected statuses: %v", cw.statuses)
	}
	if len(cw.earlyLinks) == 0 {
		t.Fatal("no early hint links captured")
	}
	links := strings.Join(cw.earlyLinks[0], "\n")
	for _, want := range []string{"/static/app.css", `as="style"`, "/static/app.js", `as="script"`} {
		zhtest.AssertContains(t, links, want)
	}
	zhtest.AssertContains(t, cw.body.String(), "Early Hints were sent before this response")
}

func TestRawEarlyHint(t *testing.T) {
	cw := newCaptureWriter()
	newApp().ServeHTTP(cw, zhtest.NewRequest(http.MethodGet, "/raw").Build())

	if len(cw.earlyLinks) == 0 {
		t.Fatal("no early hint links captured")
	}
	zhtest.AssertContains(t, strings.Join(cw.earlyLinks[0], "\n"), "/static/font.woff2")
	zhtest.AssertContains(t, cw.body.String(), "sent a raw Link header in the 103 response")
}
