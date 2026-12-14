package main

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/url"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestLoginForm(t *testing.T) {
	req := zhtest.NewRequest(http.MethodPost, "/login").
		WithForm(url.Values{
			"username": {"alice"},
			"password": {"secret"},
			"remember": {"true"},
		}).
		Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "Login form received").
		JSONPathEqual("username", "alice").
		JSONPathEqual("remember", true)
}

func TestSearchForm(t *testing.T) {
	req := zhtest.NewRequest(http.MethodGet, "/search?q=golang&category=tech&tags=api&tags=web&page=0&limit=50").Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("query", "golang").
		JSONPathEqual("category", "tech").
		JSONPathEqual("tags.0", "api").
		JSONPathEqual("tags.1", "web").
		JSONPathEqual("page", 1).
		JSONPathEqual("limit", 50)
}

func TestContactMultipart(t *testing.T) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for key, value := range map[string]string{
		"name":    "Alice",
		"email":   "alice@example.com",
		"subject": "Hello",
		"message": "Hello there",
	} {
		if err := mw.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	part, err := mw.CreateFormFile("avatar", "avatar.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	req := zhtest.NewRequest(http.MethodPost, "/contact").
		WithHeader("Content-Type", mw.FormDataContentType()).
		WithBody(&body).
		Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "Contact form received").
		JSONPathEqual("data.name", "Alice").
		JSONPathEqual("avatar.filename", "avatar.txt").
		JSONPathEqual("avatar.size", 5).
		JSONPathEqual("avatar.content_length", 5)
}

func TestMultipleFileUpload(t *testing.T) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if err := mw.WriteField("description", "documents"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first.txt", "second.txt"} {
		part, err := mw.CreateFormFile("documents", name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte("file")); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	req := zhtest.NewRequest(http.MethodPost, "/upload").
		WithHeader("Content-Type", mw.FormDataContentType()).
		WithBody(&body).
		Build()
	w := zhtest.Serve(newApp(), req)

	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("message", "Received 2 file(s)").
		JSONPathEqual("description", "documents").
		JSONPathEqual("files.0.filename", "first.txt").
		JSONPathEqual("files.1.filename", "second.txt")
}
