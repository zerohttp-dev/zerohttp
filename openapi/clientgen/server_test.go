package clientgen

import (
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func TestResolveServerURL(t *testing.T) {
	tests := []struct {
		name   string
		server openapi.Server
		base   string
		want   string
	}{
		{
			name:   "absolute",
			server: openapi.Server{URL: "https://api.example.com/v1"},
			want:   "https://api.example.com/v1",
		},
		{
			name:   "relative",
			server: openapi.Server{URL: "/v2"},
			base:   "https://api.example.com/v1",
			want:   "https://api.example.com/v2",
		},
		{
			name: "variables",
			server: openapi.Server{
				URL: "https://{region}.example.com/{version}",
				Variables: map[string]*openapi.ServerVariable{
					"region":  {Default: "eu"},
					"version": {Default: "v1"},
				},
			},
			want: "https://eu.example.com/v1",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolveServerURL(tt.server, tt.base)
			if err != nil || got != tt.want {
				t.Fatalf("resolveServerURL() = %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}

func TestResolveServerURLErrors(t *testing.T) {
	tests := []struct {
		name   string
		server openapi.Server
		base   string
		want   string
	}{
		{name: "empty", server: openapi.Server{}, want: "empty"},
		{name: "unresolved", server: openapi.Server{URL: "https://{region}.example.com"}, want: "unresolved"},
		{
			name: "missing default",
			server: openapi.Server{
				URL:       "https://{region}.example.com",
				Variables: map[string]*openapi.ServerVariable{"region": {}},
			},
			want: "no default",
		},
		{name: "relative without base", server: openapi.Server{URL: "/v2"}, want: "relative"},
		{name: "scheme", server: openapi.Server{URL: "ftp://example.com"}, want: "http or https"},
		{name: "userinfo", server: openapi.Server{URL: "https://user:pass@example.com"}, want: "user information"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := resolveServerURL(tt.server, tt.base)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("resolveServerURL() = %v, want %q", err, tt.want)
			}
		})
	}
}
