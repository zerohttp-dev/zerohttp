package main

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

type uploadFile struct {
	name    string
	content string
}

func multipartRequest(t *testing.T, path string, fields map[string]string, files []uploadFile) *http.Request {
	t.Helper()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for key, value := range fields {
		if err := mw.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range files {
		part, err := mw.CreateFormFile("files", file.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(file.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	return zhtest.NewRequest(http.MethodPost, path).
		WithHeader("Content-Type", mw.FormDataContentType()).
		WithBody(&body).
		Build()
}

func TestUploadForm(t *testing.T) {
	w := zhtest.Serve(newApp(t.TempDir()), zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		BodyContains("multipart/form-data")
}

func TestUploadNoFiles(t *testing.T) {
	app := newApp(t.TempDir())
	req := multipartRequest(t, "/upload", map[string]string{"description": "none"}, nil)
	w := zhtest.Serve(app, req)

	zhtest.AssertWith(t, w).
		Status(http.StatusBadRequest).
		IsProblemDetail().
		ProblemDetailDetail("No files uploaded")
}

func TestUploadAndDownload(t *testing.T) {
	app := newApp(t.TempDir())
	req := multipartRequest(t, "/upload",
		map[string]string{"description": "test"},
		[]uploadFile{{name: "hello.txt", content: "hello upload"}},
	)
	w := zhtest.Serve(app, req)

	zhtest.AssertWith(t, w).
		Status(http.StatusCreated).
		HeaderExists("Location").
		JSONPathEqual("message", "Uploaded 1 of 1 files").
		JSONPathEqual("files.0.original", "hello.txt").
		JSONPathEqual("files.0.size", 12).
		JSONPathEqual("description", "test")

	var response struct {
		Files []struct {
			DownloadURL string `json:"download_url"`
		} `json:"files"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Files) != 1 || response.Files[0].DownloadURL == "" {
		t.Fatalf("unexpected upload response: %s", w.Body.String())
	}

	download := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, response.Files[0].DownloadURL).Build())
	zhtest.AssertWith(t, download).
		IsSuccess().
		Body("hello upload")
}

func TestUploadMultipleFiles(t *testing.T) {
	app := newApp(t.TempDir())
	req := multipartRequest(t, "/upload", nil, []uploadFile{
		{name: "first.txt", content: "one"},
		{name: "second.txt", content: "two"},
	})
	w := zhtest.Serve(app, req)

	zhtest.AssertWith(t, w).
		Status(http.StatusCreated).
		JSONPathEqual("message", "Uploaded 2 of 2 files").
		JSONPathEqual("files.0.original", "first.txt").
		JSONPathEqual("files.1.original", "second.txt")
}

func TestDownloadMissing(t *testing.T) {
	app := newApp(t.TempDir())
	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/files/missing.txt").Build())
	zhtest.AssertWith(t, w).Status(http.StatusNotFound)
}
