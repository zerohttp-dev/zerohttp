package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestLiveness(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/health/live").Build())
	zhtest.AssertWith(t, w).IsSuccess().Body("ok")
}

func TestReadiness(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/health/ready").Build())
	zhtest.AssertWith(t, w).IsSuccess().Body("ready")
}

func TestStartup(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/health/startup").Build())
	zhtest.AssertWith(t, w).IsSuccess().Body("ok")
}
