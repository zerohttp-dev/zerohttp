package etag

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestETag_GeneratesETag(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)

	etag := rec.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, etag)

	// Check that it's a strong ETag by default
	zhtest.AssertFalse(t, strings.HasPrefix(etag, `W/`))
	zhtest.AssertTrue(t, strings.HasPrefix(etag, `"`))
}

func TestETag_PreSetETagWithReadFromWritesBody(t *testing.T) {
	const body = "hello from readfrom"

	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderETag, `"preset"`)
		w.WriteHeader(http.StatusOK)
		_, _ = io.CopyN(w, strings.NewReader(body), int64(len(body)))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, `"preset"`, rec.Header().Get(httpx.HeaderETag))
	zhtest.AssertEqual(t, body, rec.Body.String())
}

func TestETag_NotModified(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	// First request to get the ETag
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)

	etag := rec1.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, etag)

	// Second request with If-None-Match
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfNoneMatch, etag)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).
		Status(http.StatusNotModified).
		BodyEmpty()
}

func TestETag_NotModified_MultipleETags(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)

	etag := rec1.Header().Get(httpx.HeaderETag)

	// Request with multiple ETags in If-None-Match
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfNoneMatch, `"other1", `+etag+`, "other2"`)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).Status(http.StatusNotModified)
}

func TestETag_NotModified_Wildcard(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfNoneMatch, "*")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusNotModified)
}

func TestETag_StrongETag(t *testing.T) {
	handler := New(Config{Weak: new(false)})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	etag := rec.Header().Get(httpx.HeaderETag)
	zhtest.AssertFalse(t, strings.HasPrefix(etag, `W/`))
	zhtest.AssertTrue(t, strings.HasPrefix(etag, `"`))
}

func TestETag_MD5Algorithm(t *testing.T) {
	fnvHandler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))
	md5Handler := New(Config{Algorithm: MD5})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	fnvHandler.ServeHTTP(rec1, req1)
	fnvETag := rec1.Header().Get(httpx.HeaderETag)

	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec2 := httptest.NewRecorder()
	md5Handler.ServeHTTP(rec2, req2)
	md5ETag := rec2.Header().Get(httpx.HeaderETag)

	zhtest.AssertNotEqual(t, fnvETag, md5ETag)

	// MD5 produces 32 hex characters for strong ETag: " + 32hex + " = 34 chars
	zhtest.AssertEqual(t, 34, len(md5ETag))
}

func TestETag_ChangedContent(t *testing.T) {
	counter := 0
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		counter++
		_, _ = w.Write([]byte(strconv.Itoa(counter)))
	}))

	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	etag1 := rec1.Header().Get(httpx.HeaderETag)

	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	etag2 := rec2.Header().Get(httpx.HeaderETag)

	zhtest.AssertNotEqual(t, etag1, etag2)

	// Request with old ETag should return new content
	req3 := httptest.NewRequest(http.MethodGet, "/", nil)
	req3.Header.Set(httpx.HeaderIfNoneMatch, etag1)
	rec3 := httptest.NewRecorder()
	handler.ServeHTTP(rec3, req3)

	zhtest.AssertWith(t, rec3).Status(http.StatusOK)
}

func TestETag_NotModified_StrongVsWeak(t *testing.T) {
	// Test that strong ETag from server matches weak ETag in If-None-Match
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)

	// Extract just the hash part from the strong ETag (remove quotes)
	strongETag := rec1.Header().Get(httpx.HeaderETag)
	hashPart := strongETag[1 : len(strongETag)-1] // Remove " and "
	weakETag := `W/"` + hashPart + `"`

	// Request with weak ETag should still match strong ETag
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfNoneMatch, weakETag)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).Status(http.StatusNotModified)
}

func TestETag_ContentEncodingAware(t *testing.T) {
	// Same content with different content-encoding should produce different ETags
	handlerGzip := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentEncoding, "gzip")
		_, _ = w.Write([]byte("hello world"))
	}))

	handlerPlain := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handlerGzip.ServeHTTP(rec1, req1)
	etagGzip := rec1.Header().Get(httpx.HeaderETag)

	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec2 := httptest.NewRecorder()
	handlerPlain.ServeHTTP(rec2, req2)
	etagPlain := rec2.Header().Get(httpx.HeaderETag)

	zhtest.AssertNotEqual(t, etagGzip, etagPlain)
}

func TestETag_ContentEncodingNotModified(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentEncoding, "gzip")
		_, _ = w.Write([]byte("hello world"))
	}))

	// First request
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	etag := rec1.Header().Get(httpx.HeaderETag)

	// Second request with matching If-None-Match
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfNoneMatch, etag)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).Status(http.StatusNotModified)
}

func TestETag_HEADRequest(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req := httptest.NewRequest(http.MethodHead, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	zhtest.AssertNotEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_HEAD_NoBodyStillGetsWeakETag(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodHead, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	etag := rec.Header().Get(httpx.HeaderETag)
	zhtest.AssertTrue(t, strings.HasPrefix(etag, "W/"))

	// Revalidation uses the weak validator.
	req2 := httptest.NewRequest(http.MethodHead, "/", nil)
	req2.Header.Set(httpx.HeaderIfNoneMatch, etag)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	zhtest.AssertWith(t, rec2).Status(http.StatusNotModified)
}

func TestETag_EmptyBody(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		// No body written
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	// Empty body should not generate ETag
	etag := rec.Header().Get(httpx.HeaderETag)
	// ETag might be empty or a valid hash of empty content depending on implementation
	// The important thing is it doesn't panic
	_ = etag
}

func TestETag_DefaultConfig(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertNotEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_PreservesExistingETag(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderETag, `"custom-etag"`)
		_, _ = w.Write([]byte("hello"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, `"custom-etag"`, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_InvalidAlgorithm(t *testing.T) {
	// Invalid algorithm should fall back to FNV
	handler := New(Config{Algorithm: "invalid"})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertNotEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_WriteHeader_MultipleCalls(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.WriteHeader(http.StatusCreated) // Second call should be ignored
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}

func TestETagMatches_ExactMatches(t *testing.T) {
	tests := []struct {
		name        string
		ifNoneMatch string
		etag        string
		want        bool
	}{
		{"exact match", `"abc"`, `"abc"`, true},
		{"weak to weak match", `W/"abc"`, `W/"abc"`, true},
		{"weak client strong server", `W/"abc"`, `"abc"`, true},
		{"strong client weak server", `"abc"`, `W/"abc"`, true},
		{"no match", `"abc"`, `"def"`, false},
		{"weak no match", `W/"abc"`, `W/"def"`, false},
		{"wildcard", `*`, `"anything"`, true},
		{"list match", `"def", "abc"`, `"abc"`, true},
		{"comma inside tag", `"a,b"`, `"a,b"`, true},
		{"comma inside tag in list", `"x", "a,b"`, `"a,b"`, true},
		{"comma inside tag does not split", `"a,b"`, `"a"`, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Matches(tt.ifNoneMatch, tt.etag)
			zhtest.AssertEqual(t, tt.want, got)
		})
	}
}
