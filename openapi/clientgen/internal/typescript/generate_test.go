package typescript_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/clienttest"
)

func TestGenerateTypeScriptUsersAPI(t *testing.T) {
	doc := clienttest.LoadUsersDocument(t)
	dir := t.TempDir()

	if err := clientgen.Generate(doc, clientgen.Options{
		Language: "ts",
		Out:      dir,
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	clienttest.AssertGeneratedTree(t, dir, clienttest.Fixture(t, "usersapi-ts"), *updateGolden)
	compileTypeScript(t, dir)
}

func TestGenerateTypeScriptDeterministic(t *testing.T) {
	doc := clienttest.LoadUsersDocument(t)
	first := t.TempDir()
	second := t.TempDir()

	for _, dir := range []string{first, second} {
		if err := clientgen.Generate(doc, clientgen.Options{Language: "ts", Out: dir}); err != nil {
			t.Fatalf("clientgen.Generate() error = %v", err)
		}
	}

	if !slices.Equal(clienttest.ReadTree(t, first), clienttest.ReadTree(t, second)) {
		t.Fatal("generated file sets differ")
	}
	for _, rel := range clienttest.ReadTree(t, first) {
		firstData, err := os.ReadFile(filepath.Join(first, filepath.FromSlash(rel))) //nolint:gosec // test-controlled path
		if err != nil {
			t.Fatal(err)
		}
		secondData, err := os.ReadFile(filepath.Join(second, filepath.FromSlash(rel))) //nolint:gosec // test-controlled path
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(firstData, secondData) {
			t.Errorf("%s is not deterministic", rel)
		}
	}
}

func TestGenerateTypeScriptCheck(t *testing.T) {
	doc := clienttest.LoadUsersDocument(t)
	dir := t.TempDir()
	opts := clientgen.Options{Language: "ts", Out: dir}

	if err := clientgen.Generate(doc, opts); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	check := opts
	check.Check = true
	if err := clientgen.Generate(doc, check); err != nil {
		t.Fatalf("clientgen.Generate(Check) error = %v", err)
	}

	clienttest.AppendFile(t, filepath.Join(dir, "client.gen.ts"), "\n// drift\n")
	if err := clientgen.Generate(doc, check); err == nil {
		t.Fatal("clientgen.Generate(Check) after edit = nil, want an out of date error")
	}
}

func TestGenerateTypeScriptParityFeatures(t *testing.T) {
	doc := clienttest.LoadDocument(t, "typescript", "parity.json")
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Language: "ts", Out: dir}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	models := readGenerated(t, dir, "models.gen.ts")
	for _, want := range []string{
		"export interface AccountInput",
		"export interface AccountOutput",
	} {
		if !bytes.Contains([]byte(models), []byte(want)) {
			t.Errorf("models.gen.ts does not contain %q:\n%s", want, models)
		}
	}

	params := readGenerated(t, dir, "params.gen.ts")
	for _, want := range []string{
		"filter?: Models.ListUsersParamsFilter",
		"session?: string",
		"flags?: Array<string>",
		"optionalTags?: Array<string> | null",
	} {
		if !bytes.Contains([]byte(params), []byte(want)) {
			t.Errorf("params.gen.ts does not contain %q:\n%s", want, params)
		}
	}

	client := readGenerated(t, dir, "client.gen.ts")
	for _, want := range []string{
		"deepObject(\"filter\", params.filter)",
		`headers.set("X-Filter", joinObject(params.xFilter, false, ","))`,
		"cookies.push(\"flags=\" + formatCookieValue(params.flags.map(formatValue).join(\",\")))",
		`rawQuery += "&" + "raw" + "=" + encodeQueryValueReserved(params.raw)`,
		"headers.set(\"Idempotency-Key\", newIdempotencyKey())",
		`security: [[{ name: "oauth", scopes: ["write"] }]]`,
		`baseUrl: "https://alt.example.com/v2"`,
		"body: formBody(body)",
		"body: multipartBody(body)",
		"async submitBlob(body: Uint8Array, options?: CallOptions): Promise<void>",
		"path: \"/conditional/\" + encodePathParam(id)",
		"return this.http.requestText(request)",
		"return this.http.stream(request)",
		"new SseStream<Models.Event>",
		"new SseStream<string>",
		"decode: sseString",
		"allowNotModified: true",
		"async *listUsersPages(",
		"return this.http.request<Results.GetConditionalResult>(request, Results.decodeGetConditionalResult)",
	} {
		if !bytes.Contains([]byte(client), []byte(want)) {
			t.Errorf("client.gen.ts does not contain %q:\n%s", want, client)
		}
	}

	results := readGenerated(t, dir, "results.gen.ts")
	for _, want := range []string{
		"export interface ListUsersResult",
		"pagination(): PaginationInfo",
		"rateLimit(): RateLimitInfo | undefined",
		"export interface GetConditionalResult",
		"notModified: boolean",
		"etag?: string",
		"lastModified?: Date",
	} {
		if !bytes.Contains([]byte(results), []byte(want)) {
			t.Errorf("results.gen.ts does not contain %q:\n%s", want, results)
		}
	}

	errors := readGenerated(t, dir, "errors.gen.ts")
	for _, want := range []string{
		"export class ListUsersError extends ApiError",
		"status5xx?: Models.Problem",
		"rateLimit(): RateLimitInfo | undefined",
		"export class UpdateUserError extends ApiError",
	} {
		if !bytes.Contains([]byte(errors), []byte(want)) {
			t.Errorf("errors.gen.ts does not contain %q:\n%s", want, errors)
		}
	}

	compileTypeScript(t, dir)
}

func TestGenerateTypeScriptTypes(t *testing.T) {
	var doc openapi.Document
	if err := json.Unmarshal([]byte(typesDocument), &doc); err != nil {
		t.Fatalf("decode document: %v", err)
	}
	dir := t.TempDir()
	if err := clientgen.Generate(&doc, clientgen.Options{Language: "ts", Out: dir}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	models := readGenerated(t, dir, "models.gen.ts")
	for _, want := range []string{
		`export type Status = "active" | "in | active"`,
		"export type Maybe = string | null",
		"export type MaybeName = Name | null",
		"export type General = string | number",
		"generalInline?: string | number",
		"nameMap?: Record<string, Name>",
		"export type NullableObject = {",
		"export interface Client2",
		"child?: Node",
		"note?: string",
	} {
		if !bytes.Contains([]byte(models), []byte(want)) {
			t.Errorf("models.gen.ts does not contain %q:\n%s", want, models)
		}
	}
	if bytes.Contains([]byte(models), []byte("Models.")) {
		t.Errorf("models.gen.ts qualifies its own declarations:\n%s", models)
	}

	params := readGenerated(t, dir, "params.gen.ts")
	for _, want := range []string{
		`import type * as Models from "./models.gen.js"`,
		"status?: Models.Status",
		"maybeName?: Models.Name | null",
		"maybeTags?: Models.Names | null",
		"binaryQuery?: string",
	} {
		if !bytes.Contains([]byte(params), []byte(want)) {
			t.Errorf("params.gen.ts does not contain %q:\n%s", want, params)
		}
	}

	client := readGenerated(t, dir, "client.gen.ts")
	for _, want := range []string{
		`addQueryValue(query, "tags", params.tags.map(formatValue).join(","))`,
		`addQueryValue(query, "mode", params.mode.map(formatValue).join("|"))`,
		`headers.set("X-Trace", formatValue(params.xTrace))`,
		"return this.http.requestJSON<Models.Envelope>(request)",
		"return this.http.requestJSON<Record<string, Models.Name>>(request)",
		"async createThing(\n    body: Models.ThingCreate,\n    params?: Params.CreateThingParams,\n    options?: CallOptions,\n  ): Promise<void> {",
	} {
		if !bytes.Contains([]byte(client), []byte(want)) {
			t.Errorf("client.gen.ts does not contain %q:\n%s", want, client)
		}
	}

	compileTypeScript(t, dir)
}

func readGenerated(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

const typesDocument = `{
  "openapi": "3.1.0",
  "info": {"title": "Types", "version": "1.0.0"},
  "paths": {
    "/things/{id}": {
      "get": {
        "operationId": "getThing",
        "parameters": [
          {"name": "id", "in": "path", "required": true, "schema": {"type": "integer"}},
          {"name": "status", "in": "query", "schema": {"$ref": "#/components/schemas/Status"}},
          {"name": "tags", "in": "query", "style": "form", "explode": false, "schema": {"type": "array", "items": {"type": "string"}}},
          {"name": "X-Trace", "in": "header", "schema": {"type": "string"}},
          {"name": "mode", "in": "query", "style": "pipeDelimited", "explode": false, "schema": {"type": "array", "items": {"type": "string"}}},
          {"name": "maybeName", "in": "query", "schema": {"anyOf": [{"$ref": "#/components/schemas/Name"}, {"type": "null"}]}},
          {"name": "maybeTags", "in": "query", "schema": {"anyOf": [{"$ref": "#/components/schemas/Names"}, {"type": "null"}]}},
          {"name": "binaryQuery", "in": "query", "schema": {"type": "string", "format": "binary"}}
        ],
        "responses": {
          "200": {"description": "OK", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Envelope"}}}},
          "404": {"description": "Missing"}
        }
      }
    },
    "/things": {
      "post": {
        "operationId": "createThing",
        "parameters": [
          {"name": "dryRun", "in": "query", "schema": {"type": "boolean"}}
        ],
        "requestBody": {
          "required": true,
          "content": {"application/json": {"schema": {"$ref": "#/components/schemas/ThingCreate"}}}
        },
        "responses": {"204": {"description": "Created"}}
      }
    },
    "/map": {
      "get": {
        "operationId": "getMap",
        "responses": {
          "200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "additionalProperties": {"$ref": "#/components/schemas/Name"}}}}}
        }
      }
    }
  },
  "components": {
    "schemas": {
      "Status": {"type": "string", "enum": ["active", "in | active"]},
      "Name": {"type": "string"},
      "Names": {"type": "array", "items": {"$ref": "#/components/schemas/Name"}},
      "Maybe": {"anyOf": [{"type": "string"}, {"type": "null"}]},
      "MaybeName": {"anyOf": [{"$ref": "#/components/schemas/Name"}, {"type": "null"}]},
      "General": {"anyOf": [{"type": "string"}, {"type": "integer"}]},
      "Base": {"type": "object", "required": ["id"], "properties": {"id": {"type": "integer"}}},
      "Combined": {"allOf": [{"$ref": "#/components/schemas/Base"}, {"type": "object", "properties": {"note": {"type": "string"}}}]},
      "Node": {"type": "object", "properties": {"child": {"$ref": "#/components/schemas/Node"}, "value": {"type": "string"}}},
      "NullableObject": {"type": ["object", "null"], "properties": {"name": {"type": "string"}}},
      "Client": {"type": "object", "properties": {"id": {"type": "string"}}},
      "ThingCreate": {"type": "object", "required": ["name"], "properties": {"name": {"type": "string"}}},
      "Envelope": {
        "type": "object",
        "properties": {
          "status": {"$ref": "#/components/schemas/Status"},
          "maybe": {"$ref": "#/components/schemas/Maybe"},
          "combined": {"$ref": "#/components/schemas/Combined"},
          "node": {"$ref": "#/components/schemas/Node"},
          "nullableObject": {"$ref": "#/components/schemas/NullableObject"},
          "client": {"$ref": "#/components/schemas/Client"},
          "map": {"type": "object", "additionalProperties": {"type": "number"}},
          "choice": {"oneOf": [{"type": "string"}, {"type": "number"}]},
          "maybeName": {"$ref": "#/components/schemas/MaybeName"},
          "general": {"$ref": "#/components/schemas/General"},
          "generalInline": {"anyOf": [{"type": "string"}, {"type": "integer"}]},
          "names": {"$ref": "#/components/schemas/Names"},
          "nameMap": {"type": "object", "additionalProperties": {"$ref": "#/components/schemas/Name"}},
          "nested": {"type": "object", "properties": {"deep": {"type": "boolean"}}}
        }
      }
    }
  }
}`

func TestTypeScriptGeneratedClientRuntime(t *testing.T) {
	tsc, err := exec.LookPath("tsc")
	if err != nil {
		t.Skip("tsc is not installed")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}

	tsclientDir, err := filepath.Abs(filepath.Join(clienttest.Dir(t), "tsclient"))
	if err != nil {
		t.Fatal(err)
	}
	runCommand(t, tsclientDir, tsc, "-p", "tsconfig.json")

	doc := clienttest.LoadDocument(t, "typescript", "parity.json")
	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Language: "ts", Out: dir}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	testdata := clienttest.Fixture(t, "typescript")
	for _, name := range []string{"package.json", "tsconfig.json", "client.test.mjs", "wire.json"} {
		data, err := os.ReadFile(filepath.Join(testdata, name)) //nolint:gosec // test-controlled path
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil { //nolint:gosec // test-controlled path
			t.Fatal(err)
		}
	}
	moduleDir := filepath.Join(dir, "node_modules", "@zerohttp")
	if err := os.MkdirAll(moduleDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(tsclientDir, filepath.Join(moduleDir, "client")); err != nil {
		t.Fatalf("link runtime package: %v", err)
	}

	runCommand(t, dir, tsc, "-p", "tsconfig.json")
	runCommand(t, dir, node, "--test", "client.test.mjs")
}

func runCommand(t *testing.T, dir, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...) //nolint:gosec // test resolves tool names from PATH
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s failed: %v\n%s", name, strings.Join(args, " "), err, out)
	}
}

// compileTypeScript type-checks the generated package with the local runtime
// source mapped to @zerohttp/client.
func compileTypeScript(t *testing.T, dir string) {
	t.Helper()
	tsc, err := exec.LookPath("tsc")
	if err != nil {
		t.Skip("tsc is not installed")
	}
	runtime, err := filepath.Abs(filepath.Join(clienttest.Dir(t), "tsclient", "src", "index.ts"))
	if err != nil {
		t.Fatal(err)
	}

	tsconfig := map[string]any{
		"compilerOptions": map[string]any{
			"target":                     "ES2022",
			"module":                     "ESNext",
			"moduleResolution":           "Bundler",
			"lib":                        []string{"ES2022", "DOM", "DOM.Iterable"},
			"strict":                     true,
			"exactOptionalPropertyTypes": true,
			"noUnusedLocals":             true,
			"noEmit":                     true,
			"skipLibCheck":               true,
			"paths": map[string]any{
				clientgen.TSRuntimePackage: []string{filepath.ToSlash(runtime)},
			},
		},
		"include": []string{"*.gen.ts"},
	}
	data, err := json.MarshalIndent(tsconfig, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tsconfig.json"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(tsc, "--project", "tsconfig.json") //nolint:gosec // tsc is resolved from PATH for the test
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated TypeScript does not type-check: %v\n%s", err, out)
	}
}

func TestGenerateTypeScriptPaginationImports(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Pets", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"Pet": {Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
				"name": {Type: openapi.Type{openapi.TypeString}},
			}},
		}},
		Paths: openapi.Paths{"/pets": {Get: &openapi.Operation{
			OperationID: "listPets",
			Parameters: []*openapi.Parameter{{
				Name: "page", In: "query", Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}},
			}},
			Responses: openapi.Responses{"200": {
				Description: "OK",
				Headers: map[string]*openapi.Header{
					"X-Total":       {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}},
					"X-Total-Pages": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}},
					"X-Page":        {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}},
					"X-Per-Page":    {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}},
				},
				Content: map[string]*openapi.MediaType{
					"application/json": {Schema: &openapi.Schema{
						Type:  openapi.Type{openapi.TypeArray},
						Items: &openapi.Schema{Ref: "#/components/schemas/Pet"},
					}},
				},
			}},
		}}},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Language: "ts", Out: dir}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	client := readGenerated(t, dir, "client.gen.ts")
	for _, want := range []string{
		`import type * as Models from "./models.gen.js"`,
		"AsyncGenerator<Array<Models.Pet>, void, void>",
	} {
		if !bytes.Contains([]byte(client), []byte(want)) {
			t.Errorf("client.gen.ts does not contain %q:\n%s", want, client)
		}
	}
	compileTypeScript(t, dir)
}

func TestGenerateTypeScriptNameCollisions(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Collisions", Version: "1.0.0"},
		Paths: openapi.Paths{
			"/events/{response}": {Get: &openapi.Operation{
				OperationID: "streamEvent",
				Parameters: []*openapi.Parameter{{
					Name: "response", In: "path", Required: true,
					Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
				}},
				Responses: openapi.Responses{"200": {
					Description: "OK",
					Content: map[string]*openapi.MediaType{
						"text/event-stream": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
					},
				}},
			}},
			"/pages/{page}": {Get: &openapi.Operation{
				OperationID: "listPages",
				Parameters: []*openapi.Parameter{
					{Name: "page", In: "path", Required: true, Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}},
					{Name: "page", In: "query", Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}},
				},
				Responses: openapi.Responses{"200": {
					Description: "OK",
					Headers: map[string]*openapi.Header{
						"X-Total":       {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}},
						"X-Total-Pages": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}},
						"X-Page":        {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}},
						"X-Per-Page":    {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}},
					},
					Content: map[string]*openapi.MediaType{
						"application/json": {Schema: &openapi.Schema{
							Type:  openapi.Type{openapi.TypeArray},
							Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
						}},
					},
				}},
			}},
			"/a/{arguments}": {Get: &openapi.Operation{
				OperationID: "getArguments",
				Parameters: []*openapi.Parameter{{
					Name: "arguments", In: "path", Required: true,
					Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
				}},
				Responses: openapi.Responses{"204": {Description: "No Content"}},
			}},
			"/b/{eval}": {Get: &openapi.Operation{
				OperationID: "getEval",
				Parameters: []*openapi.Parameter{{
					Name: "eval", In: "path", Required: true,
					Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
				}},
				Responses: openapi.Responses{"204": {Description: "No Content"}},
			}},
			"/c/{formatValue}": {Get: &openapi.Operation{
				OperationID: "getFormat",
				Parameters: []*openapi.Parameter{{
					Name: "formatValue", In: "path", Required: true,
					Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
				}},
				Responses: openapi.Responses{"204": {Description: "No Content"}},
			}},
		},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Language: "ts", Out: dir}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	client := readGenerated(t, dir, "client.gen.ts")
	for _, want := range []string{
		"response2: string,",
		"page2: number,",
		"getArguments(argumentsValue: string",
		"getEval(evalValue: string",
		"getFormat(formatValue2: string",
	} {
		if !bytes.Contains([]byte(client), []byte(want)) {
			t.Errorf("client.gen.ts does not contain %q:\n%s", want, client)
		}
	}
	compileTypeScript(t, dir)
}

func TestGenerateTypeScriptMultipartBinary(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Uploads", Version: "1.0.0"},
		Paths: openapi.Paths{"/upload": {Post: &openapi.Operation{
			OperationID: "upload",
			RequestBody: &openapi.RequestBody{
				Required: true,
				Content: map[string]*openapi.MediaType{"multipart/form-data": {Schema: &openapi.Schema{
					Type: openapi.Type{openapi.TypeObject},
					Properties: map[string]*openapi.Schema{
						"binaryFile": {Type: openapi.Type{openapi.TypeString}, Format: "binary"},
						"byteFile":   {Type: openapi.Type{openapi.TypeString}, Format: "byte"},
						"metadata": {Type: openapi.Type{openapi.TypeObject}, Properties: map[string]*openapi.Schema{
							"avatar": {Type: openapi.Type{openapi.TypeString}, Format: "binary"},
						}},
					},
				}}},
			},
			Responses: openapi.Responses{"204": {Description: "No Content"}},
		}}},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Language: "ts", Out: dir}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	models := readGenerated(t, dir, "models.gen.ts")
	for _, want := range []string{
		"binaryFile?: Uint8Array | Blob",
		"byteFile?: string",
		"avatar?: string",
	} {
		if !bytes.Contains([]byte(models), []byte(want)) {
			t.Errorf("models.gen.ts does not contain %q:\n%s", want, models)
		}
	}
	client := readGenerated(t, dir, "client.gen.ts")
	for _, want := range []string{
		`multipartBody(body, ["binaryFile"])`,
	} {
		if !bytes.Contains([]byte(client), []byte(want)) {
			t.Errorf("client.gen.ts does not contain %q:\n%s", want, client)
		}
	}
	if bytes.Contains([]byte(models), []byte("avatar?: Uint8Array")) {
		t.Errorf("nested binary member is not a base64 string:\n%s", models)
	}
	compileTypeScript(t, dir)
}

func TestGenerateTypeScriptMultipartBinaryComponent(t *testing.T) {
	for _, paths := range [][2]string{
		{"/json", "/multipart"},
		{"/a-multipart", "/z-json"},
	} {
		t.Run(strings.TrimPrefix(paths[0], "/")+"-"+strings.TrimPrefix(paths[1], "/"), func(t *testing.T) {
			doc := &openapi.Document{
				OpenAPI: "3.1.0",
				Info:    openapi.Info{Title: "Uploads", Version: "1.0.0"},
				Components: openapi.Components{Schemas: map[string]*openapi.Schema{
					"Upload": {
						Type: openapi.Type{openapi.TypeObject},
						Properties: map[string]*openapi.Schema{
							"avatar": {Type: openapi.Type{openapi.TypeString}, Format: "binary"},
							"name":   {Type: openapi.Type{openapi.TypeString}},
						},
					},
				}},
				Paths: openapi.Paths{
					paths[0]: {Post: &openapi.Operation{
						OperationID: "uploadJson",
						RequestBody: &openapi.RequestBody{
							Required: true,
							Content: map[string]*openapi.MediaType{
								"application/json": {Schema: &openapi.Schema{Ref: "#/components/schemas/Upload"}},
							},
						},
						Responses: openapi.Responses{"204": {Description: "No Content"}},
					}},
					paths[1]: {Post: &openapi.Operation{
						OperationID: "uploadMultipart",
						RequestBody: &openapi.RequestBody{
							Required: true,
							Content: map[string]*openapi.MediaType{
								"multipart/form-data": {Schema: &openapi.Schema{Ref: "#/components/schemas/Upload"}},
							},
						},
						Responses: openapi.Responses{"204": {Description: "No Content"}},
					}},
				},
			}

			dir := t.TempDir()
			if err := clientgen.Generate(doc, clientgen.Options{Language: "ts", Out: dir}); err != nil {
				t.Fatalf("clientgen.Generate() error = %v", err)
			}
			models := readGenerated(t, dir, "models.gen.ts")
			for _, want := range []string{
				"export interface Upload {",
				"avatar?: string",
				"export interface UploadForm {",
				"avatar?: Uint8Array | Blob",
			} {
				if !bytes.Contains([]byte(models), []byte(want)) {
					t.Errorf("models.gen.ts does not contain %q:\n%s", want, models)
				}
			}
			client := readGenerated(t, dir, "client.gen.ts")
			for _, want := range []string{
				"body: Models.Upload,",
				"body: Models.UploadForm,",
			} {
				if !bytes.Contains([]byte(client), []byte(want)) {
					t.Errorf("client.gen.ts does not contain %q:\n%s", want, client)
				}
			}
			compileTypeScript(t, dir)
		})
	}
}

func TestGenerateTypeScriptRejectsArrayEnum(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Items", Version: "1.0.0"},
		Paths: openapi.Paths{"/items": {Get: &openapi.Operation{
			OperationID: "listItems",
			Responses: openapi.Responses{"200": {
				Description: "OK",
				Content: map[string]*openapi.MediaType{"application/json": {Schema: &openapi.Schema{
					Type:  openapi.Type{openapi.TypeArray},
					Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
					Enum:  []any{"a", "b"},
				}}},
			}},
		}}},
	}
	err := clientgen.Generate(doc, clientgen.Options{Language: "ts", Out: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), `enums on "array"`) {
		t.Fatalf("Generate() error = %v, want an array enum error", err)
	}
}

func TestGenerateTypeScriptPathNullability(t *testing.T) {
	nullable := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Paths", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"MaybeID": {Type: openapi.Type{openapi.TypeString, openapi.TypeNull}},
		}},
		Paths: openapi.Paths{"/items/{id}": {Get: &openapi.Operation{
			OperationID: "getItem",
			Parameters: []*openapi.Parameter{{
				Name: "id", In: "path", Required: true,
				Schema: &openapi.Schema{Ref: "#/components/schemas/MaybeID"},
			}},
			Responses: openapi.Responses{"204": {Description: "No Content"}},
		}}},
	}
	err := clientgen.Generate(nullable, clientgen.Options{Language: "ts", Out: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "nullable path parameters") {
		t.Fatalf("nullable path Generate() error = %v", err)
	}

	enum := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Paths", Version: "1.0.0"},
		Paths: openapi.Paths{"/items/{slug}": {Get: &openapi.Operation{
			OperationID: "getItem",
			Parameters: []*openapi.Parameter{{
				Name: "slug", In: "path", Required: true,
				Schema: &openapi.Schema{
					Type: openapi.Type{openapi.TypeString},
					Enum: []any{"a | null", "b"},
				},
			}},
			Responses: openapi.Responses{"204": {Description: "No Content"}},
		}}},
	}
	dir := t.TempDir()
	if err := clientgen.Generate(enum, clientgen.Options{Language: "ts", Out: dir}); err != nil {
		t.Fatalf("enum path Generate() error = %v", err)
	}
	client := readGenerated(t, dir, "client.gen.ts")
	if !bytes.Contains([]byte(client), []byte(`slug: "a | null" | "b"`)) {
		t.Errorf("client.gen.ts does not contain the literal enum type:\n%s", client)
	}
	compileTypeScript(t, dir)
}

func TestGenerateTypeScriptSSEStringEnum(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Events", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"EventKind": {Type: openapi.Type{openapi.TypeString}, Enum: []any{"a", "b"}},
		}},
		Paths: openapi.Paths{"/events": {Get: &openapi.Operation{
			OperationID: "listEvents",
			Responses: openapi.Responses{"200": {
				Description: "OK",
				Content: map[string]*openapi.MediaType{
					"text/event-stream": {Schema: &openapi.Schema{Ref: "#/components/schemas/EventKind"}},
				},
			}},
		}}},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Language: "ts", Out: dir}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	client := readGenerated(t, dir, "client.gen.ts")
	for _, want := range []string{
		"SseStream<Models.EventKind>",
		"decode: (data: Uint8Array) => sseString(data) as Models.EventKind",
	} {
		if !bytes.Contains([]byte(client), []byte(want)) {
			t.Errorf("client.gen.ts does not contain %q:\n%s", want, client)
		}
	}
	compileTypeScript(t, dir)
}

func TestGenerateTypeScriptSSEBinaryEvents(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Events", Version: "1.0.0"},
		Paths: openapi.Paths{
			"/bytes": {Get: &openapi.Operation{
				OperationID: "streamBytes",
				Responses: openapi.Responses{"200": {
					Description: "OK",
					Content: map[string]*openapi.MediaType{
						"text/event-stream": {Schema: &openapi.Schema{
							Type:   openapi.Type{openapi.TypeString},
							Format: "byte",
						}},
					},
				}},
			}},
			"/binary": {Get: &openapi.Operation{
				OperationID: "streamBinary",
				Responses: openapi.Responses{"200": {
					Description: "OK",
					Content: map[string]*openapi.MediaType{
						"text/event-stream": {Schema: &openapi.Schema{
							Type:   openapi.Type{openapi.TypeString},
							Format: "binary",
						}},
					},
				}},
			}},
		},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Language: "ts", Out: dir}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	client := readGenerated(t, dir, "client.gen.ts")
	for _, want := range []string{
		"SseStream<Uint8Array>",
		"decode: (data: Uint8Array) => sseBytes(data) as Uint8Array",
		"sseBytes,",
	} {
		if !bytes.Contains([]byte(client), []byte(want)) {
			t.Errorf("client.gen.ts does not contain %q:\n%s", want, client)
		}
	}
	compileTypeScript(t, dir)
}

func TestGenerateTypeScriptRejectsGETBody(t *testing.T) {
	body := &openapi.RequestBody{
		Content: map[string]*openapi.MediaType{
			"application/json": {Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeObject}}},
		},
	}
	methods := []struct {
		name string
		set  func(*openapi.PathItem, *openapi.Operation)
	}{
		{"GET", func(path *openapi.PathItem, op *openapi.Operation) { path.Get = op }},
		{"HEAD", func(path *openapi.PathItem, op *openapi.Operation) { path.Head = op }},
	}
	for _, method := range methods {
		t.Run(method.name, func(t *testing.T) {
			op := &openapi.Operation{
				OperationID: "withBody",
				RequestBody: body,
				Responses: openapi.Responses{"204": {
					Description: "No Content",
				}},
			}
			path := &openapi.PathItem{}
			method.set(path, op)
			doc := &openapi.Document{
				OpenAPI: "3.1.0",
				Info:    openapi.Info{Title: "Bodies", Version: "1.0.0"},
				Paths:   openapi.Paths{"/with-body": path},
			}

			err := clientgen.Generate(doc, clientgen.Options{Language: "ts", Out: t.TempDir()})
			if err == nil {
				t.Fatal("clientgen.Generate() error = nil")
			}
			if want := "cannot send a request body with " + method.name; !strings.Contains(err.Error(), want) {
				t.Fatalf("clientgen.Generate() error = %v; want %q", err, want)
			}
		})
	}
}

func TestGenerateTypeScriptFilteredEmptyInput(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Locked", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"Locked": {
				Type: openapi.Type{openapi.TypeObject},
				Properties: map[string]*openapi.Schema{
					"id": {Type: openapi.Type{openapi.TypeString}, ReadOnly: true},
				},
				Required:             []string{"id"},
				AdditionalProperties: &openapi.Schema{Boolean: new(bool)},
			},
		}},
		Paths: openapi.Paths{"/locked": {Post: &openapi.Operation{
			OperationID: "createLocked",
			RequestBody: &openapi.RequestBody{
				Required: true,
				Content: map[string]*openapi.MediaType{
					"application/json": {Schema: &openapi.Schema{Ref: "#/components/schemas/Locked"}},
				},
			},
			Responses: openapi.Responses{"200": {
				Description: "OK",
				Content: map[string]*openapi.MediaType{
					"application/json": {Schema: &openapi.Schema{Ref: "#/components/schemas/Locked"}},
				},
			}},
		}}},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Language: "ts", Out: dir}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	models := readGenerated(t, dir, "models.gen.ts")
	for _, want := range []string{
		"export type LockedInput = Record<string, never>",
		"export interface LockedOutput",
		"id: string",
	} {
		if !bytes.Contains([]byte(models), []byte(want)) {
			t.Errorf("models.gen.ts does not contain %q:\n%s", want, models)
		}
	}
	compileTypeScript(t, dir)
}

func TestGenerateTypeScriptReservedGlobalNames(t *testing.T) {
	ref := func(name string) *openapi.Schema {
		return &openapi.Schema{Ref: "#/components/schemas/" + name}
	}
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Globals", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"Array":      {Type: openapi.Type{openapi.TypeObject}},
			"Record":     {Type: openapi.Type{openapi.TypeObject}},
			"Blob":       {Type: openapi.Type{openapi.TypeObject}},
			"Uint8Array": {Type: openapi.Type{openapi.TypeObject}},
			"Envelope": {
				Type: openapi.Type{openapi.TypeObject},
				Properties: map[string]*openapi.Schema{
					"array":  ref("Array"),
					"record": ref("Record"),
					"blob":   ref("Blob"),
					"bytes":  ref("Uint8Array"),
					"tags":   {Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
				},
			},
		}},
		Paths: openapi.Paths{"/envelope": {Get: &openapi.Operation{
			OperationID: "getEnvelope",
			Responses: openapi.Responses{"200": {
				Description: "OK",
				Content: map[string]*openapi.MediaType{
					"application/json": {Schema: ref("Envelope")},
				},
			}},
		}}},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Language: "ts", Out: dir}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	models := readGenerated(t, dir, "models.gen.ts")
	for _, want := range []string{
		"export type Array2 = Record<string, unknown>",
		"export type Record2 = Record<string, unknown>",
		"export type Blob2 = Record<string, unknown>",
		"export type Uint8Array2 = Record<string, unknown>",
		"array?: Array2",
		"record?: Record2",
		"blob?: Blob2",
		"bytes?: Uint8Array2",
		"tags?: Array<string>",
	} {
		if !bytes.Contains([]byte(models), []byte(want)) {
			t.Errorf("models.gen.ts does not contain %q:\n%s", want, models)
		}
	}
	compileTypeScript(t, dir)
}

func TestGenerateTypeScriptNestedFormBodies(t *testing.T) {
	metadata := &openapi.Schema{
		Type: openapi.Type{openapi.TypeObject},
		Properties: map[string]*openapi.Schema{
			"role": {Type: openapi.Type{openapi.TypeString}},
		},
	}
	doc := &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Form API", Version: "1.0.0"},
		Paths: openapi.Paths{
			"/form": &openapi.PathItem{Post: &openapi.Operation{
				OperationID: "submitForm",
				RequestBody: &openapi.RequestBody{Content: map[string]*openapi.MediaType{
					"application/x-www-form-urlencoded": {
						Schema: &openapi.Schema{
							Type: openapi.Type{openapi.TypeObject},
							Properties: map[string]*openapi.Schema{
								"metadata": metadata,
								"tags":     {Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
							},
						},
						Encoding: map[string]*openapi.Encoding{
							"tags": {Explode: new(false)},
						},
					},
				}},
				Responses: openapi.Responses{"204": &openapi.Response{Description: "none"}},
			}},
			"/upload": &openapi.PathItem{Post: &openapi.Operation{
				OperationID: "upload",
				RequestBody: &openapi.RequestBody{Content: map[string]*openapi.MediaType{
					"multipart/form-data": {
						Schema: &openapi.Schema{
							Type: openapi.Type{openapi.TypeObject},
							Properties: map[string]*openapi.Schema{
								"metadata": metadata,
								"file":     {Type: openapi.Type{openapi.TypeString}, Format: "binary"},
								"tags":     {Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}}},
							},
						},
						Encoding: map[string]*openapi.Encoding{
							"file": {ContentType: "application/pdf"},
							"tags": {Style: "pipeDelimited"},
						},
					},
				}},
				Responses: openapi.Responses{"204": &openapi.Response{Description: "none"}},
			}},
		},
	}

	dir := t.TempDir()
	if err := clientgen.Generate(doc, clientgen.Options{Language: "ts", Out: dir}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "client.gen.ts")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	for _, want := range []string{
		`formBody(body, {"tags": { separator: "," }})`,
		`multipartBody(body, [{ name: "file", contentType: "application/pdf" }], {"tags": { separator: "|" }})`,
	} {
		if !strings.Contains(source, want) {
			t.Errorf("generated client is missing %q:\n%s", want, source)
		}
	}
	compileTypeScript(t, dir)
}
