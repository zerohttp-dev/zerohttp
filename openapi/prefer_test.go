package openapi

import (
	"net/http"
	"testing"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/httpx"
)

func TestCollectPrefer(t *testing.T) {
	router := zh.NewRouter()
	router.POST("/jobs", Handler[testIdempotentRequest, testUserResp](
		Endpoint{OperationID: "createJob", Prefer: true, Status: http.StatusAccepted},
		func(w http.ResponseWriter, r *http.Request, req *testIdempotentRequest) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))
	doc, err := Collect(router, Config{Info: Info{Title: "Prefer API", Version: "1.0.0"}})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	op := doc.Paths["/jobs"].Post
	var found bool
	for _, parameter := range op.Parameters {
		if parameter.In == "header" && parameter.Name == httpx.HeaderPrefer {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing Prefer parameter: %+v", op.Parameters)
	}
	applied := op.Responses["202"].Headers[httpx.HeaderPreferenceApplied]
	if applied == nil || applied.Schema == nil || applied.Schema.Type[0] != TypeString {
		t.Fatalf("Preference-Applied header = %+v", applied)
	}
}
