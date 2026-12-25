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

func TestGeneratedEdgeCases(t *testing.T) {
	object := func(properties map[string]*openapi.Schema, required ...string) *openapi.Schema {
		return &openapi.Schema{
			Type:       openapi.Type{openapi.TypeObject},
			Required:   required,
			Properties: properties,
		}
	}
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Edge API", Version: "1.0.0"},
		Paths: openapi.Paths{
			"/upload": &openapi.PathItem{Post: &openapi.Operation{
				OperationID: "uploadFile",
				RequestBody: &openapi.RequestBody{
					Required: true,
					Content: map[string]*openapi.MediaType{
						"multipart/form-data": {Schema: object(map[string]*openapi.Schema{
							"name": {Type: openapi.Type{openapi.TypeString}},
							"file": {Type: openapi.Type{openapi.TypeString}, Format: "binary"},
						}, "name")},
					},
				},
				Responses: openapi.Responses{
					"200": {
						Description: "OK",
						Content: map[string]*openapi.MediaType{
							"text/plain": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
						},
					},
				},
			}},
			"/search": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "search",
				Parameters: []*openapi.Parameter{
					{
						Name: "filter", In: "query", Required: true, Style: "form", Explode: new(false),
						Schema: object(map[string]*openapi.Schema{
							"tag": {Type: openapi.Type{openapi.TypeString}},
						}),
					},
					{
						Name: "X-Filter", In: "header", Required: true,
						Schema: object(map[string]*openapi.Schema{
							"tag": {Type: openapi.Type{openapi.TypeString}},
						}),
					},
				},
				Responses: openapi.Responses{"204": {Description: "No Content"}},
			}},
			"/stream/{io}": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "streamFile",
				Parameters: []*openapi.Parameter{{
					Name: "io", In: "path", Required: true,
					Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
				}},
				Responses: openapi.Responses{
					"200": {
						Description: "Stream",
						Content: map[string]*openapi.MediaType{
							"application/octet-stream": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "binary"}},
						},
					},
				},
			}},
			"/cookies": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "cookieArray",
				Parameters: []*openapi.Parameter{{
					Name: "ids", In: "cookie", Required: true, Explode: new(false),
					Schema: &openapi.Schema{
						Type:  openapi.Type{openapi.TypeArray},
						Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
					},
				}},
				Responses: openapi.Responses{"204": {Description: "No Content"}},
			}},
		},
	}
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "edgeapi",
		Module:  "example.com/sdk/edgeapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	models, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	normalized := strings.Join(strings.Fields(string(models)), " ")
	for _, want := range []string{
		"func (c *Client) UploadFile(ctx context.Context, body *UploadFileRequest) (string, error)",
		"func (c *Client) Search(ctx context.Context, params *SearchParams) error",
		"func (c *Client) StreamFile(ctx context.Context, io2 string) (*zhclient.Stream, error)",
		"func (c *Client) CookieArray(ctx context.Context, params *CookieArrayParams) error",
	} {
		if !strings.Contains(normalized, want) {
			t.Errorf("client is missing %q:\n%s", want, models)
		}
	}

	source := `package edgeapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	zhclient "go.zerohttp.dev/client/v2"
)

func TestEdgeCases(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/upload":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("ok"))
		case "/search":
			if got := r.URL.Query().Get("filter"); got != "tag,true" {
				t.Errorf("filter = %q", got)
			}
			if got := r.Header.Get("X-Filter"); got != "tag,true" {
				t.Errorf("X-Filter = %q", got)
			}
			w.WriteHeader(http.StatusNoContent)
		case "/stream/value":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte("data"))
		case "/cookies":
			cookie, err := r.Cookie("ids")
			if err != nil {
				t.Errorf("cookie error = %v", err)
			} else if cookie.Value != "a,b" {
				t.Errorf("cookie = %q", cookie.Value)
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c, err := NewClient(zhclient.WithBaseURL(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	text, err := c.UploadFile(ctx, &UploadFileRequest{Name: "n"})
	if err != nil || text != "ok" {
		t.Fatalf("UploadFile() = %q, %v", text, err)
	}
	tag := "true"
	if err := c.Search(ctx, &SearchParams{
		Filter:  SearchParamsFilter{Tag: &tag},
		XFilter: SearchParamsXFilter{Tag: &tag},
	}); err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	stream, err := c.StreamFile(ctx, "value")
	if err != nil {
		t.Fatalf("StreamFile() error = %v", err)
	}
	data, err := io.ReadAll(stream.Body)
	_ = stream.Close()
	if err != nil || string(data) != "data" {
		t.Fatalf("StreamFile() = %q, %v", data, err)
	}
	if err := c.CookieArray(ctx, &CookieArrayParams{Ids: []string{"a", "b"}}); err != nil {
		t.Fatalf("CookieArray() error = %v", err)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "edge_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	clienttest.CompileGenerated(t, dir)
	clienttest.TestGenerated(t, dir)
}
