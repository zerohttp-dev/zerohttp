package runner

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
)

func TestDoUpgradeRequestEcho(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()

	served := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			served <- err
			return
		}
		defer func() { _ = conn.Close() }()

		reader := bufio.NewReader(conn)
		if _, err := http.ReadRequest(reader); err != nil {
			served <- err
			return
		}
		if _, err := fmt.Fprint(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: secprobe-echo\r\nConnection: Upgrade\r\n\r\n"); err != nil {
			served <- err
			return
		}
		buf := make([]byte, 5)
		if _, err := io.ReadFull(reader, buf); err != nil {
			served <- err
			return
		}
		_, err = conn.Write(buf)
		served <- err
	}()

	c := &Case{Endpoint: "/tests/upgrade"}
	request := Request{
		Transport: "upgrade",
		Method:    "GET",
		Headers: map[string]string{
			"Connection": "Upgrade",
			"Upgrade":    "secprobe-echo",
		},
		Upgrade: &UpgradeRequest{Send: "hello", ReadBytes: 5, ReadTimeoutMillis: 1000},
	}

	resp, err := doUpgradeRequest(context.Background(), "http://"+listener.Addr().String(), nil, c, request)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want 101", resp.StatusCode)
	}
	if got := resp.Header.Get("Upgrade"); got != "secprobe-echo" {
		t.Fatalf("Upgrade = %q, want secprobe-echo", got)
	}
	if string(resp.Body) != "hello" {
		t.Fatalf("body = %q, want hello", string(resp.Body))
	}
	if err := <-served; err != nil {
		t.Fatal(err)
	}
}

func TestUpgradeRequestValidation(t *testing.T) {
	tests := []struct {
		name string
		req  Request
		want string
	}{
		{
			name: "settings required",
			req:  Request{Transport: "upgrade", Method: "GET"},
			want: "requires upgrade settings",
		},
		{
			name: "settings on http transport",
			req:  Request{Transport: "http", Method: "GET", Upgrade: &UpgradeRequest{}},
			want: "require the upgrade transport",
		},
		{
			name: "settings on raw transport",
			req:  Request{Transport: "raw", Raw: "GET / HTTP/1.1\r\n\r\n", Upgrade: &UpgradeRequest{}},
			want: "must not set HTTP request fields",
		},
		{
			name: "read bytes too large",
			req:  Request{Transport: "upgrade", Method: "GET", Upgrade: &UpgradeRequest{ReadBytes: 1<<20 + 1}},
			want: "readBytes must be between",
		},
		{
			name: "negative timeout",
			req:  Request{Transport: "upgrade", Method: "GET", Upgrade: &UpgradeRequest{ReadTimeoutMillis: -1}},
			want: "readTimeoutMillis must be between",
		},
		{
			name: "body rejected",
			req:  Request{Transport: "upgrade", Method: "GET", Body: "x", Upgrade: &UpgradeRequest{}},
			want: "must not set a body",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Case{Endpoint: "/tests/upgrade"}
			err := c.validateRequest(&tt.req, 0)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}
}
