package client

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

// SecurityScheme names one security scheme in a request requirement. Scopes
// are the OAuth2 or OpenID Connect scopes required by the operation.
type SecurityScheme struct {
	Name   string
	Scopes []string
}

// ScopedTokenSource supplies a bearer token for a set of OAuth2 or OpenID
// Connect scopes.
type ScopedTokenSource interface {
	TokenScopes(context.Context, []string) (string, error)
}

type namedAuth struct {
	tokenSource TokenSource
	basic       *basicAuth
	apiKey      *apiKey
}

// WithSecurityBearerToken configures a named security scheme that sends a
// fixed bearer token.
func WithSecurityBearerToken(scheme, token string) Option {
	return WithSecurityBearerTokenSource(scheme, TokenSourceFunc(func(context.Context) (string, error) {
		return token, nil
	}))
}

// WithSecurityBearerTokenSource configures a named security scheme that calls
// src for a bearer token. When src implements [ScopedTokenSource], the scopes
// required by the operation are passed to it.
func WithSecurityBearerTokenSource(scheme string, src TokenSource) Option {
	return func(cfg *config) error {
		if src == nil {
			return errors.New("client: security token source cannot be nil")
		}
		return addNamedAuth(cfg, scheme, namedAuth{tokenSource: src})
	}
}

// WithSecurityBasicAuth configures a named security scheme that sends HTTP
// basic authentication.
func WithSecurityBasicAuth(scheme, username, password string) Option {
	return func(cfg *config) error {
		return addNamedAuth(cfg, scheme, namedAuth{basic: &basicAuth{username: username, password: password}})
	}
}

// WithSecurityAPIKey configures a named security scheme that sends an API key
// in a header, query parameter, or cookie.
func WithSecurityAPIKey(scheme, in, name, value string) Option {
	return func(cfg *config) error {
		switch in {
		case "header", "query", "cookie":
		default:
			return fmt.Errorf("client: security API key location %q must be header, query, or cookie", in)
		}
		if name == "" {
			return errors.New("client: security API key name is required")
		}
		return addNamedAuth(cfg, scheme, namedAuth{apiKey: &apiKey{in: in, name: name, value: value}})
	}
}

func addNamedAuth(cfg *config, scheme string, auth namedAuth) error {
	if scheme == "" {
		return errors.New("client: security scheme name is required")
	}
	if cfg.security == nil {
		cfg.security = make(map[string]namedAuth)
	}
	if _, exists := cfg.security[scheme]; exists {
		return fmt.Errorf("client: security scheme %q is already configured", scheme)
	}
	cfg.security[scheme] = auth
	return nil
}

// applyAuth applies the operation's security requirements. A nil requirement
// list keeps the global authentication options. A non-nil empty list means the
// operation is explicitly unauthenticated.
func (c *Client) applyAuth(
	ctx context.Context,
	req Request,
	header http.Header,
	query url.Values,
	cookies *[]*http.Cookie,
) error {
	if req.Security != nil {
		if len(req.Security) == 0 {
			return nil
		}
		if len(c.security) > 0 {
			requirement, ok := c.selectSecurity(req.Security)
			if !ok {
				return errors.New("client: no configured credentials satisfy the security requirements")
			}
			for _, scheme := range requirement {
				if err := applyNamedAuth(ctx, c.security[scheme.Name], scheme.Scopes, header, query, cookies); err != nil {
					return err
				}
			}
			return nil
		}
	}
	return c.applyGlobalAuth(ctx, header, query, cookies)
}

func (c *Client) selectSecurity(alternatives [][]SecurityScheme) ([]SecurityScheme, bool) {
	for _, requirement := range alternatives {
		satisfied := true
		for _, scheme := range requirement {
			if _, ok := c.security[scheme.Name]; !ok {
				satisfied = false
				break
			}
		}
		if satisfied {
			return requirement, true
		}
	}
	return nil, false
}

func applyNamedAuth(
	ctx context.Context,
	auth namedAuth,
	scopes []string,
	header http.Header,
	query url.Values,
	cookies *[]*http.Cookie,
) error {
	switch {
	case auth.tokenSource != nil:
		if header.Get("Authorization") != "" {
			return nil
		}
		token, err := tokenForScopes(ctx, auth.tokenSource, scopes)
		if err != nil {
			return fmt.Errorf("client: get bearer token: %w", err)
		}
		if token != "" && header.Get("Authorization") == "" {
			header.Set("Authorization", "Bearer "+token)
		}
	case auth.basic != nil:
		if header.Get("Authorization") == "" {
			credentials := auth.basic.username + ":" + auth.basic.password
			header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(credentials)))
		}
	case auth.apiKey != nil:
		applyAPIKey(auth.apiKey, header, query, cookies)
	}
	return nil
}

func tokenForScopes(ctx context.Context, source TokenSource, scopes []string) (string, error) {
	if scoped, ok := source.(ScopedTokenSource); ok {
		return scoped.TokenScopes(ctx, scopes)
	}
	return source.Token(ctx)
}

// applyGlobalAuth applies the unnamed authentication options to every request.
func (c *Client) applyGlobalAuth(ctx context.Context, header http.Header, query url.Values, cookies *[]*http.Cookie) error {
	if header.Get("Authorization") == "" {
		switch {
		case c.tokenSource != nil:
			token, err := c.tokenSource.Token(ctx)
			if err != nil {
				return fmt.Errorf("client: get bearer token: %w", err)
			}
			if token != "" {
				header.Set("Authorization", "Bearer "+token)
			}
		case c.basic != nil:
			credentials := c.basic.username + ":" + c.basic.password
			header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(credentials)))
		}
	}

	if c.apiKey != nil {
		applyAPIKey(c.apiKey, header, query, cookies)
	}
	return nil
}

func applyAPIKey(apiKey *apiKey, header http.Header, query url.Values, cookies *[]*http.Cookie) {
	switch apiKey.in {
	case "header":
		if header.Get(apiKey.name) == "" {
			header.Set(apiKey.name, apiKey.value)
		}
	case "query":
		if query.Get(apiKey.name) == "" {
			query.Set(apiKey.name, apiKey.value)
		}
	case "cookie":
		found := false
		for _, cookie := range *cookies {
			if cookie != nil && cookie.Name == apiKey.name {
				found = true
				break
			}
		}
		if !found {
			*cookies = append(*cookies, &http.Cookie{Name: apiKey.name, Value: apiKey.value}) //nolint:gosec // request cookie, not browser storage
		}
	}
}
