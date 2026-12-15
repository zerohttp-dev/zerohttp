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

func TestGenerateFileETag(t *testing.T) {
	modTime := int64(1709999999)
	size := int64(1024)

	// Weak ETag
	weakETag := GenerateFromFile(modTime, size, true)
	expected := `W/"1709999999-1024"`
	zhtest.AssertEqual(t, expected, weakETag)

	// Strong ETag
	strongETag := GenerateFromFile(modTime, size, false)
	expected = `"1709999999-1024"`
	zhtest.AssertEqual(t, expected, strongETag)
}

func TestGenerateFileETagFromInfo(t *testing.T) {
	// Create a mock that implements the required interface
	fi := &mockFileInfo{
		modTime: time.Unix(1709999999, 0),
		size:    1024,
	}

	etag := GenerateFromFileInfo(fi, true)

	expected := `W/"1709999999-1024"`
	zhtest.AssertEqual(t, expected, etag)
}

// mockFileInfo implements the interface needed for GenerateFromFileInfo

type mockFileInfo struct {
	modTime time.Time
	size    int64
}

func (m mockFileInfo) ModTime() time.Time { return m.modTime }

func (m mockFileInfo) Size() int64 { return m.size }

func TestParseETag(t *testing.T) {
	tests := []struct {
		etag     string
		wantHash string
		wantWeak bool
	}{
		{`W/"abc123"`, "abc123", true},
		{`"abc123"`, "abc123", false},
		{`abc123`, "abc123", false},
		{`W/""`, "", true},
		{`""`, "", false},
	}

	for _, tt := range tests {
		hash, weak := Parse(tt.etag)
		zhtest.AssertEqual(t, tt.wantHash, hash)
		zhtest.AssertEqual(t, tt.wantWeak, weak)
	}
}

func TestGenerateFileETag_UniquePerContent(t *testing.T) {
	// Different modTime or size should produce different ETags
	etag1 := GenerateFromFile(1000, 100, true)
	etag2 := GenerateFromFile(1001, 100, true)
	etag3 := GenerateFromFile(1000, 101, true)

	zhtest.AssertNotEqual(t, etag1, etag2)
	zhtest.AssertNotEqual(t, etag1, etag3)
	zhtest.AssertNotEqual(t, etag2, etag3)
}

func TestServeContentWithETag_NotModified(t *testing.T) {
	content := strings.NewReader("hello world")

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	// Generate expected ETag
	etag := GenerateFromFile(1709999999, 11, true)
	req.Header.Set(httpx.HeaderIfNoneMatch, etag)
	rec := httptest.NewRecorder()

	ServeContentWithETag(rec, req, 1709999999, content)

	zhtest.AssertWith(t, rec).Status(http.StatusNotModified)
}

func TestServeContentWithETag_ServesContent(t *testing.T) {
	content := strings.NewReader("hello world")

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	ServeContentWithETag(rec, req, 1709999999, content)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
	zhtest.AssertNotEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestServeContentWithETag_NilContent(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	ServeContentWithETag(rec, req, 1709999999, nil)

	// Should return 404 for nil content
	zhtest.AssertWith(t, rec).Status(http.StatusNotFound)
}
