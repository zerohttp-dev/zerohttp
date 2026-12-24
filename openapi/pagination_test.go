package openapi

import (
	"net/http"
	"testing"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/pagination"
)

type testPageRequest struct {
	pagination.Request
}

func TestCollectPaginated(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/items", Handler[testPageRequest, []testUserResp](
		Endpoint{OperationID: "listItems", Paginated: true},
		func(w http.ResponseWriter, r *http.Request, req *testPageRequest) (*[]testUserResp, error) {
			return &[]testUserResp{}, nil
		},
	))
	router.GET("/plain", Handler[NoBody, []testUserResp](
		Endpoint{OperationID: "listPlain"},
		func(w http.ResponseWriter, r *http.Request, req *NoBody) (*[]testUserResp, error) {
			return &[]testUserResp{}, nil
		},
	))

	doc, err := Collect(router, Config{Info: Info{Title: "Pagination API", Version: "1.0.0"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	paginated := doc.Paths["/items"].Get
	if paginated == nil {
		t.Fatal("missing /items operation")
	}
	response := paginated.Responses["200"]
	if response == nil {
		t.Fatal("missing 200 response")
	}
	for _, name := range []string{
		httpx.HeaderXTotal,
		httpx.HeaderXTotalPages,
		httpx.HeaderXPage,
		httpx.HeaderXPerPage,
		httpx.HeaderXPrevPage,
		httpx.HeaderXNextPage,
		httpx.HeaderLink,
	} {
		if response.Headers[name] == nil {
			t.Fatalf("missing pagination header %s", name)
		}
	}
	total := response.Headers[httpx.HeaderXTotal]
	if !total.Required || total.Schema == nil || len(total.Schema.Type) != 1 || total.Schema.Type[0] != TypeInteger {
		t.Fatalf("X-Total header = %+v", total)
	}
	if link := response.Headers[httpx.HeaderLink]; link.Schema == nil || link.Schema.Type[0] != TypeString {
		t.Fatalf("Link header = %+v", link)
	}

	names := make(map[string]bool, len(paginated.Parameters))
	for _, parameter := range paginated.Parameters {
		names[parameter.Name] = parameter.In == "query"
	}
	if !names["page"] || !names["per_page"] {
		t.Fatalf("pagination query parameters = %v", names)
	}

	plain := doc.Paths["/plain"].Get.Responses["200"]
	if len(plain.Headers) != 0 {
		t.Fatalf("plain response headers = %v", plain.Headers)
	}
}
