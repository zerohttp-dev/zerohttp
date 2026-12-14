package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

var noncePattern = regexp.MustCompile(`'nonce-([^']+)'`)

func TestNonceHeaderMatchesBody(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/nonce").Build())
	zhtest.AssertWith(t, w).IsSuccess()

	var body struct {
		Nonce string `json:"nonce"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode nonce response: %v", err)
	}
	if body.Nonce == "" {
		t.Fatal("empty nonce")
	}
	zhtest.AssertWith(t, w).
		HeaderContains(httpx.HeaderContentSecurityPolicy, "script-src 'nonce-"+body.Nonce+"'").
		HeaderContains(httpx.HeaderContentSecurityPolicy, "style-src 'nonce-"+body.Nonce+"'")
}

func TestNonceRenderedIntoPage(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).IsSuccess()

	csp := w.Header().Get(httpx.HeaderContentSecurityPolicy)
	match := noncePattern.FindStringSubmatch(csp)
	if len(match) != 2 {
		t.Fatalf("no nonce in CSP header %q", csp)
	}
	zhtest.AssertWith(t, w).
		BodyContains(`nonce="` + match[1] + `"`).
		BodyContains(match[1])
}

func TestNonceIsUniquePerRequest(t *testing.T) {
	request := func() string {
		w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/api/nonce").Build())
		var body struct {
			Nonce string `json:"nonce"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode nonce response: %v", err)
		}
		return body.Nonce
	}

	if first, second := request(), request(); first == "" || first == second {
		t.Fatalf("expected distinct nonces, got %q and %q", first, second)
	}
}
