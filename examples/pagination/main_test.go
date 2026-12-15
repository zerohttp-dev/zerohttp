package main

import (
	"encoding/json"
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func decodeProducts(t *testing.T, body []byte) []Product {
	t.Helper()
	var products []Product
	if err := json.Unmarshal(body, &products); err != nil {
		t.Fatalf("decode products: %v", err)
	}
	return products
}

func TestDefaultPagination(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/products").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header(httpx.HeaderXTotal, "100").
		Header(httpx.HeaderXTotalPages, "4").
		Header(httpx.HeaderXPage, "1").
		Header(httpx.HeaderXPerPage, "25").
		Header(httpx.HeaderXNextPage, "2").
		HeaderContains(httpx.HeaderLink, `rel="next"`)

	products := decodeProducts(t, w.Body.Bytes())
	if len(products) != 25 || products[0].ID != 1 || products[24].ID != 25 {
		t.Fatalf("unexpected page contents: len=%d first=%d last=%d", len(products), products[0].ID, products[len(products)-1].ID)
	}
}

func TestSecondPage(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/products?page=2&per_page=10").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header(httpx.HeaderXPage, "2").
		Header(httpx.HeaderXPerPage, "10").
		Header(httpx.HeaderXPrevPage, "1").
		Header(httpx.HeaderXNextPage, "3")

	products := decodeProducts(t, w.Body.Bytes())
	if len(products) != 10 || products[0].ID != 11 || products[9].ID != 20 {
		t.Fatalf("unexpected page contents: len=%d first=%d last=%d", len(products), products[0].ID, products[len(products)-1].ID)
	}
}

func TestPageBeyondRange(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/products?page=100").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		Header(httpx.HeaderXTotal, "100")

	products := decodeProducts(t, w.Body.Bytes())
	if len(products) != 0 {
		t.Fatalf("expected empty page, got %d products", len(products))
	}
}

func TestSearch(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/products/search?q=Product%20100").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("total", 1).
		JSONPathEqual("results.0.id", 100)

	w = zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/products/search?q=does-not-exist").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("total", 0)
}

func TestInvalidPageSize(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/products?per_page=abc").Build())
	zhtest.AssertWith(t, w).Status(http.StatusBadRequest)
}
