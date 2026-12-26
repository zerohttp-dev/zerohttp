package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type sessionState struct {
	mu sync.Mutex

	accessCounter int
	accessToken   string
	refreshToken  string
	accessValid   bool

	refreshStatus int
	refreshCount  int

	csrfToken        string
	csrfCounter      int
	csrfFetches      int
	alwaysRejectCSRF bool

	noteCalls   int
	publicCalls int
}

func (s *sessionState) expireAccess() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.accessValid = false
}

func (s *sessionState) setRefreshStatus(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshStatus = status
}

func (s *sessionState) invalidateCSRF() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.csrfToken = "stale"
}

func (s *sessionState) rejectCSRF(always bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.alwaysRejectCSRF = always
}

func (s *sessionState) refreshCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.refreshCount
}

func (s *sessionState) csrfFetchCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.csrfFetches
}

func (s *sessionState) noteAttempts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.noteCalls
}

func (s *sessionState) publicAttempts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.publicCalls
}

func (s *sessionState) issueCSRF(w http.ResponseWriter, countFetch bool) {
	s.mu.Lock()
	if countFetch {
		s.csrfFetches++
	}
	s.csrfCounter++
	token := fmt.Sprintf("csrf-%d", s.csrfCounter)
	s.csrfToken = token
	s.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     "csrf_token",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	w.Header().Set("X-CSRF-Token", token)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"token": token})
}

func (s *sessionState) rotateCSRF(w http.ResponseWriter) {
	s.mu.Lock()
	s.csrfCounter++
	token := fmt.Sprintf("csrf-%d", s.csrfCounter)
	s.csrfToken = token
	s.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     "csrf_token",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	w.Header().Set("X-CSRF-Token", token)
	w.WriteHeader(http.StatusNoContent)
}

func (s *sessionState) checkCSRF(w http.ResponseWriter, r *http.Request) bool {
	s.mu.Lock()
	expected := s.csrfToken
	reject := s.alwaysRejectCSRF
	s.mu.Unlock()

	if reject {
		writeProblem(w, http.StatusForbidden, "Forbidden", "CSRF token is missing or invalid")
		return false
	}

	token := r.Header.Get("X-CSRF-Token")
	cookie, err := r.Cookie("csrf_token")
	if token == "" || err != nil || cookie.Value != token || token != expected {
		writeProblem(w, http.StatusForbidden, "Forbidden", "CSRF token is missing or invalid")
		return false
	}

	return true
}

func (s *sessionState) authorized(r *http.Request) bool {
	s.mu.Lock()
	valid := s.accessValid
	expected := s.accessToken
	s.mu.Unlock()

	if !valid || expected == "" {
		return false
	}
	cookie, err := r.Cookie("access_token")

	return err == nil && cookie.Value == expected
}

func (s *sessionState) login(w http.ResponseWriter) {
	s.mu.Lock()
	s.accessCounter++
	s.accessToken = fmt.Sprintf("access-%d", s.accessCounter)
	s.refreshToken = fmt.Sprintf("refresh-%d", s.accessCounter)
	s.accessValid = true
	access := s.accessToken
	refresh := s.refreshToken
	s.mu.Unlock()

	setAuthCookies(w, access, refresh)
	writeJSON(w, http.StatusOK, map[string]any{"id": 1, "name": "Ada"})
}

func (s *sessionState) refresh(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.refreshCount++
	status := s.refreshStatus
	expected := s.refreshToken
	s.mu.Unlock()

	if status != 0 {
		detail := "session refresh unavailable"
		if status == http.StatusUnauthorized {
			detail = "Invalid or expired refresh token."
		}
		writeProblem(w, status, http.StatusText(status), detail)
		return
	}

	cookie, err := r.Cookie("refresh_token")
	if err != nil || cookie.Value != expected {
		writeProblem(w, http.StatusUnauthorized, "Unauthorized", "Invalid or expired refresh token.")
		return
	}

	s.mu.Lock()
	s.accessCounter++
	s.accessToken = fmt.Sprintf("access-%d", s.accessCounter)
	s.refreshToken = fmt.Sprintf("refresh-%d", s.accessCounter)
	s.accessValid = true
	access := s.accessToken
	refresh := s.refreshToken
	s.mu.Unlock()

	setAuthCookies(w, access, refresh)
	w.WriteHeader(http.StatusNoContent)
}

func setAuthCookies(w http.ResponseWriter, access, refresh string) {
	http.SetCookie(w, &http.Cookie{
		Name:     "access_token",
		Value:    access,
		Path:     "/api",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     "refresh_token",
		Value:    refresh,
		Path:     "/api/auth",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func writeProblem(w http.ResponseWriter, status int, title, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type":   "about:blank",
		"title":  title,
		"status": status,
		"detail": detail,
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func newSessionServer(t *testing.T) (*httptest.Server, *sessionState) {
	t.Helper()
	state := &sessionState{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/csrf":
			state.issueCSRF(w, true)
		case r.Method == http.MethodGet && r.URL.Path == "/api/csrf/rotate":
			state.rotateCSRF(w)
		case r.Method == http.MethodGet && r.URL.Path == "/api/ping":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/api/public":
			state.mu.Lock()
			state.publicCalls++
			state.mu.Unlock()
			if !state.checkCSRF(w, r) {
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/api/auth/login":
			if !state.checkCSRF(w, r) {
				return
			}
			var body struct {
				Fail bool `json:"fail"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Fail {
				writeProblem(w, http.StatusUnauthorized, "Unauthorized", "invalid credentials")
				return
			}
			state.login(w)
		case r.Method == http.MethodPost && r.URL.Path == "/api/auth/refresh":
			if !state.checkCSRF(w, r) {
				return
			}
			state.refresh(w, r)
		case r.Method == http.MethodGet && r.URL.Path == "/api/me":
			if !state.authorized(r) {
				writeProblem(w, http.StatusUnauthorized, "Unauthorized", "access token expired")
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"id": 1, "name": "Ada"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/notes":
			state.mu.Lock()
			state.noteCalls++
			state.mu.Unlock()
			if !state.authorized(r) {
				writeProblem(w, http.StatusUnauthorized, "Unauthorized", "access token expired")
				return
			}
			if !state.checkCSRF(w, r) {
				return
			}
			writeJSON(w, http.StatusCreated, map[string]any{"id": 1, "title": "note"})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	return srv, state
}

func newSessionClient(t *testing.T, baseURL string, extra ...Option) (*Client, *atomic.Int32) {
	t.Helper()
	var unauthorized atomic.Int32
	opts := []Option{
		WithBaseURL(baseURL),
		WithCookieAuth(),
		WithCSRF(CSRFConfig{TokenPath: "/api/csrf"}),
		WithSessionRefresh(RefreshConfig{
			Path:      "/api/auth/refresh",
			AuthPaths: []string{"/api/auth/login"},
		}),
		WithUnauthorizedHandler(func() {
			unauthorized.Add(1)
		}),
	}
	opts = append(opts, extra...)
	c, err := New(opts...)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	return c, &unauthorized
}

func login(t *testing.T, c *Client) {
	t.Helper()
	var user struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}
	err := c.Do(context.Background(), Request{
		Method: http.MethodPost,
		Path:   "/api/auth/login",
		JSON:   map[string]string{"email": "ada@example.com", "password": "secret"},
	}, &user)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if user.ID != 1 || user.Name != "Ada" {
		t.Fatalf("user = %+v", user)
	}
}

func TestSessionFlow(t *testing.T) {
	srv, state := newSessionServer(t)
	c, unauthorized := newSessionClient(t, srv.URL)
	ctx := context.Background()

	login(t, c)
	if got := state.csrfFetchCalls(); got != 1 {
		t.Fatalf("csrf fetches = %d, want 1", got)
	}
	if c.CSRFToken() == "" {
		t.Fatal("CSRF token is empty")
	}

	var me struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}
	if err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/api/me"}, &me); err != nil {
		t.Fatalf("me: %v", err)
	}

	state.expireAccess()
	if err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/api/me"}, &me); err != nil {
		t.Fatalf("me after expiry: %v", err)
	}
	if got := state.refreshCalls(); got != 1 {
		t.Errorf("refresh calls = %d, want 1", got)
	}
	if got := unauthorized.Load(); got != 0 {
		t.Errorf("unauthorized calls = %d, want 0", got)
	}

	var note struct {
		ID    int    `json:"id"`
		Title string `json:"title"`
	}
	if err := c.Do(ctx, Request{
		Method: http.MethodPost,
		Path:   "/api/notes",
		JSON:   map[string]string{"title": "note"},
	}, &note); err != nil {
		t.Fatalf("create note: %v", err)
	}
	if note.ID != 1 || note.Title != "note" {
		t.Fatalf("note = %+v", note)
	}
}

func TestSessionRefreshFailure(t *testing.T) {
	srv, state := newSessionServer(t)
	c, unauthorized := newSessionClient(t, srv.URL)
	ctx := context.Background()
	login(t, c)

	state.expireAccess()
	state.setRefreshStatus(http.StatusUnauthorized)
	err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/api/me"}, nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("error = %v, want 401", err)
	}
	if got := unauthorized.Load(); got != 1 {
		t.Errorf("unauthorized calls = %d, want 1", got)
	}

	state.setRefreshStatus(http.StatusServiceUnavailable)
	state.expireAccess()
	err = c.Do(ctx, Request{Method: http.MethodGet, Path: "/api/me"}, nil)
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("error = %v, want 401", err)
	}
	if got := unauthorized.Load(); got != 1 {
		t.Errorf("unauthorized calls = %d, want 1", got)
	}
	if got := state.refreshCalls(); got != 2 {
		t.Errorf("refresh calls = %d, want 2", got)
	}
}

func TestAuthPathDoesNotRefresh(t *testing.T) {
	srv, state := newSessionServer(t)
	c, unauthorized := newSessionClient(t, srv.URL)

	err := c.Do(context.Background(), Request{
		Method: http.MethodPost,
		Path:   "/api/auth/login",
		JSON:   map[string]any{"fail": true},
	}, nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("error = %v, want 401", err)
	}
	if got := state.refreshCalls(); got != 0 {
		t.Errorf("refresh calls = %d, want 0", got)
	}
	if got := unauthorized.Load(); got != 0 {
		t.Errorf("unauthorized calls = %d, want 0", got)
	}
	if got := state.csrfFetchCalls(); got != 1 {
		t.Errorf("csrf fetches = %d, want 1", got)
	}
}

func TestRefreshSingleFlight(t *testing.T) {
	srv, state := newSessionServer(t)
	c, unauthorized := newSessionClient(t, srv.URL)
	login(t, c)
	state.expireAccess()

	const workers = 8
	start := make(chan struct{})
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			<-start
			var me struct {
				ID int `json:"id"`
			}
			errs <- c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/api/me"}, &me)
		})
	}
	close(start)
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Errorf("concurrent me: %v", err)
		}
	}
	if got := state.refreshCalls(); got != 1 {
		t.Errorf("refresh calls = %d, want 1", got)
	}
	if got := unauthorized.Load(); got != 0 {
		t.Errorf("unauthorized calls = %d, want 0", got)
	}
}

func TestCSRFRetryOn403(t *testing.T) {
	srv, state := newSessionServer(t)
	c, _ := newSessionClient(t, srv.URL)
	login(t, c)
	if got := state.csrfFetchCalls(); got != 1 {
		t.Fatalf("csrf fetches = %d before retry, want 1", got)
	}

	state.invalidateCSRF()
	var note struct {
		ID int `json:"id"`
	}
	err := c.Do(context.Background(), Request{
		Method: http.MethodPost,
		Path:   "/api/notes",
		JSON:   map[string]string{"title": "note"},
	}, &note)
	if err != nil {
		t.Fatalf("create note: %v", err)
	}
	if note.ID != 1 {
		t.Fatalf("note = %+v", note)
	}
	if got := state.noteAttempts(); got != 2 {
		t.Errorf("note attempts = %d, want 2", got)
	}
	if got := state.csrfFetchCalls(); got != 2 {
		t.Errorf("csrf fetches = %d, want 2", got)
	}
}

func TestCSRFRotatedHeader(t *testing.T) {
	srv, state := newSessionServer(t)
	c, _ := newSessionClient(t, srv.URL)
	login(t, c)

	if err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/api/csrf/rotate"}, nil); err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if got := c.CSRFToken(); got != "csrf-2" {
		t.Fatalf("CSRF token = %q, want csrf-2", got)
	}

	var note struct {
		ID int `json:"id"`
	}
	if err := c.Do(context.Background(), Request{
		Method: http.MethodPost,
		Path:   "/api/notes",
		JSON:   map[string]string{"title": "note"},
	}, &note); err != nil {
		t.Fatalf("create note: %v", err)
	}
	if got := state.noteAttempts(); got != 1 {
		t.Errorf("note attempts = %d, want 1", got)
	}
	if got := state.csrfFetchCalls(); got != 1 {
		t.Errorf("csrf fetches = %d, want 1", got)
	}
}

func TestCSRFConcurrentLazyFetch(t *testing.T) {
	srv, state := newSessionServer(t)
	c, _ := newSessionClient(t, srv.URL)

	const workers = 8
	start := make(chan struct{})
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			<-start
			errs <- c.Do(context.Background(), Request{Method: http.MethodPost, Path: "/api/public"}, nil)
		})
	}
	close(start)
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Errorf("concurrent public request: %v", err)
		}
	}
	if got := state.csrfFetchCalls(); got != 1 {
		t.Errorf("csrf fetches = %d, want 1", got)
	}
	if got := state.publicAttempts(); got != workers {
		t.Errorf("public attempts = %d, want %d", got, workers)
	}
}

func TestCSRFMaxRetries(t *testing.T) {
	srv, state := newSessionServer(t)
	c, _ := newSessionClient(t, srv.URL, WithCSRF(CSRFConfig{
		TokenPath:  "/api/csrf",
		MaxRetries: 2,
	}))
	state.rejectCSRF(true)

	err := c.Do(context.Background(), Request{Method: http.MethodPost, Path: "/api/public"}, nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusForbidden {
		t.Fatalf("error = %v, want 403", err)
	}
	if got := state.publicAttempts(); got != 3 {
		t.Errorf("public attempts = %d, want 3", got)
	}
	if got := state.csrfFetchCalls(); got != 3 {
		t.Errorf("csrf fetches = %d, want 3", got)
	}
}

func TestCSRFSafeMethod(t *testing.T) {
	srv, state := newSessionServer(t)
	c, _ := New(
		WithBaseURL(srv.URL),
		WithCookieAuth(),
		WithCSRF(CSRFConfig{TokenPath: "/api/csrf"}),
	)
	if err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/api/ping"}, nil); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if got := state.csrfFetchCalls(); got != 0 {
		t.Fatalf("csrf fetches = %d, want 0", got)
	}
	if err := c.Do(context.Background(), Request{Method: http.MethodPost, Path: "/api/public"}, nil); err != nil {
		t.Fatalf("public: %v", err)
	}
	if got := state.csrfFetchCalls(); got != 1 {
		t.Errorf("csrf fetches = %d, want 1", got)
	}
}

func TestManualFetchAndRefresh(t *testing.T) {
	srv, state := newSessionServer(t)
	c, _ := newSessionClient(t, srv.URL)
	if err := c.FetchCSRFToken(context.Background()); err != nil {
		t.Fatalf("FetchCSRFToken: %v", err)
	}
	if c.CSRFToken() == "" {
		t.Fatal("CSRF token is empty")
	}
	login(t, c)
	state.expireAccess()
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if got := state.refreshCalls(); got != 1 {
		t.Errorf("refresh calls = %d, want 1", got)
	}
	var me struct {
		ID int `json:"id"`
	}
	if err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/api/me"}, &me); err != nil {
		t.Fatalf("me: %v", err)
	}
	if got := state.refreshCalls(); got != 1 {
		t.Errorf("refresh calls = %d after me, want 1", got)
	}
}

func TestSessionWithoutExplicitCookieAuth(t *testing.T) {
	srv, state := newSessionServer(t)
	c, err := New(
		WithBaseURL(srv.URL),
		WithCSRF(CSRFConfig{TokenPath: "/api/csrf"}),
		WithSessionRefresh(RefreshConfig{Path: "/api/auth/refresh"}),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if c.HTTPClient().Jar == nil {
		t.Fatal("CSRF and refresh did not create a cookie jar")
	}
	login(t, c)
	state.expireAccess()
	var me struct {
		ID int `json:"id"`
	}
	if err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/api/me"}, &me); err != nil {
		t.Fatalf("me: %v", err)
	}
	if got := state.refreshCalls(); got != 1 {
		t.Errorf("refresh calls = %d, want 1", got)
	}
}

func TestSessionFeaturesIgnoreForeignBaseURL(t *testing.T) {
	var mainCalls atomic.Int32
	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mainCalls.Add(1)
		http.NotFound(w, r)
	}))
	t.Cleanup(main.Close)

	var foreignCalls atomic.Int32
	var foreignCSRF atomic.Bool
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		foreignCalls.Add(1)
		if r.Header.Get("X-CSRF-Token") != "" {
			foreignCSRF.Store(true)
		}
		writeProblem(w, http.StatusUnauthorized, "Unauthorized", "foreign")
	}))
	t.Cleanup(foreign.Close)

	var unauthorized atomic.Int32
	c, err := New(
		WithBaseURL(main.URL),
		WithCSRF(CSRFConfig{TokenPath: "/api/csrf"}),
		WithSessionRefresh(RefreshConfig{Path: "/api/auth/refresh"}),
		WithUnauthorizedHandler(func() {
			unauthorized.Add(1)
		}),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	err = c.Do(context.Background(), Request{
		Method:  http.MethodPost,
		Path:    "/api/notes",
		BaseURL: foreign.URL,
	}, nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("Do() error = %v, want 401", err)
	}
	if got := mainCalls.Load(); got != 0 {
		t.Errorf("main server calls = %d, want 0", got)
	}
	if got := foreignCalls.Load(); got != 1 {
		t.Errorf("foreign server calls = %d, want 1", got)
	}
	if foreignCSRF.Load() {
		t.Error("foreign request received the CSRF token")
	}
	if got := unauthorized.Load(); got != 0 {
		t.Errorf("unauthorized calls = %d, want 0", got)
	}
}

func TestSessionEndpointsUseRequestBaseURL(t *testing.T) {
	const token = "csrf-token"
	var mu sync.Mutex
	var paths []string
	var notesCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2/api/csrf":
			w.Header().Set("X-CSRF-Token", token)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/v2/api/notes":
			if r.Header.Get("X-CSRF-Token") != token {
				writeProblem(w, http.StatusForbidden, "Forbidden", "CSRF token is missing or invalid")
				return
			}
			if notesCalls.Add(1) == 1 {
				writeProblem(w, http.StatusUnauthorized, "Unauthorized", "access token expired")
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/v2/api/auth/refresh":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	c, err := New(
		WithBaseURL(srv.URL),
		WithCSRF(CSRFConfig{TokenPath: "/api/csrf"}),
		WithSessionRefresh(RefreshConfig{Path: "/api/auth/refresh"}),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	err = c.Do(context.Background(), Request{
		Method:  http.MethodPost,
		Path:    "/api/notes",
		BaseURL: srv.URL + "/v2",
	}, nil)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}

	mu.Lock()
	got := slices.Clone(paths)
	mu.Unlock()
	want := []string{
		"/v2/api/csrf",
		"/v2/api/notes",
		"/v2/api/auth/refresh",
		"/v2/api/notes",
	}
	if !slices.Equal(got, want) {
		t.Errorf("request paths = %v, want %v", got, want)
	}
}

func TestRefreshContextCanceled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/me":
			writeProblem(w, http.StatusUnauthorized, "Unauthorized", "access token expired")
		case r.Method == http.MethodPost && r.URL.Path == "/api/auth/refresh":
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	c, err := New(
		WithBaseURL(srv.URL),
		WithSessionRefresh(RefreshConfig{Path: "/api/auth/refresh"}),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	err = c.Do(ctx, Request{Method: http.MethodGet, Path: "/api/me"}, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Do() error = %v, want context deadline exceeded", err)
	}
}

func TestRefreshInitiatorCancellationDoesNotFailWaiter(t *testing.T) {
	var refreshCalls atomic.Int32
	var valid atomic.Bool
	firstRefresh := make(chan struct{})
	secondMe := make(chan struct{})
	var meCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/me":
			if meCalls.Add(1) == 2 {
				close(secondMe)
			}
			if valid.Load() {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			writeProblem(w, http.StatusUnauthorized, "Unauthorized", "access token expired")
		case r.Method == http.MethodPost && r.URL.Path == "/api/auth/refresh":
			if refreshCalls.Add(1) == 1 {
				close(firstRefresh)
				<-r.Context().Done()
				return
			}
			valid.Store(true)
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "fresh", Path: "/"})
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	c, err := New(
		WithBaseURL(srv.URL),
		WithSessionRefresh(RefreshConfig{Path: "/api/auth/refresh"}),
		WithUnauthorizedHandler(func() {
			t.Error("unauthorized handler called")
		}),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	ctxA, cancelA := context.WithCancel(context.Background())
	errA := make(chan error, 1)
	go func() {
		errA <- c.Do(ctxA, Request{Method: http.MethodGet, Path: "/api/me"}, nil)
	}()
	<-firstRefresh

	ctxB, cancelB := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelB()
	errB := make(chan error, 1)
	go func() {
		errB <- c.Do(ctxB, Request{Method: http.MethodGet, Path: "/api/me"}, nil)
	}()
	<-secondMe
	cancelA()

	if err := <-errA; !errors.Is(err, context.Canceled) {
		t.Fatalf("first request error = %v, want context canceled", err)
	}
	if err := <-errB; err != nil {
		t.Fatalf("waiting request error = %v", err)
	}
	if got := refreshCalls.Load(); got != 2 {
		t.Errorf("refresh calls = %d, want 2", got)
	}
}

func TestCSRFInitiatorCancellationDoesNotFailWaiter(t *testing.T) {
	const token = "csrf-token"
	var csrfCalls atomic.Int32
	firstCSRF := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/csrf":
			if csrfCalls.Add(1) == 1 {
				close(firstCSRF)
				<-r.Context().Done()
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "csrf", Value: token, Path: "/"})
			w.Header().Set("X-CSRF-Token", token)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/api/public":
			cookie, err := r.Cookie("csrf")
			if r.Header.Get("X-CSRF-Token") != token || err != nil || cookie.Value != token {
				writeProblem(w, http.StatusForbidden, "Forbidden", "CSRF token is missing or invalid")
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	c, err := New(
		WithBaseURL(srv.URL),
		WithCSRF(CSRFConfig{TokenPath: "/api/csrf"}),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	ctxA, cancelA := context.WithCancel(context.Background())
	errA := make(chan error, 1)
	go func() {
		errA <- c.Do(ctxA, Request{Method: http.MethodPost, Path: "/api/public"}, nil)
	}()
	<-firstCSRF

	ctxB, cancelB := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelB()
	errB := make(chan error, 1)
	go func() {
		errB <- c.Do(ctxB, Request{Method: http.MethodPost, Path: "/api/public"}, nil)
	}()
	time.Sleep(20 * time.Millisecond)
	cancelA()

	if err := <-errA; !errors.Is(err, context.Canceled) {
		t.Fatalf("first request error = %v, want context canceled", err)
	}
	if err := <-errB; err != nil {
		t.Fatalf("waiting request error = %v", err)
	}
	if got := csrfCalls.Load(); got != 2 {
		t.Errorf("CSRF fetches = %d, want 2", got)
	}
}

func TestSessionRejectsCrossOriginRedirect(t *testing.T) {
	const token = "csrf-token"
	var foreignCalls atomic.Int32
	var foreignCSRF atomic.Bool
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		foreignCalls.Add(1)
		if r.Header.Get("X-CSRF-Token") != "" {
			foreignCSRF.Store(true)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(foreign.Close)

	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/csrf":
			w.Header().Set("X-CSRF-Token", token)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/api/notes":
			http.Redirect(w, r, foreign.URL+"/api/notes", http.StatusTemporaryRedirect)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(main.Close)

	c, err := New(
		WithBaseURL(main.URL),
		WithCSRF(CSRFConfig{TokenPath: "/api/csrf"}),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := c.FetchCSRFToken(context.Background()); err != nil {
		t.Fatalf("FetchCSRFToken() error = %v", err)
	}

	err = c.Do(context.Background(), Request{
		Method: http.MethodPost,
		Path:   "/api/notes",
	}, nil)
	if !errors.Is(err, errCrossOriginRedirect) {
		t.Fatalf("Do() error = %v, want cross-origin redirect rejection", err)
	}
	if got := foreignCalls.Load(); got != 0 {
		t.Errorf("foreign server calls = %d, want 0", got)
	}
	if foreignCSRF.Load() {
		t.Error("foreign redirect target received the CSRF token")
	}
}

func TestCredentialedClientRejectsCrossOriginRedirect(t *testing.T) {
	var foreignCalls atomic.Int32
	var foreignAuth atomic.Bool
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		foreignCalls.Add(1)
		if r.Header.Get("Authorization") != "" {
			foreignAuth.Store(true)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(foreign.Close)

	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, foreign.URL+"/next", http.StatusTemporaryRedirect)
	}))
	t.Cleanup(main.Close)

	c, err := New(WithBaseURL(main.URL), WithBearerToken("secret"))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	err = c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/start"}, nil)
	if !errors.Is(err, errCrossOriginRedirect) {
		t.Fatalf("Do() error = %v, want cross-origin redirect rejection", err)
	}
	if got := foreignCalls.Load(); got != 0 {
		t.Errorf("foreign server calls = %d, want 0", got)
	}
	if foreignAuth.Load() {
		t.Error("foreign redirect target received the bearer token")
	}

	anonymous, err := New(WithBaseURL(main.URL))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := anonymous.Do(context.Background(), Request{Method: http.MethodGet, Path: "/start"}, nil); err != nil {
		t.Fatalf("anonymous Do() error = %v", err)
	}
	if got := foreignCalls.Load(); got != 1 {
		t.Errorf("anonymous foreign server calls = %d, want 1", got)
	}
}

func TestCSRFBootstrapRefreshesBeforeRetry(t *testing.T) {
	const token = "csrf-token"
	var csrfCalls, refreshCalls, noteCalls atomic.Int32
	authorized := func(r *http.Request) bool {
		cookie, err := r.Cookie("session")
		return err == nil && cookie.Value == "valid"
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/csrf":
			csrfCalls.Add(1)
			if !authorized(r) {
				writeProblem(w, http.StatusUnauthorized, "Unauthorized", "session expired")
				return
			}
			w.Header().Set("X-CSRF-Token", token)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/api/auth/refresh":
			refreshCalls.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "valid", Path: "/"})
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/api/notes":
			noteCalls.Add(1)
			if !authorized(r) || r.Header.Get("X-CSRF-Token") != token {
				writeProblem(w, http.StatusForbidden, "Forbidden", "CSRF token invalid")
				return
			}
			writeJSON(w, http.StatusCreated, map[string]any{"id": 1})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	c, err := New(
		WithBaseURL(srv.URL),
		WithCookieAuth(),
		WithCSRF(CSRFConfig{TokenPath: "/api/csrf"}),
		WithSessionRefresh(RefreshConfig{Path: "/api/auth/refresh"}),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	var out map[string]any
	if err := c.Do(context.Background(), Request{
		Method: http.MethodPost,
		Path:   "/api/notes",
		JSON:   map[string]string{"title": "note"},
	}, &out); err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	if got := noteCalls.Load(); got != 1 {
		t.Errorf("note calls = %d, want 1", got)
	}
	if got := refreshCalls.Load(); got != 1 {
		t.Errorf("refresh calls = %d, want 1", got)
	}
	if got := csrfCalls.Load(); got != 2 {
		t.Errorf("CSRF calls = %d, want 2", got)
	}
}

func TestRefreshRetriesWithoutCSRFWhenBootstrapUnauthorized(t *testing.T) {
	var csrfCalls, refreshCalls, meCalls atomic.Int32
	authorized := func(r *http.Request) bool {
		cookie, err := r.Cookie("session")
		return err == nil && cookie.Value == "valid"
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/csrf":
			csrfCalls.Add(1)
			if !authorized(r) {
				writeProblem(w, http.StatusUnauthorized, "Unauthorized", "session expired")
				return
			}
			w.Header().Set("X-CSRF-Token", "csrf-token")
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/api/auth/refresh":
			refreshCalls.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "valid", Path: "/"})
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/api/me":
			meCalls.Add(1)
			if !authorized(r) {
				writeProblem(w, http.StatusUnauthorized, "Unauthorized", "session expired")
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"id": 1})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	c, err := New(
		WithBaseURL(srv.URL),
		WithCookieAuth(),
		WithCSRF(CSRFConfig{TokenPath: "/api/csrf"}),
		WithSessionRefresh(RefreshConfig{Path: "/api/auth/refresh"}),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	var out map[string]any
	if err := c.Do(context.Background(), Request{
		Method: http.MethodGet,
		Path:   "/api/me",
	}, &out); err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	if got := meCalls.Load(); got != 2 {
		t.Errorf("me calls = %d, want 2", got)
	}
	if got := refreshCalls.Load(); got != 1 {
		t.Errorf("refresh calls = %d, want 1", got)
	}
	if got := csrfCalls.Load(); got != 1 {
		t.Errorf("CSRF calls = %d, want 1", got)
	}
}

func TestSessionAllowsSameOriginRedirect(t *testing.T) {
	const token = "csrf-token"
	var redirected atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/csrf":
			w.Header().Set("X-CSRF-Token", token)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/api/notes":
			http.Redirect(w, r, "/api/notes2", http.StatusTemporaryRedirect)
		case r.Method == http.MethodPost && r.URL.Path == "/api/notes2":
			if r.Header.Get("X-CSRF-Token") != token {
				writeProblem(w, http.StatusForbidden, "Forbidden", "CSRF token is missing or invalid")
				return
			}
			redirected.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	c, err := New(
		WithBaseURL(srv.URL),
		WithCSRF(CSRFConfig{TokenPath: "/api/csrf"}),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := c.FetchCSRFToken(context.Background()); err != nil {
		t.Fatalf("FetchCSRFToken() error = %v", err)
	}

	if err := c.Do(context.Background(), Request{
		Method: http.MethodPost,
		Path:   "/api/notes",
	}, nil); err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	if got := redirected.Load(); got != 1 {
		t.Errorf("redirect target calls = %d, want 1", got)
	}
}

func TestCSRFSafeMethodsExcludingGet(t *testing.T) {
	const token = "csrf-token"
	var fetches atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/csrf":
			fetches.Add(1)
			w.Header().Set("X-CSRF-Token", token)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/api/public":
			if r.Header.Get("X-CSRF-Token") != token {
				writeProblem(w, http.StatusForbidden, "Forbidden", "CSRF token is missing or invalid")
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	c, err := New(
		WithBaseURL(srv.URL),
		WithCSRF(CSRFConfig{
			TokenPath: "/api/csrf",
			SafeMethods: []string{
				http.MethodHead,
				http.MethodOptions,
				http.MethodTrace,
			},
		}),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := c.FetchCSRFToken(ctx); err != nil {
		t.Fatalf("FetchCSRFToken() error = %v", err)
	}
	if err := c.Do(ctx, Request{Method: http.MethodPost, Path: "/api/public"}, nil); err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	if got := fetches.Load(); got != 1 {
		t.Errorf("CSRF fetches = %d, want 1", got)
	}
}

func TestSameOriginNormalizesDefaultPorts(t *testing.T) {
	cases := []struct {
		a    string
		b    string
		want bool
	}{
		{a: "http://example.com", b: "http://example.com:80", want: true},
		{a: "https://example.com", b: "https://example.com:443", want: true},
		{a: "http://[::1]", b: "http://[::1]:80", want: true},
		{a: "http://example.com", b: "https://example.com", want: false},
		{a: "http://example.com:8080", b: "http://example.com:8081", want: false},
	}
	for _, tc := range cases {
		a, err := url.Parse(tc.a)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.a, err)
		}
		b, err := url.Parse(tc.b)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.b, err)
		}
		if got := sameOrigin(a, b); got != tc.want {
			t.Errorf("sameOrigin(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestSessionStateIsScopedToRequestBase(t *testing.T) {
	const (
		tokenV2 = "csrf-v2"
		tokenV3 = "csrf-v3"
	)
	var mu sync.Mutex
	var paths []string
	var v2Notes atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2/api/csrf":
			w.Header().Set("X-CSRF-Token", tokenV2)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/v3/api/csrf":
			w.Header().Set("X-CSRF-Token", tokenV3)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/v2/api/notes":
			if r.Header.Get("X-CSRF-Token") != tokenV2 {
				writeProblem(w, http.StatusForbidden, "Forbidden", "CSRF token is missing or invalid")
				return
			}
			if v2Notes.Add(1) == 1 {
				writeProblem(w, http.StatusUnauthorized, "Unauthorized", "access token expired")
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/v2/api/auth/refresh":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/v3/api/notes":
			if r.Header.Get("X-CSRF-Token") != tokenV3 {
				writeProblem(w, http.StatusForbidden, "Forbidden", "CSRF token is missing or invalid")
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	c, err := New(
		WithBaseURL(srv.URL),
		WithCSRF(CSRFConfig{TokenPath: "/api/csrf"}),
		WithSessionRefresh(RefreshConfig{Path: "/api/auth/refresh"}),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	for _, prefix := range []string{"/v2", "/v3"} {
		if err := c.Do(context.Background(), Request{
			Method:  http.MethodPost,
			Path:    "/api/notes",
			BaseURL: srv.URL + prefix,
		}, nil); err != nil {
			t.Fatalf("Do(%s) error = %v", prefix, err)
		}
	}

	mu.Lock()
	got := slices.Clone(paths)
	mu.Unlock()
	want := []string{
		"/v2/api/csrf",
		"/v2/api/notes",
		"/v2/api/auth/refresh",
		"/v2/api/notes",
		"/v3/api/csrf",
		"/v3/api/notes",
	}
	if !slices.Equal(got, want) {
		t.Errorf("request paths = %v, want %v", got, want)
	}
}

func TestRefreshRejectsCrossOriginRedirect(t *testing.T) {
	var foreignCalls atomic.Int32
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		foreignCalls.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(foreign.Close)

	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/me":
			writeProblem(w, http.StatusUnauthorized, "Unauthorized", "access token expired")
		case r.Method == http.MethodPost && r.URL.Path == "/api/auth/refresh":
			http.Redirect(w, r, foreign.URL+"/api/auth/refresh", http.StatusTemporaryRedirect)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(main.Close)

	var unauthorized atomic.Int32
	c, err := New(
		WithBaseURL(main.URL),
		WithSessionRefresh(RefreshConfig{Path: "/api/auth/refresh"}),
		WithUnauthorizedHandler(func() {
			unauthorized.Add(1)
		}),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	err = c.Do(context.Background(), Request{
		Method: http.MethodGet,
		Path:   "/api/me",
	}, nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("Do() error = %v, want 401", err)
	}
	if got := foreignCalls.Load(); got != 0 {
		t.Errorf("foreign server calls = %d, want 0", got)
	}
	if got := unauthorized.Load(); got != 0 {
		t.Errorf("unauthorized calls = %d, want 0", got)
	}
}

func TestSessionRedirectHonorsErrUseLastResponse(t *testing.T) {
	const token = "csrf-token"
	var foreignCalls atomic.Int32
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		foreignCalls.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(foreign.Close)

	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/csrf":
			w.Header().Set("X-CSRF-Token", token)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/api/notes":
			http.Redirect(w, r, foreign.URL+"/api/notes", http.StatusTemporaryRedirect)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(main.Close)

	httpClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	c, err := New(
		WithBaseURL(main.URL),
		WithHTTPClient(httpClient),
		WithCSRF(CSRFConfig{TokenPath: "/api/csrf"}),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := c.FetchCSRFToken(context.Background()); err != nil {
		t.Fatalf("FetchCSRFToken() error = %v", err)
	}

	err = c.Do(context.Background(), Request{
		Method: http.MethodPost,
		Path:   "/api/notes",
	}, nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("Do() error = %v, want 307", err)
	}
	if got := foreignCalls.Load(); got != 0 {
		t.Errorf("foreign server calls = %d, want 0", got)
	}
}

func TestSessionRedirectRejectsRewrittenOrigin(t *testing.T) {
	const token = "csrf-token"
	var foreignCalls atomic.Int32
	var foreignCSRF atomic.Bool
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		foreignCalls.Add(1)
		if r.Header.Get("X-CSRF-Token") != "" {
			foreignCSRF.Store(true)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(foreign.Close)
	target, err := url.Parse(foreign.URL)
	if err != nil {
		t.Fatalf("parse foreign URL: %v", err)
	}

	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/csrf":
			w.Header().Set("X-CSRF-Token", token)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/api/notes":
			http.Redirect(w, r, "/next", http.StatusTemporaryRedirect)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(main.Close)

	httpClient := &http.Client{
		CheckRedirect: func(req *http.Request, _ []*http.Request) error {
			req.URL.Scheme = target.Scheme
			req.URL.Host = target.Host
			return nil
		},
	}
	c, err := New(
		WithBaseURL(main.URL),
		WithHTTPClient(httpClient),
		WithCSRF(CSRFConfig{TokenPath: "/api/csrf"}),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := c.FetchCSRFToken(context.Background()); err != nil {
		t.Fatalf("FetchCSRFToken() error = %v", err)
	}

	err = c.Do(context.Background(), Request{
		Method: http.MethodPost,
		Path:   "/api/notes",
	}, nil)
	if !errors.Is(err, errCrossOriginRedirect) {
		t.Fatalf("Do() error = %v, want cross-origin redirect rejection", err)
	}
	if got := foreignCalls.Load(); got != 0 {
		t.Errorf("foreign server calls = %d, want 0", got)
	}
	if foreignCSRF.Load() {
		t.Error("foreign redirect target received the CSRF token")
	}
}

func TestCSRFBootstrapRefreshCoalesces(t *testing.T) {
	var mu sync.Mutex
	refreshed := false
	refreshCalls, tokenCalls := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			mu.Lock()
			tokenCalls++
			ready := refreshed
			mu.Unlock()
			if !ready {
				writeProblem(w, http.StatusUnauthorized, "Unauthorized", "session expired")
				return
			}
			w.Header().Set("X-CSRF-Token", "token")
			w.WriteHeader(http.StatusOK)
		case "/refresh":
			mu.Lock()
			refreshCalls++
			refreshed = true
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case "/notes":
			if r.Header.Get("X-CSRF-Token") != "token" {
				writeProblem(w, http.StatusForbidden, "Forbidden", "CSRF token is missing or invalid")
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	c, err := New(
		WithBaseURL(srv.URL),
		WithCookieAuth(),
		WithCSRF(CSRFConfig{TokenPath: "/token"}),
		WithSessionRefresh(RefreshConfig{Path: "/refresh"}),
	)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Go(func() {
			errs <- c.Do(context.Background(), Request{
				Method: http.MethodPost,
				Path:   "/notes",
			}, nil)
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("Do() error = %v", err)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if refreshCalls != 1 {
		t.Fatalf("refresh calls = %d, want 1", refreshCalls)
	}
	if tokenCalls == 0 {
		t.Fatal("token endpoint was not called")
	}
}

func TestCSRFBootstrapFailureIsNotRetried(t *testing.T) {
	var mu sync.Mutex
	tokenCalls, refreshCalls, noteCalls := 0, 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			mu.Lock()
			tokenCalls++
			mu.Unlock()
			writeProblem(w, http.StatusUnauthorized, "Unauthorized", "session expired")
		case "/refresh":
			mu.Lock()
			refreshCalls++
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case "/notes":
			mu.Lock()
			noteCalls++
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	c, err := New(
		WithBaseURL(srv.URL),
		WithCookieAuth(),
		WithCSRF(CSRFConfig{TokenPath: "/token"}),
		WithSessionRefresh(RefreshConfig{Path: "/refresh"}),
		WithRetry(RetryConfig{MaxAttempts: 3, BaseDelay: time.Millisecond}),
	)
	if err != nil {
		t.Fatal(err)
	}
	err = c.Do(context.Background(), Request{Method: http.MethodPut, Path: "/notes"}, nil)
	if err == nil {
		t.Fatal("Do() error = nil, want a CSRF bootstrap error")
	}

	mu.Lock()
	defer mu.Unlock()
	if tokenCalls != 2 {
		t.Fatalf("token calls = %d, want 2", tokenCalls)
	}
	if refreshCalls != 1 {
		t.Fatalf("refresh calls = %d, want 1", refreshCalls)
	}
	if noteCalls != 0 {
		t.Fatalf("note calls = %d, want 0", noteCalls)
	}
}

func TestCSRFRefetchRecoversExpiredSession(t *testing.T) {
	var mu sync.Mutex
	tokenCalls, refreshCalls, noteCalls := 0, 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			mu.Lock()
			tokenCalls++
			call := tokenCalls
			mu.Unlock()
			if call == 2 {
				writeProblem(w, http.StatusUnauthorized, "Unauthorized", "session expired")
				return
			}
			token := "token-1"
			if call > 2 {
				token = "token-2"
			}
			w.Header().Set("X-CSRF-Token", token)
			w.WriteHeader(http.StatusOK)
		case "/refresh":
			mu.Lock()
			refreshCalls++
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case "/notes":
			mu.Lock()
			noteCalls++
			mu.Unlock()
			if r.Header.Get("X-CSRF-Token") != "token-2" {
				writeProblem(w, http.StatusForbidden, "Forbidden", "CSRF token is missing or invalid")
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	c, err := New(
		WithBaseURL(srv.URL),
		WithCookieAuth(),
		WithCSRF(CSRFConfig{TokenPath: "/token"}),
		WithSessionRefresh(RefreshConfig{Path: "/refresh"}),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.FetchCSRFToken(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := c.Do(context.Background(), Request{
		Method: http.MethodPost,
		Path:   "/notes",
	}, nil); err != nil {
		t.Fatalf("Do() error = %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if refreshCalls != 1 {
		t.Fatalf("refresh calls = %d, want 1", refreshCalls)
	}
	if tokenCalls != 3 {
		t.Fatalf("token calls = %d, want 3", tokenCalls)
	}
	if noteCalls != 2 {
		t.Fatalf("note calls = %d, want 2", noteCalls)
	}
}

func TestCSRFTokenBodyIgnoresMaxErrorBytes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"body-token-abcdefgh"}`))
		case "/notes":
			if r.Header.Get("X-CSRF-Token") != "body-token-abcdefgh" {
				writeProblem(w, http.StatusForbidden, "Forbidden", "CSRF token is missing or invalid")
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	c, err := New(
		WithBaseURL(srv.URL),
		WithCSRF(CSRFConfig{TokenPath: "/token"}),
		WithMaxErrorBytes(16),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Do(context.Background(), Request{
		Method: http.MethodPost,
		Path:   "/notes",
	}, nil); err != nil {
		t.Fatalf("Do() error = %v", err)
	}
}
