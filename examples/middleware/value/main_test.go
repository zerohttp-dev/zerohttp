package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestValuesInjectedIntoHandler(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/user").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("user_id", 123).
		JSONPathEqual("role", "admin")
}
