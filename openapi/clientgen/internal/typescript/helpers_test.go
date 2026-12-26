package typescript

import (
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	engine "go.zerohttp.dev/zerohttp/v2/openapi/clientgen/internal/engine"
)

func TestResolvedSchemaTypes(t *testing.T) {
	b := newTSBuilder(map[string]*openapi.Schema{
		"Name": {Type: openapi.Type{openapi.TypeString}},
		"MaybeAge": {AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeNull}},
			{Ref: "#/components/schemas/Age"},
		}},
		"Age":       {Type: openapi.Type{openapi.TypeInteger}},
		"Arrayed":   {Type: openapi.Type{openapi.TypeArray}},
		"Combined":  {AllOf: []*openapi.Schema{{Type: openapi.Type{openapi.TypeBoolean}}}},
		"NoType":    {},
		"WithProps": {Properties: map[string]*openapi.Schema{}},
	})

	tests := []struct {
		name    string
		schema  *openapi.Schema
		want    openapi.Type
		wantErr bool
	}{
		{"nil", nil, nil, false},
		{"ref", &openapi.Schema{Ref: "#/components/schemas/Name"}, openapi.Type{openapi.TypeString}, false},
		{"nullable ref", &openapi.Schema{AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeNull}},
			{Ref: "#/components/schemas/Age"},
		}}, openapi.Type{openapi.TypeInteger}, false},
		{"null first", &openapi.Schema{AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeNull}},
			{Type: openapi.Type{openapi.TypeBoolean}},
		}}, openapi.Type{openapi.TypeBoolean}, false},
		{"null second", &openapi.Schema{AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeBoolean}},
			{Type: openapi.Type{openapi.TypeNull}},
		}}, openapi.Type{openapi.TypeBoolean}, false},
		{"non nullable anyOf", &openapi.Schema{AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeString}},
			{Type: openapi.Type{openapi.TypeBoolean}},
		}}, nil, false},
		{"allOf", &openapi.Schema{AllOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeBoolean}},
		}}, openapi.Type{openapi.TypeBoolean}, false},
		{"ref component allOf", &openapi.Schema{Ref: "#/components/schemas/Combined"}, openapi.Type{openapi.TypeBoolean}, false},
		{"null stripped from type", &openapi.Schema{
			Type: openapi.Type{openapi.TypeString, openapi.TypeNull},
		}, openapi.Type{openapi.TypeString}, false},
		{"properties imply object", &openapi.Schema{Properties: map[string]*openapi.Schema{}}, openapi.Type{openapi.TypeObject}, false},
		{"items imply array", &openapi.Schema{Items: &openapi.Schema{}}, openapi.Type{openapi.TypeArray}, false},
		{"missing ref", &openapi.Schema{Ref: "#/components/schemas/Missing"}, nil, true},
		{"bad ref", &openapi.Schema{Ref: "not-a-ref"}, nil, true},
		{"too deep", &openapi.Schema{Ref: "#/components/schemas/Name"}, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			depth := 0
			if tt.name == "too deep" {
				depth = engine.MaxSchemaDepth + 1
			}
			got, err := b.resolvedSchemaTypes(tt.schema, "ptr", depth)
			if tt.wantErr {
				if err == nil {
					t.Fatal("resolvedSchemaTypes() error = nil")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Fatalf("resolvedSchemaTypes() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestIsArrayAndIntegerSchema(t *testing.T) {
	b := newTSBuilder(map[string]*openapi.Schema{
		"List": {Type: openapi.Type{openapi.TypeArray}},
		"Num":  {Type: openapi.Type{openapi.TypeInteger}},
	})
	if ok, err := b.isArraySchema(&openapi.Schema{Ref: "#/components/schemas/List"}, "ptr"); err != nil || !ok {
		t.Fatalf("isArraySchema() = %v, %v", ok, err)
	}
	if ok, _ := b.isIntegerSchema(&openapi.Schema{Ref: "#/components/schemas/Num"}, "ptr"); !ok {
		t.Fatal("isIntegerSchema() = false")
	}
	if ok, _ := b.isArraySchema(&openapi.Schema{Type: openapi.Type{openapi.TypeString}}, "ptr"); ok {
		t.Fatal("isArraySchema(string) = true")
	}
	if _, err := b.isArraySchema(&openapi.Schema{Ref: "#/components/schemas/Missing"}, "ptr"); err == nil {
		t.Fatal("isArraySchema(missing ref) error = nil")
	}
	if _, err := b.isIntegerSchema(&openapi.Schema{Ref: "#/components/schemas/Missing"}, "ptr"); err == nil {
		t.Fatal("isIntegerSchema(missing ref) error = nil")
	}
}

func TestHeaderType(t *testing.T) {
	b := newTSBuilder(map[string]*openapi.Schema{
		"Date": {Type: openapi.Type{openapi.TypeString}, Format: "date-time"},
		"Bool": {Type: openapi.Type{openapi.TypeBoolean}},
		"Num":  {Type: openapi.Type{openapi.TypeNumber}},
		"Int": {AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeNull}},
			{Ref: "#/components/schemas/IntBase"},
		}},
		"IntBase": {Type: openapi.Type{openapi.TypeInteger}},
	})
	tests := []struct {
		name    string
		schema  *openapi.Schema
		typ     string
		parse   string
		wantErr bool
	}{
		{"nil", nil, "string", "string", false},
		{"string", &openapi.Schema{Type: openapi.Type{openapi.TypeString}}, "string", "string", false},
		{"date", &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "date-time"}, "Date", "date", false},
		{"boolean", &openapi.Schema{Type: openapi.Type{openapi.TypeBoolean}}, "boolean", "boolean", false},
		{"number", &openapi.Schema{Type: openapi.Type{openapi.TypeNumber}}, "number", "number", false},
		{"integer", &openapi.Schema{Type: openapi.Type{openapi.TypeInteger}}, "number", "integer", false},
		{"null only", &openapi.Schema{Type: openapi.Type{openapi.TypeNull}}, "string", "string", false},
		{"ref nullable", &openapi.Schema{Ref: "#/components/schemas/Int"}, "number", "integer", false},
		{"anyOf null first", &openapi.Schema{AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeNull}},
			{Type: openapi.Type{openapi.TypeBoolean}},
		}}, "boolean", "boolean", false},
		{"anyOf null second", &openapi.Schema{AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeBoolean}},
			{Type: openapi.Type{openapi.TypeNull}},
		}}, "boolean", "boolean", false},
		{"union anyOf", &openapi.Schema{AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeString}},
			{Type: openapi.Type{openapi.TypeBoolean}},
		}}, "", "", true},
		{"oneOf", &openapi.Schema{OneOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeString}},
		}}, "", "", true},
		{"multi type", &openapi.Schema{Type: openapi.Type{openapi.TypeString, openapi.TypeBoolean}}, "", "", true},
		{"false", boolSchema(false), "", "", true},
		{"missing ref", &openapi.Schema{Ref: "#/components/schemas/Missing"}, "", "", true},
		{"bad ref", &openapi.Schema{Ref: "bad"}, "", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			typ, parse, err := b.headerType(tt.schema, "ptr")
			if tt.wantErr {
				if err == nil {
					t.Fatal("headerType() error = nil")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if typ != tt.typ || parse != tt.parse {
				t.Fatalf("headerType() = %q, %q; want %q, %q", typ, parse, tt.typ, tt.parse)
			}
		})
	}
	if _, _, err := b.headerTypeDepth(&openapi.Schema{}, "ptr", engine.MaxSchemaDepth+1); err == nil {
		t.Fatal("headerTypeDepth(too deep) error = nil")
	}
}

func TestResolveFormRoot(t *testing.T) {
	b := newTSBuilder(map[string]*openapi.Schema{
		"File":   {Type: openapi.Type{openapi.TypeString}, Format: "binary"},
		"Maybe":  {AnyOf: []*openapi.Schema{{Type: openapi.Type{openapi.TypeNull}}, {Ref: "#/components/schemas/File"}}},
		"Maybe0": {AnyOf: []*openapi.Schema{{Ref: "#/components/schemas/File"}, {Type: openapi.Type{openapi.TypeNull}}}},
	})
	target := &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "binary"}
	got, err := b.resolveFormRoot(&openapi.Schema{Ref: "#/components/schemas/File"}, "ptr", 0)
	if err != nil || got != b.components["File"] {
		t.Fatalf("resolveFormRoot(ref) = %+v, %v", got, err)
	}
	if got, err := b.resolveFormRoot(&openapi.Schema{AnyOf: []*openapi.Schema{
		{Type: openapi.Type{openapi.TypeNull}}, target,
	}}, "ptr", 0); err != nil || got != target {
		t.Fatalf("resolveFormRoot(null first) = %+v, %v", got, err)
	}
	if got, err := b.resolveFormRoot(&openapi.Schema{AnyOf: []*openapi.Schema{
		target, {Type: openapi.Type{openapi.TypeNull}},
	}}, "ptr", 0); err != nil || got != target {
		t.Fatalf("resolveFormRoot(null second) = %+v, %v", got, err)
	}
	if _, err := b.resolveFormRoot(nil, "ptr", 0); err == nil {
		t.Fatal("resolveFormRoot(nil) error = nil")
	}
	if _, err := b.resolveFormRoot(&openapi.Schema{}, "ptr", engine.MaxSchemaDepth+1); err == nil {
		t.Fatal("resolveFormRoot(too deep) error = nil")
	}
	if _, err := b.resolveFormRoot(&openapi.Schema{Ref: "#/components/schemas/Missing"}, "ptr", 0); err == nil {
		t.Fatal("resolveFormRoot(missing ref) error = nil")
	}
	if _, err := b.resolveFormRoot(&openapi.Schema{Ref: "bad"}, "ptr", 0); err == nil {
		t.Fatal("resolveFormRoot(bad ref) error = nil")
	}
	merged, err := b.resolveFormRoot(&openapi.Schema{AllOf: []*openapi.Schema{
		{Type: openapi.Type{openapi.TypeString}},
	}}, "ptr", 0)
	if err != nil || len(merged.Type) != 1 || merged.Type[0] != openapi.TypeString {
		t.Fatalf("resolveFormRoot(allOf) = %+v, %v", merged, err)
	}
}

func TestMultipartFiles(t *testing.T) {
	b := newTSBuilder(map[string]*openapi.Schema{
		"Upload": {
			Type: openapi.Type{openapi.TypeObject},
			Properties: map[string]*openapi.Schema{
				"avatar": {Type: openapi.Type{openapi.TypeString}, Format: "binary"},
				"blob":   {Type: openapi.Type{openapi.TypeString}, Format: "binary"},
				"digest": {Type: openapi.Type{openapi.TypeString}, Format: "byte"},
				"files":  {Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "binary"}},
				"name":   {Type: openapi.Type{openapi.TypeString}},
				"nested": {Ref: "#/components/schemas/UploadFile"},
			},
		},
		"UploadFile": {Type: openapi.Type{openapi.TypeString}, Format: "binary"},
		"Empty":      {Type: openapi.Type{openapi.TypeObject}},
	})

	files, err := b.multipartFiles(&openapi.Schema{Ref: "#/components/schemas/Upload"}, "ptr")
	if err != nil {
		t.Fatal(err)
	}
	want := []tsMultipartFile{
		{Name: "avatar"},
		{Name: "blob"},
		{Name: "files"},
		{Name: "nested"},
	}
	if len(files) != len(want) {
		t.Fatalf("multipartFiles() = %+v, want %+v", files, want)
	}
	for i := range want {
		if files[i] != want[i] {
			t.Fatalf("multipartFiles()[%d] = %+v, want %+v", i, files[i], want[i])
		}
	}

	if _, err := b.multipartFiles(nil, "ptr"); err == nil {
		t.Fatal("multipartFiles(nil) error = nil")
	}
	if files, err := b.multipartFiles(&openapi.Schema{Ref: "#/components/schemas/Empty"}, "ptr"); err != nil || files != nil {
		t.Fatalf("multipartFiles(empty) = %+v, %v", files, err)
	}
	if _, err := b.multipartFiles(&openapi.Schema{Ref: "#/components/schemas/Missing"}, "ptr"); err == nil {
		t.Fatal("multipartFiles(missing) error = nil")
	}
}

func TestBinaryFormMember(t *testing.T) {
	b := newTSBuilder(nil)
	tests := []struct {
		name   string
		schema *openapi.Schema
		file   bool
	}{
		{"nil", nil, false},
		{"byte", &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "byte"}, false},
		{"binary", &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "binary"}, true},
		{"nullable binary", &openapi.Schema{
			Type: openapi.Type{openapi.TypeString, openapi.TypeNull}, Format: "binary",
		}, true},
		{"unresolved anyOf", &openapi.Schema{AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeString}, Format: "binary"},
			{Type: openapi.Type{openapi.TypeNull}},
		}}, false},
		{"plain string", &openapi.Schema{Type: openapi.Type{openapi.TypeString}}, false},
		{"union", &openapi.Schema{Type: openapi.Type{openapi.TypeString, openapi.TypeBoolean}}, false},
		{"array binary", &openapi.Schema{Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{
			Type: openapi.Type{openapi.TypeString}, Format: "binary",
		}}, true},
		{"array no items", &openapi.Schema{Type: openapi.Type{openapi.TypeArray}}, false},
		{"object", &openapi.Schema{Type: openapi.Type{openapi.TypeObject}}, false},
		{"number", &openapi.Schema{Type: openapi.Type{openapi.TypeNumber}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file, err := b.binaryFormMember(tt.schema)
			if err != nil {
				t.Fatal(err)
			}
			if file != tt.file {
				t.Fatalf("binaryFormMember() = %v, want %v", file, tt.file)
			}
		})
	}
	if _, err := b.binaryFormMember(&openapi.Schema{Type: openapi.Type{openapi.TypeArray}, Items: &openapi.Schema{
		Ref: "#/components/schemas/Missing",
	}}); err == nil {
		t.Fatal("binaryFormMember(array missing ref) error = nil")
	}
}

func TestEventSchemaAndDecoder(t *testing.T) {
	b := newTSBuilder(map[string]*openapi.Schema{
		"Text":   {Type: openapi.Type{openapi.TypeString}, Enum: []any{"ready"}},
		"Plain":  {Type: openapi.Type{openapi.TypeString}},
		"Object": {Type: openapi.Type{openapi.TypeObject}},
		"Maybe":  {AnyOf: []*openapi.Schema{{Type: openapi.Type{openapi.TypeNull}}, {Ref: "#/components/schemas/Plain"}}},
	})
	if got, nullable, err := b.eventSchema(nil, "ptr", 0); err != nil || got != nil || nullable {
		t.Fatalf("eventSchema(nil) = %+v, %v, %v", got, nullable, err)
	}
	if got, _, err := b.eventSchema(&openapi.Schema{}, "ptr", engine.MaxSchemaDepth+1); err != nil || got == nil {
		t.Fatalf("eventSchema(too deep) = %+v, %v", got, err)
	}
	if got, nullable, err := b.eventSchema(&openapi.Schema{Ref: "#/components/schemas/Plain"}, "ptr", 0); err != nil || got != b.components["Plain"] || nullable {
		t.Fatalf("eventSchema(ref) = %+v, %v, %v", got, nullable, err)
	}
	if _, _, err := b.eventSchema(&openapi.Schema{Ref: "#/components/schemas/Missing"}, "ptr", 0); err == nil {
		t.Fatal("eventSchema(missing ref) error = nil")
	}
	if _, _, err := b.eventSchema(&openapi.Schema{Ref: "bad"}, "ptr", 0); err == nil {
		t.Fatal("eventSchema(bad ref) error = nil")
	}
	if _, _, err := b.eventSchema(&openapi.Schema{AllOf: []*openapi.Schema{
		{Type: openapi.Type{openapi.TypeString}},
		{Type: openapi.Type{openapi.TypeBoolean}},
	}}, "ptr", 0); err == nil {
		t.Fatal("eventSchema(conflicting allOf) error = nil")
	}
	if _, _, err := b.eventSchema(&openapi.Schema{
		AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeNull}},
			{Type: openapi.Type{openapi.TypeString}, Enum: []any{"a"}},
		},
		Enum: []any{"b"},
	}, "ptr", 0); err == nil {
		t.Fatal("eventSchema(conflicting enums) error = nil")
	}
	if got, nullable, err := b.eventSchema(&openapi.Schema{AnyOf: []*openapi.Schema{
		{Type: openapi.Type{openapi.TypeNull}}, {Ref: "#/components/schemas/Plain"},
	}}, "ptr", 0); err != nil || got != b.components["Plain"] || !nullable {
		t.Fatalf("eventSchema(nullable anyOf) = %+v, %v, %v", got, nullable, err)
	}
	if got, nullable, err := b.eventSchema(&openapi.Schema{
		Type: openapi.Type{openapi.TypeString, openapi.TypeNull},
	}, "ptr", 0); err != nil || got == nil || len(got.Type) != 1 || got.Type[0] != openapi.TypeString || !nullable {
		t.Fatalf("eventSchema(nullable type) = %+v, %v, %v", got, nullable, err)
	}
	if got, nullable, err := b.eventSchema(&openapi.Schema{OneOf: []*openapi.Schema{
		{Type: openapi.Type{openapi.TypeString}},
	}}, "ptr", 0); err != nil || len(got.OneOf) != 1 || nullable {
		t.Fatalf("eventSchema(oneOf) = %+v, %v, %v", got, nullable, err)
	}

	tests := []struct {
		name         string
		schema       *openapi.Schema
		eventType    string
		decodeImport string
		decodeExpr   string
		wantErr      bool
	}{
		{"json object", &openapi.Schema{Type: openapi.Type{openapi.TypeObject}}, "Event", "sseJson", "sseJson<Event>", false},
		{"string", &openapi.Schema{Type: openapi.Type{openapi.TypeString}}, "Event", "sseString", "sseString", false},
		{"string enum", &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Enum: []any{"a"}}, "Event", "sseString", "(data: Uint8Array) => sseString(data) as Event", false},
		{"ref enum", &openapi.Schema{Ref: "#/components/schemas/Text"}, "Event", "sseString", "(data: Uint8Array) => sseString(data) as Event", false},
		{"nullable string", &openapi.Schema{AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeNull}},
			{Type: openapi.Type{openapi.TypeString}},
		}}, "Event", "sseString", "sseString", false},
		{
			"byte string", &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "byte"},
			"Uint8Array", "sseBytes", "(data: Uint8Array) => sseBytes(data) as Uint8Array", false,
		},
		{
			"binary string", &openapi.Schema{Type: openapi.Type{openapi.TypeString}, Format: "binary"},
			"Uint8Array", "sseBytes", "(data: Uint8Array) => sseBytes(data) as Uint8Array", false,
		},
		{"nullable bytes", &openapi.Schema{AnyOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeNull}},
			{Type: openapi.Type{openapi.TypeString}, Format: "byte"},
		}}, "Uint8Array | null", "sseBytes", "(data: Uint8Array) => sseBytes(data) as Uint8Array | null", false},
		{"oneOf", &openapi.Schema{OneOf: []*openapi.Schema{
			{Type: openapi.Type{openapi.TypeString}},
		}}, "Event", "sseJson", "sseJson<Event>", false},
		{"missing ref", &openapi.Schema{Ref: "#/components/schemas/Missing"}, "", "", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			eventType, decodeImport, decodeExpr, err := b.sseDecoder(tt.schema, "ptr", "Event")
			if tt.wantErr {
				if err == nil {
					t.Fatal("sseDecoder() error = nil")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if eventType != tt.eventType ||
				decodeImport != tt.decodeImport ||
				decodeExpr != tt.decodeExpr {
				t.Fatalf("sseDecoder() = %q, %q, %q; want %q, %q, %q",
					eventType, decodeImport, decodeExpr,
					tt.eventType, tt.decodeImport, tt.decodeExpr)
			}
		})
	}
}

func TestTSJoinSeparator(t *testing.T) {
	tests := []struct {
		param *engine.Parameter
		want  string
	}{
		{&engine.Parameter{Kind: engine.ParameterScalar}, ""},
		{&engine.Parameter{Kind: engine.ParameterArray, In: "header"}, ","},
		{&engine.Parameter{Kind: engine.ParameterArray, In: "query", Style: "spaceDelimited"}, " "},
		{&engine.Parameter{Kind: engine.ParameterArray, In: "query", Style: "pipeDelimited"}, "|"},
		{&engine.Parameter{Kind: engine.ParameterArray, In: "query", Style: "form"}, ","},
		{&engine.Parameter{Kind: engine.ParameterArray, In: "query", Style: "form", Explode: true}, ""},
		{&engine.Parameter{Kind: engine.ParameterArray, In: "query"}, ""},
	}
	for _, tt := range tests {
		if got := tsJoinSeparator(tt.param); got != tt.want {
			t.Fatalf("tsJoinSeparator(%+v) = %q, want %q", tt.param, got, tt.want)
		}
	}
}

func TestTSIdentifiers(t *testing.T) {
	if got := tsIdentifier("user_id"); got != "userID" {
		t.Fatalf("tsIdentifier() = %q", got)
	}
	if got := tsIdentifier("class"); got != "classValue" {
		t.Fatalf("tsIdentifier(reserved) = %q", got)
	}
	if got := tsPropertyName("ok"); got != "ok" {
		t.Fatalf("tsPropertyName(ok) = %q", got)
	}
	if got := tsPropertyName("bad-name"); got != `"bad-name"` {
		t.Fatalf("tsPropertyName(bad) = %q", got)
	}
	tests := map[string]bool{
		"":       false,
		"a":      true,
		"_a":     true,
		"$a":     true,
		"a1":     true,
		"1a":     false,
		"a-b":    false,
		"a b":    false,
		"naïve":  false,
		"va_1$x": true,
	}
	for input, want := range tests {
		if got := isTSIdentifier(input); got != want {
			t.Fatalf("isTSIdentifier(%q) = %v, want %v", input, got, want)
		}
	}
	if got := tsQuote("a\nb"); got != `"a\nb"` {
		t.Fatalf("tsQuote() = %q", got)
	}
}

func TestRenderTSResultSwitch(t *testing.T) {
	var out strings.Builder
	renderTSResultSwitch(&out, &tsResultDecl{
		Statuses: []tsResultStatus{
			{Code: "200", Field: "OK", Kind: engine.ResponseJSON, Type: "Model"},
			{Code: "204", Field: "Empty", Kind: engine.ResponseText},
			{Code: "2XX", Field: "Other", Kind: engine.ResponseJSON, Type: "Other"},
		},
	})
	rendered := out.String()
	for _, want := range []string{
		"case 200:",
		"result.OK = decodeJson<Model>(status, body)",
		"case 204:",
		"result.Empty = decodeText(body)",
		"default:",
		"if (status >= 200 && status < 300) {",
		"result.Other = decodeJson<Other>(status, body)",
		"throw new DecodeError(",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("renderTSResultSwitch() missing %q:\n%s", want, rendered)
		}
	}

	out.Reset()
	renderTSResultSwitch(&out, &tsResultDecl{
		Statuses: []tsResultStatus{
			{Code: "200", Field: "OK", Kind: engine.ResponseJSON, Type: "Model"},
		},
	})
	if rendered := out.String(); !strings.Contains(rendered, "default:") ||
		!strings.Contains(rendered, "status === 200") && strings.Contains(rendered, "status >= 200") {
		t.Fatalf("renderTSResultSwitch(no wildcard) = %s", rendered)
	}
	// A wildcard-only result has no concrete cases and must still emit default.
	out.Reset()
	renderTSResultSwitch(&out, &tsResultDecl{
		Statuses: []tsResultStatus{
			{Code: "2XX", Field: "OK", Kind: engine.ResponseJSON, Type: "Model"},
		},
	})
	if rendered := out.String(); !strings.Contains(rendered, "default:") {
		t.Fatalf("renderTSResultSwitch(wildcard only) = %s", rendered)
	}
}

func TestRenderTSFailureBranches(t *testing.T) {
	var out strings.Builder
	renderTSFailureBranches(&out, &tsFailureDecl{
		Statuses: []tsFailureStatus{
			{Code: "400", Field: "Bad", Kind: engine.ResponseJSON, Type: "BadError"},
			{Code: "404", Field: "Missing", Kind: engine.ResponseJSON},
			{Code: "500", Field: "Server", Kind: engine.ResponseText},
			{Code: "default", Field: "Fallback", Kind: engine.ResponseJSON, Type: "FallbackError"},
		},
	})
	rendered := out.String()
	for _, want := range []string{
		"if (status === 400) {",
		"error.Bad = decodeJson<BadError>(status, body)",
		"} else if (status === 404) {",
		"} else if (status === 500) {",
		"error.Server = decodeText(body)",
		"} else {",
		"error.Fallback = decodeJson<FallbackError>(status, body)",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("renderTSFailureBranches() missing %q:\n%s", want, rendered)
		}
	}
	if strings.Contains(rendered, "error.Missing") {
		t.Fatalf("renderTSFailureBranches() decoded untyped JSON:\n%s", rendered)
	}

	out.Reset()
	renderTSFailureBranches(&out, &tsFailureDecl{
		Statuses: []tsFailureStatus{
			{Code: "default", Field: "Fallback", Kind: engine.ResponseJSON, Type: "FallbackError"},
		},
	})
	if rendered := out.String(); strings.Contains(rendered, "status ===") || !strings.Contains(rendered, "error.Fallback") {
		t.Fatalf("renderTSFailureBranches(fallback only) = %s", rendered)
	}

	out.Reset()
	renderTSFailureBranches(&out, &tsFailureDecl{})
	if out.String() != "" {
		t.Fatalf("renderTSFailureBranches(empty) = %q", out.String())
	}
}
