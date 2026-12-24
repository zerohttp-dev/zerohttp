package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
)

func TestGenerateCommand(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Test API", Version: "1.0.0"},
		Paths: openapi.Paths{
			"/items": &openapi.PathItem{
				Get: &openapi.Operation{
					OperationID: "getItem",
					Responses: openapi.Responses{
						"200": &openapi.Response{
							Description: "OK",
							Content: map[string]*openapi.MediaType{
								"application/json": {
									Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
								},
							},
						},
					},
				},
			},
		},
	}

	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	spec := filepath.Join(t.TempDir(), "openapi.json")
	if err := os.WriteFile(spec, data, 0o600); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "client")
	args := []string{
		"-spec", spec,
		"-out", out,
		"-package", "testapi",
		"-module", "example.com/sdk/testapi",
	}
	if err := generate(args); err != nil {
		t.Fatalf("generate() error = %v", err)
	}

	for _, name := range []string{"client.gen.go", "doc.gen.go", "openapi.json", "zhclient.lock", "go.mod"} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	client, err := os.ReadFile(filepath.Join(out, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(client), "func (c *Client) GetItem(") {
		t.Fatal("generated client is missing GetItem")
	}

	checkArgs := append(append([]string(nil), args...), "-check")
	if err := generate(checkArgs); err != nil {
		t.Fatalf("generate(-check) error = %v", err)
	}
}

func TestGenerateRequiresSpec(t *testing.T) {
	err := generate(nil)
	if err == nil || !strings.Contains(err.Error(), "-spec is required") {
		t.Fatalf("generate() = %v, want a -spec error", err)
	}
}

func TestGenerateInvalidSpec(t *testing.T) {
	spec := filepath.Join(t.TempDir(), "openapi.json")
	if err := os.WriteFile(spec, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := generate([]string{
		"-spec", spec,
		"-out", t.TempDir(),
		"-package", "api",
	})
	if err == nil || !strings.Contains(err.Error(), "parse") {
		t.Fatalf("generate() = %v, want a parse error", err)
	}
}
