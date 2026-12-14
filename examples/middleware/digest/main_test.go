package main

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func digestValue(algorithm string, sum []byte) string {
	return algorithm + "=:" + base64.StdEncoding.EncodeToString(sum) + ":"
}

func TestSHA256Digests(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/").Build())
	sum := sha256.Sum256(w.Body.Bytes())
	want := digestValue("sha-256", sum[:])
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header("Content-Digest", want).
		Header("Repr-Digest", want)
}

func TestSHA512Digests(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/sha512").Build())
	sum := sha512.Sum512(w.Body.Bytes())
	want := digestValue("sha-512", sum[:])
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header("Content-Digest", want).
		Header("Repr-Digest", want)
}

func TestContentDigestOnly(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/content-only").Build())
	sum := sha256.Sum256(w.Body.Bytes())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header("Content-Digest", digestValue("sha-256", sum[:])).
		HeaderNotExists("Repr-Digest")
}
