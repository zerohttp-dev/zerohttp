package openapi

import (
	"net/http"
	"testing"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/httpx"
)

type testIdempotentRequest struct {
	Name string `json:"name"`
}

func TestCollectIdempotent(t *testing.T) {
	router := zh.NewRouter()
	router.POST("/items", Handler[testIdempotentRequest, testUserResp](
		Endpoint{OperationID: "createItem", Idempotent: true, Status: http.StatusCreated},
		func(w http.ResponseWriter, r *http.Request, req *testIdempotentRequest) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	doc, err := Collect(router, Config{Info: Info{Title: "Idempotent API", Version: "1.0.0"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	op := doc.Paths["/items"].Post
	var key *Parameter
	for _, parameter := range op.Parameters {
		if parameter.In == "header" && parameter.Name == httpx.HeaderIdempotencyKey {
			key = parameter
		}
	}
	if key == nil {
		t.Fatalf("missing Idempotency-Key parameter: %+v", op.Parameters)
	}
	if key.Schema == nil || len(key.Schema.Type) != 1 || key.Schema.Type[0] != TypeString {
		t.Fatalf("Idempotency-Key schema = %+v", key.Schema)
	}
	replay := op.Responses["201"].Headers[httpx.HeaderXIdempotencyReplay]
	if replay == nil || replay.Schema == nil || replay.Schema.Type[0] != TypeBoolean {
		t.Fatalf("X-Idempotency-Replay header = %+v", replay)
	}
}

func TestCollectIdempotentAndPaginatedHeaders(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/items", Handler[NoBody, []testUserResp](
		Endpoint{OperationID: "listItems", Idempotent: true, Paginated: true},
		func(w http.ResponseWriter, r *http.Request, req *NoBody) (*[]testUserResp, error) {
			return &[]testUserResp{}, nil
		},
	))
	doc, err := Collect(router, Config{Info: Info{Title: "API", Version: "1.0.0"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	headers := doc.Paths["/items"].Get.Responses["200"].Headers
	for _, name := range []string{httpx.HeaderXIdempotencyReplay, httpx.HeaderXTotal, httpx.HeaderLink} {
		if headers[name] == nil {
			t.Fatalf("missing header %s: %+v", name, headers)
		}
	}
}
