package sse

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestHub_DisconnectDuringBroadcastDoesNotWriteAfterReturn is a real-server
// regression test for the hub writing to a response after the handler
// returned. A panic in a hub delivery goroutine fails the test process.
func TestHub_DisconnectDuringBroadcastDoesNotWriteAfterReturn(t *testing.T) {
	hub := NewHub()
	hub.WriteTimeout = 5 * time.Second

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stream, err := New(w, r)
		if err != nil {
			return
		}
		hub.Register(r.Context(), stream)
		defer hub.Unregister(r.Context(), stream)
		<-stream.Done()
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: time.Second}
	serveDone := make(chan struct{})
	go func() {
		_ = srv.Serve(ln)
		close(serveDone)
	}()
	defer func() {
		_ = srv.Close()
		select {
		case <-serveDone:
		case <-time.After(2 * time.Second):
		}
	}()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	payload := []byte(strings.Repeat("x", 128<<10))
	broadcastDone := make(chan struct{})
	go func() {
		defer close(broadcastDone)
		for ctx.Err() == nil {
			hub.Broadcast(ctx, Event{Name: "update", Data: payload})
		}
	}()

	addr := ln.Addr().(*net.TCPAddr)
	for range 1000 {
		conn, err := net.DialTCP("tcp", nil, addr)
		if err != nil {
			continue
		}
		_ = conn.SetReadBuffer(8192)
		_, _ = fmt.Fprintf(conn, "GET /events HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
		_, _ = io.CopyN(io.Discard, conn, int64(rand.IntN(32<<10))) //nolint:gosec // test traffic needs no cryptographic randomness
		_ = conn.SetLinger(0)
		_ = conn.Close()
	}

	cancel()
	select {
	case <-broadcastDone:
	case <-time.After(10 * time.Second):
		t.Fatal("Broadcast did not stop after cancellation")
	}
}
