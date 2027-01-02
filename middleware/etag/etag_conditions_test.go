package etag

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestETag_NoETagOnPOST(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_NoETagOnErrorStatus(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("error"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_NoETagOnNoContent(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_NoETagOnNoStore(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderCacheControl, httpx.CacheControlNoStore)
		_, _ = w.Write([]byte("hello"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_IfMatch_Matches(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	// First request to get ETag
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	etag := rec1.Header().Get(httpx.HeaderETag)

	// A conditional GET with a matching If-Match should succeed.
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfMatch, etag)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).Status(http.StatusOK).Body("hello world")
}

func TestETag_IfMatch_DoesNotMatch(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	// Request with non-matching If-Match should return 412.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfMatch, `"old-etag"`)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusPreconditionFailed)
}

func TestETag_IfMatch_412DropsContentLength(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentLength, "11")
		_, _ = w.Write([]byte("hello world"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfMatch, `"old-etag"`)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).
		Status(http.StatusPreconditionFailed).
		HeaderNotExists(httpx.HeaderContentLength).
		Body("")
}

func TestETag_IfMatch_WeakNeverMatches(t *testing.T) {
	handler := New(Config{Weak: new(true)})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfMatch, "*")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	etag := rec.Header().Get(httpx.HeaderETag)
	zhtest.AssertTrue(t, strings.HasPrefix(etag, "W/"))

	// The same weak validator cannot satisfy If-Match.
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfMatch, etag)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).Status(http.StatusPreconditionFailed)
}

func TestETag_IfMatch_Wildcard(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	// Request with If-Match: * should succeed if resource exists
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfMatch, "*")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}

func TestETag_IfMatch_NoETag(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	// Request with no If-Match should succeed
	req := httptest.NewRequest(http.MethodPut, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}

func TestETag_UNSAFEWithIfMatchIsNotEvaluated(t *testing.T) {
	// A middleware cannot know the current validator before an unsafe method
	// runs, so it must not check If-Match after the handler mutated state.
	handlerRan := false
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlerRan = true
		_, _ = w.Write([]byte("result"))
	}))

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set(httpx.HeaderIfMatch, `"some-etag"`)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertTrue(t, handlerRan)
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("result")
	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_PUTWithoutIfMatch(t *testing.T) {
	// PUT without If-Match should skip ETag processing
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("updated"))
	}))

	req := httptest.NewRequest(http.MethodPut, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)

	// No ETag generated for non-GET/HEAD
	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_DELETEWithoutIfMatch(t *testing.T) {
	// DELETE without If-Match should skip ETag processing
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequest(http.MethodDelete, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusNoContent)
}

func TestETag_IfMatchWildcard_UnsafePassThrough(t *testing.T) {
	// Unsafe methods are not buffered, so If-Match is left to the handler.
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("resource exists"))
	}))

	req := httptest.NewRequest(http.MethodPut, "/", nil)
	req.Header.Set(httpx.HeaderIfMatch, "*")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}

func TestETag_DatePreconditions(t *testing.T) {
	modTime := time.Date(2026, time.January, 2, 12, 0, 0, 0, time.UTC)
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderLastModified, modTime.Format(http.TimeFormat))
		_, _ = w.Write([]byte("hello world"))
	}))

	current := modTime.Format(http.TimeFormat)
	stale := modTime.Add(-time.Hour).Format(http.TimeFormat)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfModifiedSince, current)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).Status(http.StatusNotModified).Body("")

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfModifiedSince, stale)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("hello world")

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfUnmodifiedSince, stale)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).Status(http.StatusPreconditionFailed).Body("")

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfUnmodifiedSince, current)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("hello world")

	// If-None-Match takes precedence over If-Modified-Since.
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfNoneMatch, `"stale"`)
	req.Header.Set(httpx.HeaderIfModifiedSince, modTime.Add(time.Hour).Format(http.TimeFormat))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("hello world")

	base := httptest.NewRecorder()
	handler.ServeHTTP(base, httptest.NewRequest(http.MethodGet, "/", nil))
	tag := base.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, tag)

	// If-Match takes precedence over If-Unmodified-Since.
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfMatch, tag)
	req.Header.Set(httpx.HeaderIfUnmodifiedSince, stale)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("hello world")

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfMatch, `"stale"`)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).Status(http.StatusPreconditionFailed).Body("")
}

func TestETag_DatePreconditionsWithoutETag(t *testing.T) {
	modTime := time.Date(2026, time.January, 2, 12, 0, 0, 0, time.UTC)
	current := modTime.Format(http.TimeFormat)
	stale := modTime.Add(-time.Hour).Format(http.TimeFormat)
	lastModified := func(w http.ResponseWriter) {
		w.Header().Set(httpx.HeaderLastModified, current)
	}

	t.Run("empty body", func(t *testing.T) {
		handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			lastModified(w)
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(httpx.HeaderIfModifiedSince, current)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		zhtest.AssertWith(t, rec).Status(http.StatusNotModified).Body("")

		req = httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(httpx.HeaderIfModifiedSince, stale)
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		zhtest.AssertWith(t, rec).Status(http.StatusOK)

		req = httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(httpx.HeaderIfUnmodifiedSince, stale)
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		zhtest.AssertWith(t, rec).Status(http.StatusPreconditionFailed).Body("")
	})

	t.Run("oversized pass-through", func(t *testing.T) {
		body := strings.Repeat("x", 100)
		handler := New(Config{MaxBufferSize: new(int64(10))})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			lastModified(w)
			_, _ = w.Write([]byte(body))
		}))

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(httpx.HeaderIfModifiedSince, current)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		zhtest.AssertWith(t, rec).Status(http.StatusNotModified).Body("")

		req = httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(httpx.HeaderIfUnmodifiedSince, stale)
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		zhtest.AssertWith(t, rec).Status(http.StatusPreconditionFailed).Body("")

		req = httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(httpx.HeaderIfModifiedSince, stale)
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		zhtest.AssertWith(t, rec).Status(http.StatusOK).Body(body)
	})
}

func TestETag_DatePreconditionsIgnoredOnErrorStatus(t *testing.T) {
	modTime := time.Date(2026, time.January, 2, 12, 0, 0, 0, time.UTC)
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderLastModified, modTime.Format(http.TimeFormat))
		w.WriteHeader(http.StatusGone)
		_, _ = w.Write([]byte("gone"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfModifiedSince, modTime.Format(http.TimeFormat))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).Status(http.StatusGone).Body("gone")
}

func TestETag_DuplicateDateHeadersIgnored(t *testing.T) {
	modTime := time.Date(2026, time.January, 2, 12, 0, 0, 0, time.UTC)
	current := modTime.Format(http.TimeFormat)
	stale := modTime.Add(-time.Hour).Format(http.TimeFormat)
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderLastModified, current)
		_, _ = w.Write([]byte("hello"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Add(httpx.HeaderIfModifiedSince, current)
	req.Header.Add(httpx.HeaderIfModifiedSince, current)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("hello")

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Add(httpx.HeaderIfModifiedSince, current)
	req.Header.Add(httpx.HeaderIfModifiedSince, "garbage")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("hello")

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Add(httpx.HeaderIfUnmodifiedSince, stale)
	req.Header.Add(httpx.HeaderIfUnmodifiedSince, current)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("hello")
}

func TestETag_PreconditionsOnSuccessfulStatus(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("accepted"))
	}))

	base := httptest.NewRecorder()
	handler.ServeHTTP(base, httptest.NewRequest(http.MethodGet, "/", nil))
	tag := base.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, tag)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfMatch, `"stale"`)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).Status(http.StatusPreconditionFailed).Body("")

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfNoneMatch, tag)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	zhtest.AssertWith(t, rec).Status(http.StatusNotModified).Body("")
}
