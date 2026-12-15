package etag

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestETag_IfRange_MatchingETag(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	// First request to get ETag
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	etag := rec1.Header().Get(httpx.HeaderETag)

	// Range request with matching If-Range
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfRange, etag)
	req2.Header.Set("Range", "bytes=0-4")
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).
		Status(http.StatusPartialContent).
		Body("01234").
		Header(httpx.HeaderContentRange, "bytes 0-4/10")
}

func TestETag_IfRange_NonMatchingETag(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	// Range request with non-matching If-Range should return full content
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfRange, `"old-etag"`)
	req.Header.Set(httpx.HeaderRange, "bytes=0-4")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
	zhtest.AssertEqual(t, "0123456789", rec.Body.String())
}

func TestETag_IfRange_NoETagHeader(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	// Range request with date-based If-Range should return full content
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfRange, "Wed, 21 Oct 2015 07:28:00 GMT")
	req.Header.Set(httpx.HeaderRange, "bytes=0-4")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}

func TestETag_Range_OpenEnded(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	// First request to get ETag
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	etag := rec1.Header().Get(httpx.HeaderETag)

	// Range request with open-ended range (bytes=5-)
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfRange, etag)
	req2.Header.Set("Range", "bytes=5-")
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).
		Status(http.StatusPartialContent).
		Body("56789")
}

func TestETag_Range_InvalidRange(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	// First request to get ETag
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	etag := rec1.Header().Get(httpx.HeaderETag)

	// Range request with an unsatisfiable range (beyond content length)
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfRange, etag)
	req2.Header.Set("Range", "bytes=20-30") // Beyond content length
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).
		Status(http.StatusRequestedRangeNotSatisfiable).
		Header(httpx.HeaderContentRange, "bytes */10").
		Body("")
}

func TestETag_Range_WithoutIfRange(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderRange, "bytes=0-4")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).
		Status(http.StatusPartialContent).
		Body("01234").
		Header(httpx.HeaderContentRange, "bytes 0-4/10")
}

func TestETag_Range_WeakIfRangeFallsBackToFull(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderRange, "bytes=0-4")
	req.Header.Set(httpx.HeaderIfRange, `W/"something"`)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("0123456789")
}

func TestETag_Range_DateIfRange(t *testing.T) {
	modTime := time.Date(2015, 10, 21, 7, 28, 0, 0, time.UTC)
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderLastModified, modTime.Format(http.TimeFormat))
		_, _ = w.Write([]byte("0123456789"))
	}))

	tests := []struct {
		name         string
		ifRange      time.Time
		expectStatus int
	}{
		{"equal date serves range", modTime, http.StatusPartialContent},
		{"later date serves range", modTime.Add(time.Hour), http.StatusPartialContent},
		{"earlier date serves full", modTime.Add(-time.Hour), http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set(httpx.HeaderRange, "bytes=0-4")
			req.Header.Set(httpx.HeaderIfRange, tt.ifRange.Format(http.TimeFormat))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			zhtest.AssertWith(t, rec).Status(tt.expectStatus)
		})
	}
}

func TestETag_Range_SuffixAndClamping(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	tests := []struct {
		name        string
		rangeHeader string
		body        string
		contentRng  string
	}{
		{"suffix range", "bytes=-4", "6789", "bytes 6-9/10"},
		{"end clamped to size", "bytes=5-999", "56789", "bytes 5-9/10"},
		{"whole representation", "bytes=0-", "0123456789", "bytes 0-9/10"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set(httpx.HeaderRange, tt.rangeHeader)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			zhtest.AssertWith(t, rec).
				Status(http.StatusPartialContent).
				Body(tt.body).
				Header(httpx.HeaderContentRange, tt.contentRng)
		})
	}
}

func TestETag_Range_MultipleRangesServeFull(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderRange, "bytes=0-1,4-5")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("0123456789")
}

func TestETag_Range_HEAD(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	req := httptest.NewRequest(http.MethodHead, "/", nil)
	req.Header.Set(httpx.HeaderRange, "bytes=2-5")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).
		Status(http.StatusPartialContent).
		Header(httpx.HeaderContentRange, "bytes 2-5/10").
		Header(httpx.HeaderContentLength, "4").
		Body("")
}

func TestETag_Range_InvalidFormat(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	// First request to get ETag
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	etag := rec1.Header().Get(httpx.HeaderETag)

	// Range request with invalid format (missing dash)
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfRange, etag)
	req2.Header.Set("Range", "bytes=0") // Invalid format
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	// Should fall back to 200 with full content
	zhtest.AssertWith(t, rec2).Status(http.StatusOK)
}

func TestETag_Range_NonNumericStart(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	// First request to get ETag
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	etag := rec1.Header().Get(httpx.HeaderETag)

	// Range request with non-numeric start
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfRange, etag)
	req2.Header.Set("Range", "bytes=abc-5")
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	// Should fall back to 200 with full content
	zhtest.AssertWith(t, rec2).Status(http.StatusOK)
}

func TestETag_Range_NonNumericEnd(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	// First request to get ETag
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	etag := rec1.Header().Get(httpx.HeaderETag)

	// Range request with non-numeric end
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfRange, etag)
	req2.Header.Set("Range", "bytes=0-xyz")
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	// Should fall back to 200 with full content
	zhtest.AssertWith(t, rec2).Status(http.StatusOK)
}
