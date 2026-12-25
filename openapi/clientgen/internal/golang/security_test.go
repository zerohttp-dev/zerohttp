package golang_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/clienttest"
)

func securityDocument() *openapi.Document {
	empty := func() openapi.Responses {
		return openapi.Responses{"204": {Description: "No Content"}}
	}
	return &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Security API", Version: "1.0.0"},
		Components: openapi.Components{
			SecuritySchemes: map[string]*openapi.SecurityScheme{
				"bearerAuth": {Type: "http", Scheme: "bearer"},
				"apiKeyAuth": {Type: "apiKey", In: "header", Name: "X-API-Key"},
				"oauth": {
					Type: "oauth2",
					Flows: &openapi.OAuthFlows{
						ClientCredentials: &openapi.OAuthFlow{
							TokenURL: "https://example.com/token",
							Scopes: map[string]string{
								"read:items":  "Read items",
								"write:items": "Write items",
							},
						},
					},
				},
			},
		},
		Security: []openapi.SecurityRequirement{{"apiKeyAuth": nil}},
		Paths: openapi.Paths{
			"/items": &openapi.PathItem{
				Get: &openapi.Operation{
					OperationID: "getItems",
					Security:    []openapi.SecurityRequirement{{"bearerAuth": nil}},
					Responses:   empty(),
				},
				Post: &openapi.Operation{
					OperationID: "createItem",
					Security:    []openapi.SecurityRequirement{{"oauth": []string{"write:items"}}},
					Responses:   empty(),
				},
			},
			"/public": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getPublic",
				Security:    []openapi.SecurityRequirement{},
				Responses:   empty(),
			}},
			"/either": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getEither",
				Security: []openapi.SecurityRequirement{
					{"bearerAuth": nil},
					{"apiKeyAuth": nil},
				},
				Responses: empty(),
			}},
			"/global": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getGlobal",
				Responses:   empty(),
			}},
			"/both": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getBoth",
				Security: []openapi.SecurityRequirement{
					{"bearerAuth": nil, "apiKeyAuth": nil},
				},
				Responses: empty(),
			}},
		},
	}
}

func TestGenerateSecurity(t *testing.T) {
	dir := t.TempDir()
	if err := clientgen.Generate(securityDocument(), clientgen.Options{
		Out:     dir,
		Package: "securityapi",
		Module:  "example.com/sdk/securityapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	client := string(data)
	normalized := strings.Join(strings.Fields(client), " ")
	for _, want := range []string{
		`const SecurityBearerAuth = "bearerAuth"`,
		`const SecurityAPIKeyAuth = "apiKeyAuth"`,
		`const SecurityOAuth = "oauth"`,
		`const ScopeOAuthReadItems = "read:items"`,
		`const ScopeOAuthWriteItems = "write:items"`,
		`{Name: "bearerAuth"}`,
		`{Name: "oauth", Scopes: []string{"write:items"}}`,
		`{Name: "apiKeyAuth"}`,
		`req.Security = [][]zhclient.SecurityScheme{}`,
	} {
		if !strings.Contains(normalized, want) {
			t.Errorf("client is missing %q:\n%s", want, client)
		}
	}

	const source = `package securityapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	zhclient "go.zerohttp.dev/client/v2"
)

type scopedSource struct {
	scopes []string
}

func (s *scopedSource) Token(context.Context) (string, error) {
	return "oauth-token", nil
}

func (s *scopedSource) TokenScopes(_ context.Context, scopes []string) (string, error) {
	s.scopes = append([]string(nil), scopes...)
	return "oauth-token", nil
}

func TestSecurity(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/items":
			switch r.Method {
			case http.MethodGet:
				if got := r.Header.Get("Authorization"); got != "Bearer token" && got != "Bearer global" {
					t.Errorf("GET /items Authorization = %q", got)
				}
				if got := r.Header.Get("X-API-Key"); got != "" {
					t.Errorf("GET /items X-API-Key = %q", got)
				}
			case http.MethodPost:
				if got := r.Header.Get("Authorization"); got != "Bearer oauth-token" {
					t.Errorf("POST /items Authorization = %q", got)
				}
			}
		case "/public":
			if got := r.Header.Get("Authorization"); got != "" {
				t.Errorf("public Authorization = %q", got)
			}
			if got := r.Header.Get("X-API-Key"); got != "" {
				t.Errorf("public X-API-Key = %q", got)
			}
		case "/either":
			authorization := r.Header.Get("Authorization")
			apiKey := r.Header.Get("X-API-Key")
			if authorization != "Bearer token" && apiKey != "key" {
				t.Errorf("either credentials = %q / %q", authorization, apiKey)
			}
		case "/global":
			if got := r.Header.Get("X-API-Key"); got != "key" {
				t.Errorf("global X-API-Key = %q", got)
			}
		case "/both":
			if got := r.Header.Get("Authorization"); got != "Bearer token" {
				t.Errorf("both Authorization = %q", got)
			}
			if got := r.Header.Get("X-API-Key"); got != "key" {
				t.Errorf("both X-API-Key = %q", got)
			}
		default:
			http.NotFound(w, r)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	source := &scopedSource{}
	c, err := NewClient(
		zhclient.WithBaseURL(srv.URL),
		zhclient.WithSecurityBearerToken("bearerAuth", "token"),
		zhclient.WithSecurityAPIKey("apiKeyAuth", "header", "X-API-Key", "key"),
		zhclient.WithSecurityBearerTokenSource("oauth", source),
	)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := c.GetItems(ctx); err != nil {
		t.Fatalf("GetItems() error = %v", err)
	}
	if err := c.CreateItem(ctx); err != nil {
		t.Fatalf("CreateItem() error = %v", err)
	}
	if !reflect.DeepEqual(source.scopes, []string{"write:items"}) {
		t.Fatalf("scopes = %v", source.scopes)
	}
	if err := c.GetPublic(ctx); err != nil {
		t.Fatalf("GetPublic() error = %v", err)
	}
	if err := c.GetEither(ctx); err != nil {
		t.Fatalf("GetEither() error = %v", err)
	}

	apiOnly, err := NewClient(
		zhclient.WithBaseURL(srv.URL),
		zhclient.WithSecurityAPIKey("apiKeyAuth", "header", "X-API-Key", "key"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := apiOnly.GetEither(ctx); err != nil {
		t.Fatalf("apiOnly GetEither() error = %v", err)
	}
	if err := c.GetGlobal(ctx); err != nil {
		t.Fatalf("GetGlobal() error = %v", err)
	}
	if err := c.GetBoth(ctx); err != nil {
		t.Fatalf("GetBoth() error = %v", err)
	}

	global, err := NewClient(zhclient.WithBaseURL(srv.URL), zhclient.WithBearerToken("global"))
	if err != nil {
		t.Fatal(err)
	}
	if err := global.GetItems(ctx); err != nil {
		t.Fatalf("global GetItems() error = %v", err)
	}

	missing, err := NewClient(
		zhclient.WithBaseURL(srv.URL),
		zhclient.WithSecurityAPIKey("apiKeyAuth", "header", "X-API-Key", "key"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := missing.GetItems(ctx); err == nil {
		t.Fatal("GetItems() succeeded without the required scheme")
	}
	partial, err := NewClient(
		zhclient.WithBaseURL(srv.URL),
		zhclient.WithSecurityBearerToken("bearerAuth", "token"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := partial.GetBoth(ctx); err == nil {
		t.Fatal("GetBoth() succeeded without every scheme in the AND requirement")
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "security_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}

	clienttest.CompileGenerated(t, dir)
	clienttest.TestGenerated(t, dir)
}
