package main

import (
	"net/http"
	"sync"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestQuickRequest(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/quick").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "quick request completed")
}

func TestExcludedPath(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/unlimited").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "excluded from the bulkhead")
}

func TestConcurrencyLimit(t *testing.T) {
	const total = 7
	app := newApp()

	start := make(chan struct{})
	results := make(chan int, total)
	var wg sync.WaitGroup
	for range total {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/slow").Build())
			results <- w.Code
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	counts := make(map[int]int)
	for code := range results {
		counts[code]++
	}
	if counts[http.StatusOK] != 2 || counts[http.StatusServiceUnavailable] != 5 {
		t.Fatalf("expected 2 successes and 5 rejections, got %v", counts)
	}
}
