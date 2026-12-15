package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/middleware/hmacauth"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func newHMACTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	middleware := hmacauth.New(hmacauth.Config{
		CredentialStore: func(accessKey string) []string {
			if accessKey == accessKeyID {
				return []string{secretKey}
			}
			return nil
		},
		AllowPresignedURLs: true,
	})
	jsonHandler := func(message string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"message":"` + message + `"}`))
		}
	}

	mux := http.NewServeMux()
	mux.Handle("/api/data", middleware(jsonHandler("Hello from protected API")))
	mux.Handle("/api/download", middleware(jsonHandler("Download access granted")))

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func TestRunAgainstHMACServer(t *testing.T) {
	server := newHMACTestServer(t)
	results := run(server.URL)

	if len(results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(results))
	}
	for _, result := range results {
		if result.err != nil {
			t.Fatalf("%s failed: %v", result.label, result.err)
		}
	}

	zhtest.AssertEqual(t, http.StatusUnauthorized, results[0].status)
	zhtest.AssertEqual(t, http.StatusOK, results[1].status)
	zhtest.AssertContains(t, results[1].body, "Hello from protected API")
	zhtest.AssertEqual(t, http.StatusOK, results[2].status)
	zhtest.AssertContains(t, results[2].body, "Download access granted")
}
