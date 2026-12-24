package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen"
)

func testDocument() *openapi.Document {
	return &openapi.Document{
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
}

func writeSpec(t *testing.T, doc *openapi.Document) string {
	t.Helper()
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	spec := filepath.Join(t.TempDir(), "openapi.json")
	if err := os.WriteFile(spec, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return spec
}

func TestRun(t *testing.T) {
	spec := writeSpec(t, testDocument())
	out := filepath.Join(t.TempDir(), "client")

	tests := []struct {
		name       string
		args       []string
		stdin      io.Reader
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{
			name:       "no arguments",
			wantCode:   2,
			wantStderr: "Usage:",
		},
		{
			name:       "unknown command",
			args:       []string{"unknown"},
			wantCode:   2,
			wantStderr: `unknown command "unknown"`,
		},
		{
			name:       "version",
			args:       []string{"version"},
			wantCode:   0,
			wantStdout: clientgen.Version + "\n",
		},
		{
			name:       "help",
			args:       []string{"help"},
			wantCode:   0,
			wantStderr: "Usage:",
		},
		{
			name:       "short help",
			args:       []string{"-h"},
			wantCode:   0,
			wantStderr: "Usage:",
		},
		{
			name:       "generate from file",
			args:       []string{"generate", "-spec", spec, "-out", out, "-package", "testapi", "-module", "example.com/sdk/testapi"},
			wantCode:   0,
			wantStderr: "",
		},
		{
			name:       "generate from stdin",
			args:       []string{"generate", "-spec", "-", "-out", filepath.Join(t.TempDir(), "client"), "-package", "testapi"},
			stdin:      bytes.NewReader(mustMarshal(t, testDocument())),
			wantCode:   0,
			wantStderr: "",
		},
		{
			name:       "generate help",
			args:       []string{"generate", "-h"},
			wantCode:   0,
			wantStderr: "Usage:",
		},
		{
			name:       "generate missing spec",
			args:       []string{"generate"},
			wantCode:   1,
			wantStderr: "-spec is required",
		},
		{
			name:       "generate read error",
			args:       []string{"generate", "-spec", filepath.Join(t.TempDir(), "missing.json"), "-out", t.TempDir(), "-package", "api"},
			wantCode:   1,
			wantStderr: "read spec",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(tt.args, &stdout, &stderr, tt.stdin)
			if code != tt.wantCode {
				t.Fatalf("run() = %d, want %d\nstderr: %s", code, tt.wantCode, stderr.String())
			}
			if tt.wantStdout != "" && !strings.Contains(stdout.String(), tt.wantStdout) {
				t.Errorf("stdout = %q, want substring %q", stdout.String(), tt.wantStdout)
			}
			if tt.wantStderr != "" && !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want substring %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}

func mustMarshal(t *testing.T, doc *openapi.Document) []byte {
	t.Helper()
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestGenerateCommand(t *testing.T) {
	spec := writeSpec(t, testDocument())
	out := filepath.Join(t.TempDir(), "client")
	args := []string{
		"-spec", spec,
		"-out", out,
		"-package", "testapi",
		"-module", "example.com/sdk/testapi",
	}
	if err := generate(args, io.Discard, strings.NewReader("")); err != nil {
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
	if err := generate(checkArgs, io.Discard, strings.NewReader("")); err != nil {
		t.Fatalf("generate(-check) error = %v", err)
	}
}

func TestGenerateRequiresSpec(t *testing.T) {
	err := generate(nil, io.Discard, strings.NewReader(""))
	if err == nil || !strings.Contains(err.Error(), "-spec is required") {
		t.Fatalf("generate() = %v, want a -spec error", err)
	}
}

func TestGenerateRequiresOutAndPackage(t *testing.T) {
	spec := writeSpec(t, testDocument())

	err := generate([]string{"-spec", spec}, io.Discard, strings.NewReader(""))
	if err == nil || !strings.Contains(err.Error(), "-out is required") {
		t.Fatalf("generate() = %v, want an -out error", err)
	}

	err = generate([]string{"-spec", spec, "-out", t.TempDir()}, io.Discard, strings.NewReader(""))
	if err == nil || !strings.Contains(err.Error(), "-package is required") {
		t.Fatalf("generate() = %v, want a -package error", err)
	}
}

func TestGenerateUnexpectedArguments(t *testing.T) {
	err := generate([]string{"extra"}, io.Discard, strings.NewReader(""))
	if err == nil || !strings.Contains(err.Error(), "unexpected arguments") {
		t.Fatalf("generate() = %v, want an unexpected arguments error", err)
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
	}, io.Discard, strings.NewReader(""))
	if err == nil || !strings.Contains(err.Error(), "parse") {
		t.Fatalf("generate() = %v, want a parse error", err)
	}
}

func TestGenerateInvalidModule(t *testing.T) {
	spec := writeSpec(t, testDocument())
	err := generate([]string{
		"-spec", spec,
		"-out", t.TempDir(),
		"-package", "api",
		"-module", "bad module",
	}, io.Discard, strings.NewReader(""))
	if err == nil || !strings.Contains(err.Error(), "module path") {
		t.Fatalf("generate() = %v, want a module path error", err)
	}
}

func TestReadSpec(t *testing.T) {
	t.Run("stdin", func(t *testing.T) {
		got, err := readSpec("-", strings.NewReader("spec"))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "spec" {
			t.Fatalf("readSpec() = %q", got)
		}
	})

	t.Run("stdin error", func(t *testing.T) {
		_, err := readSpec("-", errorReader{})
		if err == nil || !strings.Contains(err.Error(), "read stdin") {
			t.Fatalf("readSpec() = %v, want a stdin error", err)
		}
	})

	t.Run("file error", func(t *testing.T) {
		_, err := readSpec(filepath.Join(t.TempDir(), "missing.json"), strings.NewReader(""))
		if err == nil || !strings.Contains(err.Error(), "read spec") {
			t.Fatalf("readSpec() = %v, want a file error", err)
		}
	})
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) {
	return 0, errors.New("boom")
}
