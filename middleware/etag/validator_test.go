package etag

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestETag_ValidatorSetsETag(t *testing.T) {
	called := false
	handler := New(Config{
		Validator: func(r *http.Request) (string, bool) {
			return `"precomputed"`, true
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		_, _ = w.Write([]byte("hello"))
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	zhtest.AssertTrue(t, called)
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, `"precomputed"`, rec.Header().Get(httpx.HeaderETag))
	zhtest.AssertEqual(t, "hello", rec.Body.String())
}

func TestETag_ValidatorNotModifiedSkipsHandler(t *testing.T) {
	called := false
	handler := New(Config{
		Validator: func(r *http.Request) (string, bool) {
			return `"v1"`, true
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		_, _ = w.Write([]byte("hello"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfNoneMatch, `"v1"`)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertFalse(t, called)
	zhtest.AssertWith(t, rec).
		Status(http.StatusNotModified).
		BodyEmpty()
	zhtest.AssertEqual(t, `"v1"`, rec.Header().Get(httpx.HeaderETag))

	// If-None-Match: * matches any existing representation.
	called = false
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfNoneMatch, "*")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertFalse(t, called)
	zhtest.AssertWith(t, rec).
		Status(http.StatusNotModified).
		BodyEmpty()
}

func TestETag_ValidatorWeakTagMatchesIfNoneMatch(t *testing.T) {
	handler := New(Config{
		Validator: func(r *http.Request) (string, bool) {
			return `W/"v1"`, true
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfNoneMatch, `"v1"`)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).
		Status(http.StatusNotModified).
		BodyEmpty()
}

func TestETag_ValidatorIfMatchMismatch(t *testing.T) {
	called := false
	handler := New(Config{
		Validator: func(r *http.Request) (string, bool) {
			return `"v1"`, true
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfMatch, `"other"`)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertFalse(t, called)
	zhtest.AssertEqual(t, http.StatusPreconditionFailed, rec.Code)
	zhtest.AssertEqual(t, `"v1"`, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_ValidatorIfMatchMatches(t *testing.T) {
	handler := New(Config{
		Validator: func(r *http.Request) (string, bool) {
			return `"v1"`, true
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))

	for _, ifMatch := range []string{`"v1"`, "*"} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(httpx.HeaderIfMatch, ifMatch)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		zhtest.AssertEqual(t, http.StatusOK, rec.Code)
		zhtest.AssertEqual(t, "hello", rec.Body.String())
	}
}

func TestETag_ValidatorWeakTagFailsIfMatch(t *testing.T) {
	called := false
	handler := New(Config{
		Validator: func(r *http.Request) (string, bool) {
			return `W/"v1"`, true
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfMatch, `"v1"`)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertFalse(t, called)
	zhtest.AssertEqual(t, http.StatusPreconditionFailed, rec.Code)
}

func TestETag_ValidatorAllowsFlush(t *testing.T) {
	handler := New(Config{
		Validator: func(r *http.Request) (string, bool) {
			return `"v1"`, true
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("first"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		_, _ = w.Write([]byte("second"))
	}))

	rec := &flusherRecorder{ResponseRecorder: httptest.NewRecorder()}
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	zhtest.AssertTrue(t, rec.flushed)
	zhtest.AssertEqual(t, `"v1"`, rec.Header().Get(httpx.HeaderETag))
	zhtest.AssertEqual(t, "firstsecond", rec.Body.String())
}

func TestETag_ValidatorFalseFallsBackToGeneratedETag(t *testing.T) {
	calls := 0
	handler := New(Config{
		Validator: func(r *http.Request) (string, bool) {
			calls++
			return "", false
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	zhtest.AssertEqual(t, 1, calls)
	zhtest.AssertNotEmpty(t, rec.Header().Get(httpx.HeaderETag))
	zhtest.AssertEqual(t, "hello", rec.Body.String())
}

func TestETag_ValidatorNotCalledForUnsafeMethods(t *testing.T) {
	calls := 0
	handler := New(Config{
		Validator: func(r *http.Request) (string, bool) {
			calls++
			return `"v1"`, true
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))

	zhtest.AssertEqual(t, 0, calls)
	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_ValidatorRespectsExcludedPaths(t *testing.T) {
	calls := 0
	handler := New(Config{
		ExcludedPaths: []string{"/skip"},
		Validator: func(r *http.Request) (string, bool) {
			calls++
			return `"v1"`, true
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/skip", nil))

	zhtest.AssertEqual(t, 0, calls)
	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_ValidatorMetrics(t *testing.T) {
	reg := metrics.NewRegistry()
	metricsMw := metrics.NewMiddleware(metrics.Config{
		Registry:      reg,
		Enabled:       new(true),
		PathLabelFunc: func(p string) string { return p },
	})
	mw := New(Config{
		Validator: func(r *http.Request) (string, bool) {
			return `"v1"`, true
		},
	})
	handler := metricsMw(mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	})))

	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	zhtest.AssertEqual(t, http.StatusOK, rec1.Code)

	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfNoneMatch, `"v1"`)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	zhtest.AssertEqual(t, http.StatusNotModified, rec2.Code)

	var reqCounter *metrics.MetricFamily
	for _, f := range reg.Gather() {
		if f.Name == "etag_requests_total" {
			reqCounter = &f
			break
		}
	}
	zhtest.AssertNotNil(t, reqCounter)

	hits, misses := 0, 0
	for _, m := range reqCounter.Metrics {
		switch m.Labels["result"] {
		case "hit":
			hits = int(m.Counter)
		case "miss":
			misses = int(m.Counter)
		}
	}
	zhtest.AssertEqual(t, 1, hits)
	zhtest.AssertEqual(t, 1, misses)
}

func TestETag_ValidatorVary(t *testing.T) {
	handler := New(Config{
		Validator: func(r *http.Request) (string, bool) {
			return `"v1"`, true
		},
		Vary: []string{httpx.HeaderAcceptEncoding},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertEqual(t, http.StatusOK, rec.Code)
	zhtest.AssertEqual(t, httpx.HeaderAcceptEncoding, rec.Header().Get(httpx.HeaderVary))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfNoneMatch, `"v1"`)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).
		Status(http.StatusNotModified).
		BodyEmpty()
	zhtest.AssertEqual(t, httpx.HeaderAcceptEncoding, rec.Header().Get(httpx.HeaderVary))
}

func TestETag_ValidatorVaryDoesNotDuplicate(t *testing.T) {
	inner := New(Config{
		Validator: func(r *http.Request) (string, bool) {
			return `"v1"`, true
		},
		Vary: []string{httpx.HeaderAcceptEncoding},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add(httpx.HeaderVary, httpx.HeaderAcceptEncoding+", Accept-Language")
		inner.ServeHTTP(w, r)
	})

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	values := rec.Header().Values(httpx.HeaderVary)
	zhtest.AssertEqual(t, 1, len(values))
	zhtest.AssertEqual(t, httpx.HeaderAcceptEncoding+", Accept-Language", values[0])
}

func TestETag_ValidatorVaryNotAddedWhenValidatorDeclines(t *testing.T) {
	handler := New(Config{
		Validator: func(r *http.Request) (string, bool) {
			return "", false
		},
		Vary: []string{httpx.HeaderAcceptEncoding},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderVary))
	zhtest.AssertNotEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestByPath(t *testing.T) {
	tags := map[string]string{
		"/":      `"home"`,
		"/about": `"about"`,
	}
	validator := ByPath(tags)
	tags["/"] = `"mutated"`

	tag, ok := validator(httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, `"home"`, tag)

	tag, ok = validator(httptest.NewRequest(http.MethodGet, "/about?ref=1", nil))
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, `"about"`, tag)

	_, ok = validator(httptest.NewRequest(http.MethodGet, "/missing", nil))
	zhtest.AssertFalse(t, ok)
}

func TestByPath_NilMap(t *testing.T) {
	_, ok := ByPath(nil)(httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertFalse(t, ok)
}

func TestWeakTag(t *testing.T) {
	zhtest.AssertEqual(t, `W/"v1"`, WeakTag("v1"))
}

func TestWeakETag(t *testing.T) {
	render := func(content string) func(io.Writer) error {
		return func(w io.Writer) error {
			_, err := io.WriteString(w, content)
			return err
		}
	}

	first, err := WeakETag(render("hello"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := WeakETag(render("hello"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := WeakETag(render("world"))
	if err != nil {
		t.Fatal(err)
	}

	zhtest.AssertEqual(t, first, second)
	zhtest.AssertNotEqual(t, first, other)
	zhtest.AssertTrue(t, strings.HasPrefix(first, `W/"`))
	zhtest.AssertTrue(t, strings.HasSuffix(first, `"`))
}

func TestWeakETag_RenderError(t *testing.T) {
	wantErr := errors.New("render failed")

	_, err := WeakETag(func(io.Writer) error { return wantErr })
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected %v, got %v", wantErr, err)
	}
}

func TestETag_ValidatorIfMatchIgnoresIfUnmodifiedSinceFor304(t *testing.T) {
	called := false
	handler := New(Config{
		Validator: func(r *http.Request) (string, bool) {
			return `"v1"`, true
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		_, _ = w.Write([]byte("hello"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfMatch, `"v1"`)
	req.Header.Set(httpx.HeaderIfNoneMatch, `"v1"`)
	req.Header.Set(httpx.HeaderIfUnmodifiedSince, "Wed, 21 Oct 2015 07:28:00 GMT")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertFalse(t, called)
	zhtest.AssertWith(t, rec).
		Status(http.StatusNotModified).
		BodyEmpty()
	zhtest.AssertEqual(t, `"v1"`, rec.Header().Get(httpx.HeaderETag))
}
