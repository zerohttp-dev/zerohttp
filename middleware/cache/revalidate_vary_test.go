package cache

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

func TestCache_RevalidationWaitersCheckVary(t *testing.T) {
	release := make(chan struct{})
	entered := make(chan struct{})
	var once sync.Once

	origin := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := r.Header.Get("X-Auth-User")
		w.Header().Set(httpx.HeaderCacheControl, "public, no-cache")
		if user == "" {
			w.Header().Set(httpx.HeaderETag, `"public"`)
			if r.Header.Get(httpx.HeaderIfNoneMatch) == `"public"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			_, _ = w.Write([]byte("public page"))
			return
		}

		once.Do(func() {
			close(entered)
			<-release
		})
		w.Header().Set(httpx.HeaderVary, "X-Auth-User")
		w.Header().Set(httpx.HeaderETag, fmt.Sprintf(`"user-%s"`, user))
		_, _ = fmt.Fprintf(w, "account page for %s", user)
	})

	h := New(Config{DefaultTTL: time.Minute})(origin)

	get := func(user string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
		if user != "" {
			req.Header.Set("X-Auth-User", user)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	if got := get("").Body.String(); got != "public page" {
		t.Fatalf("anonymous fill = %q, want %q", got, "public page")
	}

	var wg sync.WaitGroup
	wg.Go(func() {
		get("alice") // revalidation leader, blocked in the origin
	})

	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("leader did not reach the origin")
	}

	type result struct {
		user string
		body string
	}
	results := make(chan result, 2)
	for _, user := range []string{"mallory", ""} {
		wg.Go(func() {
			results <- result{user: user, body: get(user).Body.String()}
		})
	}

	// Let the waiters join the in-flight revalidation before releasing it.
	time.Sleep(100 * time.Millisecond)
	close(release)
	wg.Wait()
	close(results)

	for res := range results {
		switch res.user {
		case "mallory":
			if res.body != "account page for mallory" {
				t.Errorf("mallory got %q, want her own response", res.body)
			}
		case "":
			if res.body != "public page" {
				t.Errorf("anonymous waiter got %q, want the public response", res.body)
			}
		}
	}
}
