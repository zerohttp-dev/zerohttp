package golang_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/openapi"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/clienttest"
	"go.zerohttp.dev/zerohttp/v2/pagination"
)

type paginationTestItem struct {
	ID string `json:"id"`
}

type paginationTestRequest struct {
	pagination.Request
}

func TestGeneratedPagination(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/items", openapi.Handler[paginationTestRequest, []paginationTestItem](
		openapi.Endpoint{OperationID: "listItems", Paginated: true},
		func(w http.ResponseWriter, r *http.Request, req *paginationTestRequest) (*[]paginationTestItem, error) {
			return &[]paginationTestItem{}, nil
		},
	))
	doc, err := openapi.Collect(router, openapi.Config{
		Info: openapi.Info{Title: "Pagination API", Version: "1.0.0"},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "paginationapi",
		Module:  "example.com/sdk/paginationapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	const source = `package paginationapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"

	zhclient "go.zerohttp.dev/client/v2"
	zhpagination "go.zerohttp.dev/client/v2/pagination"
)

func ptr[T any](v T) *T { return &v }

func TestPagination(t *testing.T) {
	var failPage atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page < 1 {
			page = 1
		}
		if failPage.Load() && page == 2 {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(` + "`" + `{"title":"boom","status":500}` + "`" + `))
			return
		}
		const total, perPage, totalPages = 5, 2, 3
		ids := []string{}
		start := (page-1)*perPage + 1
		for id := start; id < start+perPage && id <= total; id++ {
			ids = append(ids, strconv.Itoa(id))
		}
		header := w.Header()
		header.Set("X-Total", strconv.Itoa(total))
		header.Set("X-Total-Pages", strconv.Itoa(totalPages))
		header.Set("X-Page", strconv.Itoa(page))
		header.Set("X-Per-Page", strconv.Itoa(perPage))
		if page > 1 {
			header.Set("X-Prev-Page", strconv.Itoa(page-1))
		}
		if page < totalPages {
			header.Set("X-Next-Page", strconv.Itoa(page+1))
		}
		header.Set("Content-Type", "application/json")
		items := make([]map[string]string, 0, len(ids))
		for _, id := range ids {
			items = append(items, map[string]string{"id": id})
		}
		if err := json.NewEncoder(w).Encode(items); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	c, err := NewClient(zhclient.WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	params := &ListItemsParams{PerPage: ptr(int64(2))}
	result, err := c.ListItems(ctx, params)
	if err != nil {
		t.Fatal(err)
	}
	if result.XTotal != 5 || result.XTotalPages != 3 || result.XPage != 1 || result.XPerPage != 2 {
		t.Fatalf("typed headers = %+v", result)
	}
	info, err := result.Pagination()
	if err != nil {
		t.Fatal(err)
	}
	if !info.HasNext || info.NextPage != 2 || info.HasPrev {
		t.Fatalf("pagination info = %+v", info)
	}

	pages := 0
	items := 0
	for page, err := range c.ListItemsPages(ctx, params) {
		if err != nil {
			t.Fatal(err)
		}
		pages++
		items += len(page)
	}
	if pages != 3 || items != 5 {
		t.Fatalf("iterated %d pages and %d items", pages, items)
	}
	if params.Page != nil {
		t.Fatalf("caller params were modified: %+v", params)
	}

	all, err := zhpagination.Collect(c.ListItemsPages(ctx, params))
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 5 {
		t.Fatalf("collected %d items", len(all))
	}

	failPage.Store(true)
	partial, err := zhpagination.Collect(c.ListItemsPages(ctx, params))
	if err == nil {
		t.Fatal("expected page error")
	}
	if len(partial) != 2 {
		t.Fatalf("partial items = %d", len(partial))
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "pagination_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	clienttest.CompileGenerated(t, dir)
	vetGenerated(t, dir)
	clienttest.TestGenerated(t, dir)
}

func TestGeneratedPaginationArguments(t *testing.T) {
	pageHeaders := func() map[string]*openapi.Header {
		integer := func() *openapi.Schema {
			return &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}
		}
		return map[string]*openapi.Header{
			"X-Total":       {Schema: integer()},
			"X-Total-Pages": {Schema: integer()},
			"X-Page":        {Schema: integer()},
			"X-Per-Page":    {Schema: integer()},
		}
	}
	pageBody := func() *openapi.MediaType {
		return &openapi.MediaType{Schema: &openapi.Schema{
			Type: openapi.Type{openapi.TypeArray},
			Items: &openapi.Schema{
				Type:   openapi.Type{openapi.TypeString},
				Format: "date-time",
			},
		}}
	}
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Pagination API", Version: "1.0.0"},
		Paths: openapi.Paths{
			"/orgs/{orgID}/items": {Get: &openapi.Operation{
				OperationID: "listOrgItems",
				Parameters: []*openapi.Parameter{
					{Name: "orgID", In: "path", Required: true, Schema: &openapi.Schema{
						Type: openapi.Type{openapi.TypeString},
					}},
					{Name: "page", In: "query", Schema: &openapi.Schema{
						Type: openapi.Type{openapi.TypeInteger},
					}},
				},
				Responses: openapi.Responses{"200": {
					Description: "OK",
					Headers:     pageHeaders(),
					Content:     map[string]*openapi.MediaType{"application/json": pageBody()},
				}},
			}},
			"/search": {Post: &openapi.Operation{
				OperationID: "searchItems",
				Parameters: []*openapi.Parameter{
					{Name: "page", In: "query", Schema: &openapi.Schema{
						Type: openapi.Type{openapi.TypeInteger},
					}},
				},
				RequestBody: &openapi.RequestBody{
					Required: true,
					Content: map[string]*openapi.MediaType{"application/json": {Schema: &openapi.Schema{
						Type: openapi.Type{openapi.TypeObject},
						Properties: map[string]*openapi.Schema{
							"query": {Type: openapi.Type{openapi.TypeString}},
						},
					}}},
				},
				Responses: openapi.Responses{"200": {
					Description: "OK",
					Headers:     pageHeaders(),
					Content:     map[string]*openapi.MediaType{"application/json": pageBody()},
				}},
			}},
		},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "paginationapi",
		Module:  "example.com/sdk/paginationapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled generated path
	if err != nil {
		t.Fatal(err)
	}
	client := string(data)
	for _, want := range []string{
		"func (c *Client) ListOrgItemsPages(ctx context.Context, orgID string, params *ListOrgItemsParams) iter.Seq2[[]time.Time, error]",
		"func (c *Client) SearchItemsPages(ctx context.Context, params *SearchItemsParams, body *SearchItemsRequest) iter.Seq2[[]time.Time, error]",
		"c.ListOrgItems(ctx, orgID, next)",
		"c.SearchItems(ctx, next, body)",
	} {
		if !strings.Contains(client, want) {
			t.Errorf("client.gen.go does not contain %q:\n%s", want, client)
		}
	}
	clienttest.CompileGenerated(t, dir)
}

func TestGeneratedConditionalPagination(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/items", openapi.Handler[paginationTestRequest, []paginationTestItem](
		openapi.Endpoint{OperationID: "listItems", Paginated: true, Conditional: true},
		func(w http.ResponseWriter, r *http.Request, req *paginationTestRequest) (*[]paginationTestItem, error) {
			return &[]paginationTestItem{}, nil
		},
	))
	doc, err := openapi.Collect(router, openapi.Config{
		Info: openapi.Info{Title: "Pagination API", Version: "1.0.0"},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{
		Out:     dir,
		Package: "paginationapi",
		Module:  "example.com/sdk/paginationapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled generated path
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "func (c *Client) ListItemsPages") {
		t.Fatal("conditional pagination lost the Pages iterator")
	}
	const source = `package paginationapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	zhclient "go.zerohttp.dev/client/v2"
)

func TestConditionalPages(t *testing.T) {
	etag := ` + "`" + `"v1"` + "`" + `
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("ETag", etag)
		header.Set("X-Total", "5")
		header.Set("X-Total-Pages", "3")
		header.Set("X-Page", "1")
		header.Set("X-Per-Page", "2")
		header.Set("X-Next-Page", "2")
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		header.Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(` + "`" + `[{"id":"1"},{"id":"2"}]` + "`" + `))
	}))
	defer server.Close()

	c, err := NewClient(zhclient.WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	pages := 0
	for page, err := range c.ListItemsPages(context.Background(), &ListItemsParams{IfNoneMatch: &etag}) {
		if err != nil {
			t.Fatal(err)
		}
		_ = page
		pages++
	}
	if pages != 0 {
		t.Fatalf("yielded %d pages after a 304", pages)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "conditional_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	clienttest.CompileGenerated(t, dir)
	vetGenerated(t, dir)
	clienttest.TestGenerated(t, dir)
}
