package client

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestSecurityOptions(t *testing.T) {
	base := func(opts ...Option) []Option {
		return append([]Option{WithBaseURL("https://example.com")}, opts...)
	}
	tests := []struct {
		name string
		opts []Option
		want string
	}{
		{
			name: "empty scheme",
			opts: []Option{WithSecurityBearerToken("", "token")},
			want: "scheme name is required",
		},
		{
			name: "nil token source",
			opts: []Option{WithSecurityBearerTokenSource("bearer", nil)},
			want: "token source cannot be nil",
		},
		{
			name: "api key location",
			opts: []Option{WithSecurityAPIKey("key", "body", "X-Key", "v")},
			want: "location",
		},
		{
			name: "api key name",
			opts: []Option{WithSecurityAPIKey("key", "header", "", "v")},
			want: "name is required",
		},
		{
			name: "duplicate",
			opts: []Option{
				WithSecurityBearerToken("bearer", "one"),
				WithSecurityBearerToken("bearer", "two"),
			},
			want: "already configured",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New(base(tt.opts...)...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("New() = %v, want %q", err, tt.want)
			}
		})
	}
}

type failingTokenSource struct{}

func (failingTokenSource) Token(context.Context) (string, error) {
	return "", errors.New("token source unavailable")
}

func TestSecurityNamedAuthKeepsCallerHeader(t *testing.T) {
	c, err := New(
		WithBaseURL("https://example.com"),
		WithSecurityBearerTokenSource("bearer", failingTokenSource{}),
	)
	if err != nil {
		t.Fatal(err)
	}
	header := make(http.Header)
	header.Set("Authorization", "Bearer caller")
	query := make(url.Values)
	var cookies []*http.Cookie
	err = c.applyAuth(context.Background(), Request{
		Security: [][]SecurityScheme{{{Name: "bearer"}}},
	}, header, query, &cookies)
	if err != nil {
		t.Fatalf("applyAuth() error = %v", err)
	}
	if got := header.Get("Authorization"); got != "Bearer caller" {
		t.Fatalf("Authorization = %q", got)
	}
}

func TestSecurityNoConfiguredCredential(t *testing.T) {
	c, err := New(
		WithBaseURL("https://example.com"),
		WithSecurityBearerToken("bearer", "token"),
	)
	if err != nil {
		t.Fatal(err)
	}
	header := make(http.Header)
	query := make(url.Values)
	var cookies []*http.Cookie
	err = c.applyAuth(context.Background(), Request{
		Security: [][]SecurityScheme{{{Name: "other"}}},
	}, header, query, &cookies)
	if err == nil || !strings.Contains(err.Error(), "no configured credentials") {
		t.Fatalf("applyAuth() = %v, want a missing credential error", err)
	}
}
