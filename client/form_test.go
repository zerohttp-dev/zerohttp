package client

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/url"
	"testing"
	"time"
)

type formPayload struct {
	Name string           `json:"name"`
	Age  *int             `json:"age,omitempty"`
	Tags []string         `json:"tags,omitempty"`
	Note Optional[string] `json:"note"`
	Data []byte           `json:"data,omitempty"`
	Skip string           `json:"-"`
}

func TestFormBody(t *testing.T) {
	age := 36
	body, err := FormBody(formPayload{
		Name: "Ada",
		Age:  &age,
		Tags: []string{"a", "b"},
		Note: Some("hi"),
		Data: []byte{1, 2},
		Skip: "hidden",
	})
	if err != nil {
		t.Fatalf("FormBody() error = %v", err)
	}
	values, err := url.ParseQuery(string(body))
	if err != nil {
		t.Fatalf("ParseQuery() error = %v", err)
	}
	if got := values.Get("name"); got != "Ada" {
		t.Errorf("name = %q", got)
	}
	if got := values.Get("age"); got != "36" {
		t.Errorf("age = %q", got)
	}
	if got := values["tags"]; len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("tags = %v", got)
	}
	if got := values.Get("note"); got != "hi" {
		t.Errorf("note = %q", got)
	}
	if got := values.Get("data"); got != "AQI=" {
		t.Errorf("data = %q", got)
	}
	if _, ok := values["Skip"]; ok {
		t.Error("json:\"-\" field was encoded")
	}
}

func TestFormBodyOmitsUnsetOptional(t *testing.T) {
	body, err := FormBody(formPayload{Name: "Ada", Note: Null[string]()})
	if err != nil {
		t.Fatalf("FormBody() error = %v", err)
	}
	values, err := url.ParseQuery(string(body))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := values["note"]; ok {
		t.Fatalf("null optional was encoded: %v", values)
	}
	if _, ok := values["age"]; ok {
		t.Fatalf("nil pointer was encoded: %v", values)
	}
}

func TestFormBodyOmitsTypedNilOptional(t *testing.T) {
	type payload struct {
		Note *Optional[string] `form:"note"`
	}
	body, err := FormBody(payload{})
	if err != nil {
		t.Fatalf("FormBody() error = %v", err)
	}
	if len(body) != 0 {
		t.Fatalf("FormBody() = %q", body)
	}
}

func TestFormBodyMap(t *testing.T) {
	body, err := FormBody(map[string]any{"b": []string{"2"}, "a": "1"})
	if err != nil {
		t.Fatalf("FormBody() error = %v", err)
	}
	if got, want := string(body), "a=1&b=2"; got != want {
		t.Fatalf("FormBody() = %q, want %q", got, want)
	}
}

func TestFormBodyNamedByteArray(t *testing.T) {
	type octet uint8
	body, err := FormBody(struct {
		Digest [4]octet `form:"digest"`
	}{Digest: [4]octet{1, 2, 3, 4}})
	if err != nil {
		t.Fatalf("FormBody() error = %v", err)
	}
	values, err := url.ParseQuery(string(body))
	if err != nil {
		t.Fatal(err)
	}
	if got := values.Get("digest"); got != "AQIDBA==" {
		t.Fatalf("digest = %q, want base64 text", got)
	}
}

func TestFormBodyErrors(t *testing.T) {
	if _, err := FormBody("scalar"); err == nil {
		t.Fatal("FormBody() accepted a scalar")
	}
	if _, err := FormBody(map[int]string{1: "a"}); err == nil {
		t.Fatal("FormBody() accepted non-string map keys")
	}
}

func TestMultipartBody(t *testing.T) {
	body, contentType, err := MultipartBody(formPayload{
		Name: "Ada",
		Tags: []string{"a", "b"},
		Data: []byte("file"),
	})
	if err != nil {
		t.Fatalf("MultipartBody() error = %v", err)
	}
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" {
		t.Fatalf("content type = %q, %v", contentType, err)
	}

	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	fields := make(map[string][]string)
	files := make(map[string]string)
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(part)
		if err != nil {
			t.Fatal(err)
		}
		if part.FileName() != "" {
			files[part.FormName()] = string(data)
		} else {
			fields[part.FormName()] = append(fields[part.FormName()], string(data))
		}
	}
	if got := fields["name"]; len(got) != 1 || got[0] != "Ada" {
		t.Errorf("name = %v", got)
	}
	if got := fields["tags"]; len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("tags = %v", got)
	}
	if got := files["data"]; got != "file" {
		t.Errorf("file = %q", got)
	}
}

func TestFormBodyNestedValues(t *testing.T) {
	type metadata struct {
		Role  string `json:"role"`
		Count int    `json:"count"`
	}
	type payload struct {
		Metadata metadata          `json:"metadata"`
		Items    []metadata        `json:"items"`
		Labels   map[string]string `json:"labels"`
		Tags     []string          `json:"tags"`
	}
	body, err := FormBody(payload{
		Metadata: metadata{Role: "admin", Count: 2},
		Items:    []metadata{{Role: "one"}, {Role: "two"}},
		Labels:   map[string]string{"env": "prod"},
		Tags:     []string{"a", "b"},
	})
	if err != nil {
		t.Fatal(err)
	}
	values, err := url.ParseQuery(string(body))
	if err != nil {
		t.Fatal(err)
	}
	if got := values.Get("metadata"); got != `{"role":"admin","count":2}` {
		t.Errorf("metadata = %q", got)
	}
	if got := values["items"]; len(got) != 2 || got[0] != `{"role":"one","count":0}` || got[1] != `{"role":"two","count":0}` {
		t.Errorf("items = %v", got)
	}
	if got := values.Get("labels"); got != `{"env":"prod"}` {
		t.Errorf("labels = %q", got)
	}
	if got := values["tags"]; len(got) != 2 {
		t.Errorf("tags = %v", got)
	}
}

func TestFormBodySeparator(t *testing.T) {
	type payload struct {
		Tags []string `json:"tags"`
	}
	body, err := FormBody(payload{Tags: []string{"a", "b"}}, FormEncoding{Name: "tags", Separator: ","})
	if err != nil {
		t.Fatal(err)
	}
	values, err := url.ParseQuery(string(body))
	if err != nil {
		t.Fatal(err)
	}
	if got := values["tags"]; len(got) != 1 || got[0] != "a,b" {
		t.Fatalf("tags = %v", got)
	}
}

func TestMultipartBodyRejectsInvalidContentType(t *testing.T) {
	type payload struct {
		File []byte `json:"file"`
	}
	if _, _, err := MultipartBody(payload{File: []byte("x")}, FormEncoding{
		Name: "file", ContentType: "application/pdf\r\nX-Injected: yes",
	}); err == nil {
		t.Fatal("MultipartBody() accepted an invalid content type")
	}
}

func TestMultipartBodyNestedValues(t *testing.T) {
	type payload struct {
		Metadata map[string]string `json:"metadata"`
		File     []byte            `json:"file"`
	}
	body, contentType, err := MultipartBody(payload{
		Metadata: map[string]string{"role": "admin"},
		File:     []byte("data"),
	}, FormEncoding{Name: "file", ContentType: "application/pdf"})
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatal(err)
	}
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	fields := make(map[string]string)
	files := make(map[string]string)
	partTypes := make(map[string]string)
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(part)
		if err != nil {
			t.Fatal(err)
		}
		if part.FileName() != "" {
			files[part.FormName()] = string(data)
			partTypes[part.FormName()] = part.Header.Get("Content-Type")
		} else {
			fields[part.FormName()] = string(data)
		}
	}
	if got := fields["metadata"]; got != `{"role":"admin"}` {
		t.Errorf("metadata = %q", got)
	}
	if got := files["file"]; got != "data" {
		t.Errorf("file = %q", got)
	}
	if got := partTypes["file"]; got != "application/pdf" {
		t.Errorf("file content type = %q", got)
	}
}

func TestFormBodyNestedEdgeValues(t *testing.T) {
	type Date time.Time
	when := Date(time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC))
	body, err := FormBody(map[string]any{
		"when":  when,
		"items": []any{map[string]string(nil), map[string]string{"a": "b"}},
		"bytes": []any{[]byte("x")},
	})
	if err != nil {
		t.Fatal(err)
	}
	values, err := url.ParseQuery(string(body))
	if err != nil {
		t.Fatal(err)
	}
	if got := values.Get("when"); got != "2020-01-02T03:04:05Z" {
		t.Errorf("when = %q", got)
	}
	if got := values["items"]; len(got) != 1 || got[0] != `{"a":"b"}` {
		t.Errorf("items = %v", got)
	}
	if got := values.Get("bytes"); got != "eA==" {
		t.Errorf("bytes = %q", got)
	}
}

func TestMultipartBodyEscapesMemberName(t *testing.T) {
	name := `a"b`
	body, contentType, err := MultipartBody(map[string][]byte{name: []byte("x")}, FormEncoding{
		Name: name, ContentType: "application/pdf",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatal(err)
	}
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	part, err := reader.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if got := part.FormName(); got != name {
		t.Fatalf("FormName() = %q, want %q", got, name)
	}
	if got := part.Header.Get("X-Injected"); got != "" {
		t.Fatalf("injected header = %q", got)
	}
}

type formNamedBytes []byte

func TestFormBodyNamedByteTypes(t *testing.T) {
	type payload struct {
		Blob  formNamedBytes   `json:"blob"`
		Array [3]byte          `json:"array"`
		Blobs []formNamedBytes `json:"blobs"`
		Raw   json.RawMessage  `json:"raw"`
	}
	body, err := FormBody(payload{
		Blob:  formNamedBytes{1, 2, 3},
		Array: [3]byte{4, 5, 6},
		Blobs: []formNamedBytes{{1, 2, 3}, {4, 5, 6}},
		Raw:   json.RawMessage(`{"a":1}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	values, err := url.ParseQuery(string(body))
	if err != nil {
		t.Fatal(err)
	}
	if got := values.Get("blob"); got != "AQID" {
		t.Fatalf("blob = %q", got)
	}
	if got := values.Get("array"); got != "BAUG" {
		t.Fatalf("array = %q", got)
	}
	if got := values["blobs"]; len(got) != 2 || got[0] != "AQID" || got[1] != "BAUG" {
		t.Fatalf("blobs = %v", got)
	}
	if got := values.Get("raw"); got != `{"a":1}` {
		t.Fatalf("raw = %q", got)
	}
}

func TestMultipartBodyBase64Encoding(t *testing.T) {
	type payload struct {
		Digest  formNamedBytes   `json:"digest"`
		Digests []formNamedBytes `json:"digests"`
	}
	body, contentType, err := MultipartBody(payload{
		Digest:  formNamedBytes("hello"),
		Digests: []formNamedBytes{formNamedBytes("a"), formNamedBytes("b")},
	},
		FormEncoding{Name: "digest", Base64: true},
		FormEncoding{Name: "digests", Base64: true},
	)
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatal(err)
	}
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	fields := make(map[string][]string)
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if part.FileName() != "" {
			t.Fatalf("base64 member %q was written as a file part", part.FormName())
		}
		data, err := io.ReadAll(part)
		if err != nil {
			t.Fatal(err)
		}
		fields[part.FormName()] = append(fields[part.FormName()], string(data))
	}
	if got := fields["digest"]; len(got) != 1 || got[0] != "aGVsbG8=" {
		t.Fatalf("digest = %v", got)
	}
	if got := fields["digests"]; len(got) != 2 || got[0] != "YQ==" || got[1] != "Yg==" {
		t.Fatalf("digests = %v", got)
	}
}

func TestMultipartBodyNamedByteTypes(t *testing.T) {
	type payload struct {
		Blob  formNamedBytes   `json:"blob"`
		Array [3]byte          `json:"array"`
		Blobs []formNamedBytes `json:"blobs"`
		Raw   json.RawMessage  `json:"raw"`
	}
	body, contentType, err := MultipartBody(payload{
		Blob:  formNamedBytes{1, 2, 3},
		Array: [3]byte{4, 5, 6},
		Blobs: []formNamedBytes{{1, 2, 3}, {4, 5, 6}},
		Raw:   json.RawMessage(`{"a":1}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatal(err)
	}
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	files := make(map[string][][]byte)
	fields := make(map[string][]byte)
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(part)
		if err != nil {
			t.Fatal(err)
		}
		name := part.FormName()
		if part.FileName() != "" {
			files[name] = append(files[name], data)
		} else {
			fields[name] = data
		}
	}
	if got := files["blob"]; len(got) != 1 || !bytes.Equal(got[0], []byte{1, 2, 3}) {
		t.Fatalf("blob files = %v", got)
	}
	if got := files["array"]; len(got) != 1 || !bytes.Equal(got[0], []byte{4, 5, 6}) {
		t.Fatalf("array files = %v", got)
	}
	if got := files["blobs"]; len(got) != 2 || !bytes.Equal(got[0], []byte{1, 2, 3}) {
		t.Fatalf("blobs files = %v", got)
	}
	if got := fields["raw"]; string(got) != `{"a":1}` {
		t.Fatalf("raw field = %q", got)
	}
	if _, ok := files["raw"]; ok {
		t.Fatal("raw JSON value written as a file part")
	}
}

func TestMultipartBodyRawMessageValuesAreFields(t *testing.T) {
	type payload struct {
		Tags []json.RawMessage `json:"tags"`
	}
	body, contentType, err := MultipartBody(payload{
		Tags: []json.RawMessage{json.RawMessage(`"x"`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatal(err)
	}
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	part, err := reader.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if part.FileName() != "" {
		t.Fatalf("raw JSON value written as a file part: %q", part.FileName())
	}
	data, err := io.ReadAll(part)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `"x"` {
		t.Fatalf("part = %q", data)
	}
}
