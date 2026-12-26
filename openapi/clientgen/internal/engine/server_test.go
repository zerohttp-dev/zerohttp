package engine

import (
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func TestPathItemServersApplyToOperations(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Servers", Version: "1.0.0"},
		Servers: []openapi.Server{{URL: "https://doc.example.com"}},
		Paths: openapi.Paths{
			"/path": {
				Servers: []openapi.Server{{URL: "https://path.example.com"}},
				Get: &openapi.Operation{
					OperationID: "getPath",
					Responses:   openapi.Responses{"204": {Description: "No Content"}},
				},
			},
			"/op": {
				Servers: []openapi.Server{{URL: "https://path.example.com"}},
				Get: &openapi.Operation{
					OperationID: "getOp",
					Servers:     []openapi.Server{{URL: "https://op.example.com"}},
					Responses:   openapi.Responses{"204": {Description: "No Content"}},
				},
			},
		},
	}
	api, err := BuildIR(doc, BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]*Operation, len(api.Operations))
	for _, op := range api.Operations {
		byID[op.ID] = op
	}
	if got := byID["getPath"].ServerOverride; len(got) != 1 || got[0].URL != "https://path.example.com" {
		t.Fatalf("getPath override = %+v, want the path item server", got)
	}
	if got := byID["getPath"].Servers; len(got) != 1 || got[0].URL != "https://path.example.com" {
		t.Fatalf("getPath servers = %+v, want the path item server", got)
	}
	if got := byID["getOp"].ServerOverride; len(got) != 1 || got[0].URL != "https://op.example.com" {
		t.Fatalf("getOp override = %+v, want the operation server", got)
	}
}

func TestRelativePathServerWithoutDefaultIsIgnored(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Servers", Version: "1.0.0"},
		Paths: openapi.Paths{
			"/items": {
				Servers: []openapi.Server{{URL: "/v2"}},
				Get: &openapi.Operation{
					OperationID: "getItems",
					Responses:   openapi.Responses{"204": {Description: "No Content"}},
				},
			},
		},
	}
	api, err := BuildIR(doc, BuildOptions{})
	if err != nil {
		t.Fatalf("BuildIR() error = %v", err)
	}
	if got := api.Operations[0].ServerOverride; len(got) != 0 {
		t.Fatalf("ServerOverride = %+v, want none", got)
	}
}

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
		{
			name: "unused variable",
			server: openapi.Server{
				URL:       "https://api.example.com",
				Variables: map[string]*openapi.ServerVariable{"unused": {Default: "x"}},
			},
			want: "https://api.example.com",
		},
		{
			name: "empty path variable",
			server: openapi.Server{
				URL:       "https://api.example.com/{version}",
				Variables: map[string]*openapi.ServerVariable{"version": {Default: ""}},
			},
			want: "https://api.example.com/",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveServerURL(tt.server, tt.base)
			if err != nil || got != tt.want {
				t.Fatalf("ResolveServerURL() = %q, %v, want %q", got, err, tt.want)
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
			name: "null variable",
			server: openapi.Server{
				URL:       "https://{region}.example.com",
				Variables: map[string]*openapi.ServerVariable{"region": nil},
			},
			want: "null",
		},
		{
			name: "invalid default",
			server: openapi.Server{
				URL:       "https://{region}.example.com",
				Variables: map[string]*openapi.ServerVariable{"region": {Default: "a{b}"}},
			},
			want: "invalid default",
		},
		{
			name: "control default",
			server: openapi.Server{
				URL:       "https://{region}.example.com",
				Variables: map[string]*openapi.ServerVariable{"region": {Default: "a\n"}},
			},
			want: "invalid default",
		},
		{
			name: "empty host variable",
			server: openapi.Server{
				URL:       "https://{region}.example.com/v1",
				Variables: map[string]*openapi.ServerVariable{"region": {Default: ""}},
			},
			want: "host",
		},
		{name: "control URL", server: openapi.Server{URL: "https://example.com/a\nb"}, want: "control character"},
		{name: "relative without base", server: openapi.Server{URL: "/v2"}, want: "relative"},
		{name: "bad base", server: openapi.Server{URL: "/v2"}, base: "://bad", want: "default server URL"},
		{name: "scheme", server: openapi.Server{URL: "ftp://example.com"}, want: "http or https"},
		{name: "userinfo", server: openapi.Server{URL: "https://user:pass@example.com"}, want: "user information"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ResolveServerURL(tt.server, tt.base)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ResolveServerURL() = %v, want %q", err, tt.want)
			}
		})
	}
}
