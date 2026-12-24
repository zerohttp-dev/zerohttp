package openapi

import (
	"net/http"
	"strconv"
	"testing"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/httpx"
)

func TestCollectConditional(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/items/{id}", Handler[testUserReq, testUserResp](
		Endpoint{OperationID: "getItem", Conditional: true},
		func(w http.ResponseWriter, r *http.Request, req *testUserReq) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))
	doc, err := Collect(router, Config{Info: Info{Title: "Conditional API", Version: "1.0.0"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	op := doc.Paths["/items/{id}"].Get
	headers := make(map[string]bool)
	for _, parameter := range op.Parameters {
		if parameter.In == "header" {
			headers[parameter.Name] = true
		}
	}
	for _, name := range []string{httpx.HeaderIfNoneMatch, httpx.HeaderIfMatch} {
		if !headers[name] {
			t.Fatalf("missing conditional parameter %s: %+v", name, op.Parameters)
		}
	}
	success := op.Responses["200"]
	if success.Headers[httpx.HeaderETag] == nil {
		t.Fatalf("success has no ETag header: %+v", success.Headers)
	}
	notModified := op.Responses["304"]
	if notModified == nil || notModified.Headers[httpx.HeaderETag] == nil {
		t.Fatalf("304 response = %+v", notModified)
	}
	if notModified.Content != nil {
		t.Fatalf("304 response content = %+v", notModified.Content)
	}
	precondition := op.Responses[strconv.Itoa(http.StatusPreconditionFailed)]
	if precondition == nil || precondition.Content[httpx.MIMEApplicationProblemJSON] == nil {
		t.Fatalf("412 response = %+v", precondition)
	}
}
