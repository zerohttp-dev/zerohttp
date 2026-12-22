package fixture

import (
	"io"
	"net/http"
	"time"
)

// nestedResult performs a self-request to another fixture route and reports the
// nested response. Used by concurrency-limit cases where the outer request
// holds the limiter slot.
func (s *State) nestedResult(w http.ResponseWriter, r *http.Request, path string, headers map[string]string) {
	status, retryAfter, body := s.selfRequest(r, path, headers)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"inner_status":      status,
		"inner_retry_after": retryAfter,
		"inner_body":        body,
	})
}

func (s *State) selfRequest(r *http.Request, path string, headers map[string]string) (int, string, string) {
	ctx := r.Context()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+r.Host+path, nil)
	if err != nil {
		return 0, "", err.Error()
	}
	req.Header.Set("Accept", "application/json")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err.Error()
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header.Get("Retry-After"), string(body)
}

func (s *State) bulkheadNested(w http.ResponseWriter, r *http.Request) {
	s.nestedResult(w, r, "/tests/bulkhead/inner", nil)
}

func (s *State) bulkheadQueued(w http.ResponseWriter, r *http.Request) {
	s.nestedResult(w, r, "/tests/bulkhead/queue-inner", nil)
}

func (s *State) bulkheadExcluded(w http.ResponseWriter, r *http.Request) {
	s.nestedResult(w, r, "/tests/bulkhead/excluded-inner", nil)
}

func (s *State) bulkheadCustom(w http.ResponseWriter, r *http.Request) {
	s.nestedResult(w, r, "/tests/bulkhead/custom-inner", nil)
}

func (s *State) loadshedNested(w http.ResponseWriter, r *http.Request) {
	s.nestedResult(w, r, "/tests/loadshed/inner", nil)
}

func (s *State) loadshedProbe(w http.ResponseWriter, r *http.Request) {
	s.nestedResult(w, r, "/tests/loadshed/probe-inner", map[string]string{"X-Priority": "high"})
}

func (s *State) loadshedExcluded(w http.ResponseWriter, r *http.Request) {
	s.nestedResult(w, r, "/tests/loadshed/excluded-inner", nil)
}

func (s *State) loadshedCustom(w http.ResponseWriter, r *http.Request) {
	s.nestedResult(w, r, "/tests/loadshed/custom-inner", nil)
}

func (s *State) bulkheadIncluded(w http.ResponseWriter, r *http.Request) {
	s.nestedResult(w, r, "/tests/bulkhead/included/inner", nil)
}

func (s *State) bulkheadIncludedOutside(w http.ResponseWriter, r *http.Request) {
	s.nestedResult(w, r, "/tests/bulkhead/included-outside-inner", nil)
}

func (s *State) bulkheadNoRetry(w http.ResponseWriter, r *http.Request) {
	s.nestedResult(w, r, "/tests/bulkhead/no-retry-inner", nil)
}

func (s *State) bulkheadWildSkip(w http.ResponseWriter, r *http.Request) {
	s.nestedResult(w, r, "/tests/bulkhead/wild/skip/inner", nil)
}

func (s *State) bulkheadWildNested(w http.ResponseWriter, r *http.Request) {
	s.nestedResult(w, r, "/tests/bulkhead/wild/inner", nil)
}

func (s *State) loadshedIncluded(w http.ResponseWriter, r *http.Request) {
	s.nestedResult(w, r, "/tests/loadshed/included/inner", nil)
}

func (s *State) loadshedIncludedOutside(w http.ResponseWriter, r *http.Request) {
	s.nestedResult(w, r, "/tests/loadshed/included-outside-inner", nil)
}

func (s *State) loadshedNoRetry(w http.ResponseWriter, r *http.Request) {
	s.nestedResult(w, r, "/tests/loadshed/no-retry-inner", nil)
}

func (s *State) loadshedNoProbe(w http.ResponseWriter, r *http.Request) {
	s.nestedResult(w, r, "/tests/loadshed/no-probe-inner", map[string]string{"X-Priority": "high"})
}

func (s *State) loadshedLow(w http.ResponseWriter, r *http.Request) {
	s.nestedResult(w, r, "/tests/loadshed/low-inner", nil)
}
