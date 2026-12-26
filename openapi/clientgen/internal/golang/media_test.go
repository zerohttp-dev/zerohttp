package golang_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/clienttest"
)

func mediaDocument() *openapi.Document {
	form := &openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"name"},
		Properties: map[string]*openapi.Schema{
			"name": {Type: openapi.Type{openapi.TypeString}},
			"age":  {Type: openapi.Type{openapi.TypeInteger}},
			"tags": {Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
		},
	}
	upload := &openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"file"},
		Properties: map[string]*openapi.Schema{
			"name": {Type: openapi.Type{openapi.TypeString}},
			"file": {Type: openapi.Type{openapi.TypeString}, Format: "binary"},
		},
	}
	return &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Media API", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"FormRequest":      form,
			"MultipartRequest": upload,
		}},
		Paths: openapi.Paths{
			"/form": &openapi.PathItem{Post: &openapi.Operation{
				OperationID: "sendForm",
				RequestBody: &openapi.RequestBody{
					Required: true,
					Content: map[string]*openapi.MediaType{
						"application/x-www-form-urlencoded": {Schema: &openapi.Schema{Ref: "#/components/schemas/FormRequest"}},
					},
				},
				Responses: openapi.Responses{"204": {Description: "No Content"}},
			}},
			"/multipart": &openapi.PathItem{Post: &openapi.Operation{
				OperationID: "upload",
				RequestBody: &openapi.RequestBody{
					Required: true,
					Content: map[string]*openapi.MediaType{
						"multipart/form-data": {Schema: &openapi.Schema{Ref: "#/components/schemas/MultipartRequest"}},
					},
				},
				Responses: openapi.Responses{"204": {Description: "No Content"}},
			}},
			"/text": &openapi.PathItem{Post: &openapi.Operation{
				OperationID: "sendText",
				RequestBody: &openapi.RequestBody{
					Required: true,
					Content: map[string]*openapi.MediaType{
						"text/plain": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
					},
				},
				Responses: openapi.Responses{
					"200": {
						Description: "OK",
						Content: map[string]*openapi.MediaType{
							"text/plain": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
						},
					},
				},
			}},
			"/raw": &openapi.PathItem{Post: &openapi.Operation{
				OperationID: "sendRaw",
				RequestBody: &openapi.RequestBody{
					Required: true,
					Content: map[string]*openapi.MediaType{
						"application/octet-stream": {},
					},
				},
				Responses: openapi.Responses{
					"200": {
						Description: "OK",
						Content: map[string]*openapi.MediaType{
							"application/octet-stream": {},
						},
					},
				},
			}},
		},
	}
}

func TestGenerateMediaTypes(t *testing.T) {
	dir := t.TempDir()
	if err := clientgen.Generate(mediaDocument(), clientgen.Options{
		Out:     dir,
		Package: "mediaapi",
		Module:  "example.com/sdk/mediaapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	client := string(data)
	normalized := strings.Join(strings.Fields(client), " ")
	for _, want := range []string{
		"SendForm(ctx context.Context, body *FormRequest) error",
		"Upload(ctx context.Context, body *MultipartRequest) error",
		"SendText(ctx context.Context, body *string) (string, error)",
		"SendRaw(ctx context.Context, body io.Reader) (*zhclient.Stream, error)",
		"zhclient.FormBody(body)",
		"zhclient.MultipartBody(body)",
		"req.BodyReader = body",
		"req.Body = []byte(zhclient.Value(body))",
		"c.Client.DoStream(ctx, req)",
		"c.Client.DoText(ctx, req)",
	} {
		if !strings.Contains(normalized, want) {
			t.Errorf("client is missing %q:\n%s", want, client)
		}
	}

	source := `package mediaapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	zhclient "go.zerohttp.dev/client/v2"
)

func TestMediaOperations(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/form":
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			if r.Form.Get("name") != "Ada" || r.Form.Get("age") != "36" {
				t.Errorf("form = %v", r.Form)
			}
			if got := r.Form["tags"]; len(got) != 2 {
				t.Errorf("tags = %v", got)
			}
			w.WriteHeader(http.StatusNoContent)
		case "/multipart":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Error(err)
			}
			if r.FormValue("name") != "Ada" {
				t.Errorf("name = %q", r.FormValue("name"))
			}
			file, header, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				break
			}
			defer file.Close()
			data, _ := io.ReadAll(file)
			if header.Filename != "file" || string(data) != "payload" {
				t.Errorf("file = %q %q", header.Filename, data)
			}
			w.WriteHeader(http.StatusNoContent)
		case "/text":
			data, _ := io.ReadAll(r.Body)
			if string(data) != "hello" {
				t.Errorf("body = %q", data)
			}
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "world")
		case "/raw":
			data, _ := io.ReadAll(r.Body)
			if string(data) != "raw body" {
				t.Errorf("body = %q", data)
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = io.WriteString(w, "raw response")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c, err := NewClient(zhclient.WithBaseURL(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	age := int64(36)
	form := &FormRequest{Name: "Ada", Age: &age, Tags: zhclient.Some([]string{"a", "b"})}
	if err := c.SendForm(context.Background(), form); err != nil {
		t.Fatalf("SendForm() error = %v", err)
	}
	uploadName := "Ada"
	if err := c.Upload(context.Background(), &MultipartRequest{Name: &uploadName, File: []byte("payload")}); err != nil {
		t.Fatalf("Upload() error = %v", err)
	}
	text := "hello"
	got, err := c.SendText(context.Background(), &text)
	if err != nil || got != "world" {
		t.Fatalf("SendText() = %q, %v", got, err)
	}

	stream, err := c.SendRaw(context.Background(), strings.NewReader("raw body"))
	if err != nil {
		t.Fatalf("SendRaw() error = %v", err)
	}
	defer stream.Close()
	data, err := io.ReadAll(stream.Body)
	if err != nil || string(data) != "raw response" {
		t.Fatalf("SendRaw() body = %q, %v", data, err)
	}

}
`
	if err := os.WriteFile(filepath.Join(dir, "media_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}

	clienttest.CompileGenerated(t, dir)
	clienttest.TestGenerated(t, dir)
}
