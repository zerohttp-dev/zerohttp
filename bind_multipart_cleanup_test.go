package zerohttp

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func cleanupMultipartBody(t *testing.T, size int) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.WriteField("name", "x"); err != nil {
		t.Fatal(err)
	}
	fw, err := mw.CreateFormFile("file", "a.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(bytes.Repeat([]byte("A"), size)); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf, mw.FormDataContentType()
}

func countMultipartTempFiles(t *testing.T, dir string) int {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "multipart-") {
			count++
		}
	}
	return count
}

func TestBindMultipartRemovesTempFiles(t *testing.T) {
	paths := map[string]func(*http.Request, any, ...BindOption) error{
		"Bind":            Bind.Multipart,
		"BindAndValidate": BindAndValidate,
	}
	for name, bindFn := range paths {
		t.Run(name, func(t *testing.T) {
			tmp := t.TempDir()
			t.Setenv("TMPDIR", tmp)

			app := New()
			app.POST("/upload", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
				var form struct {
					Name string      `form:"name"`
					File *FileHeader `form:"file"`
				}
				if err := bindFn(r, &form, WithMaxMemory(0)); err != nil {
					return err
				}
				if _, err := form.File.ReadAll(); err != nil {
					return err
				}
				if err := form.File.Close(); err != nil {
					return err
				}
				w.WriteHeader(http.StatusNoContent)
				return nil
			}))

			srv := httptest.NewServer(app)
			for range 3 {
				body, contentType := cleanupMultipartBody(t, 64<<10)
				resp, err := http.Post(srv.URL+"/upload", contentType, body)
				if err != nil {
					t.Fatal(err)
				}
				_ = resp.Body.Close()
				if resp.StatusCode != http.StatusNoContent {
					t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusNoContent)
				}
			}
			srv.Close()

			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				if countMultipartTempFiles(t, tmp) == 0 {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Fatalf("multipart temp files left: %d", countMultipartTempFiles(t, tmp))
		})
	}
}
