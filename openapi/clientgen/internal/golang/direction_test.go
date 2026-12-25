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

func directionDocument() *openapi.Document {
	account := &openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"id", "password", "name"},
		Properties: map[string]*openapi.Schema{
			"id":         {Type: openapi.Type{openapi.TypeString}, ReadOnly: true},
			"password":   {Type: openapi.Type{openapi.TypeString}, WriteOnly: true},
			"name":       {Type: openapi.Type{openapi.TypeString}},
			"identifier": {Ref: "#/components/schemas/Identifier"},
			"credential": {AllOf: []*openapi.Schema{{Ref: "#/components/schemas/Credential"}}},
		},
	}
	identifier := &openapi.Schema{Type: openapi.Type{openapi.TypeString}, ReadOnly: true}
	credential := &openapi.Schema{Type: openapi.Type{openapi.TypeString}, WriteOnly: true}
	team := &openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"members"},
		Properties: map[string]*openapi.Schema{
			"members": {
				Type:  openapi.Type{openapi.TypeArray},
				Items: &openapi.Schema{Ref: "#/components/schemas/Account"},
			},
		},
	}
	note := &openapi.Schema{
		Type:     openapi.Type{openapi.TypeObject},
		Required: []string{"text"},
		Properties: map[string]*openapi.Schema{
			"text": {Type: openapi.Type{openapi.TypeString}},
		},
	}
	secret := &openapi.Schema{
		Type: openapi.Type{openapi.TypeObject},
		Properties: map[string]*openapi.Schema{
			"token": {Type: openapi.Type{openapi.TypeString}, WriteOnly: true},
		},
	}
	return &openapi.Document{
		OpenAPI: "3.1.0",
		Info:    openapi.Info{Title: "Direction API", Version: "1.0.0"},
		Components: openapi.Components{Schemas: map[string]*openapi.Schema{
			"Account":    account,
			"Identifier": identifier,
			"Credential": credential,
			"Team":       team,
			"Note":       note,
			"Secret":     secret,
		}},
		Paths: openapi.Paths{
			"/accounts": &openapi.PathItem{Post: &openapi.Operation{
				OperationID: "createAccount",
				RequestBody: &openapi.RequestBody{
					Required: true,
					Content: map[string]*openapi.MediaType{
						"application/json": {Schema: &openapi.Schema{Ref: "#/components/schemas/Account"}},
					},
				},
				Responses: openapi.Responses{"204": {Description: "No Content"}},
			}},
			"/accounts/{id}": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getAccount",
				Parameters: []*openapi.Parameter{{
					Name: "id", In: "path", Required: true,
					Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
				}},
				Responses: openapi.Responses{
					"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/Account"}),
				},
			}},
			"/teams": &openapi.PathItem{Post: &openapi.Operation{
				OperationID: "createTeam",
				RequestBody: &openapi.RequestBody{
					Required: true,
					Content: map[string]*openapi.MediaType{
						"application/json": {Schema: &openapi.Schema{Ref: "#/components/schemas/Team"}},
					},
				},
				Responses: openapi.Responses{"204": {Description: "No Content"}},
			}},
			"/teams/{id}": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getTeam",
				Parameters: []*openapi.Parameter{{
					Name: "id", In: "path", Required: true,
					Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
				}},
				Responses: openapi.Responses{
					"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/Team"}),
				},
			}},
			"/notes": &openapi.PathItem{Post: &openapi.Operation{
				OperationID: "createNote",
				RequestBody: &openapi.RequestBody{
					Required: true,
					Content: map[string]*openapi.MediaType{
						"application/json": {Schema: &openapi.Schema{Ref: "#/components/schemas/Note"}},
					},
				},
				Responses: openapi.Responses{"204": {Description: "No Content"}},
			}},
			"/notes/{id}": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getNote",
				Parameters: []*openapi.Parameter{{
					Name: "id", In: "path", Required: true,
					Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
				}},
				Responses: openapi.Responses{
					"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/Note"}),
				},
			}},
			"/secrets/{id}": &openapi.PathItem{Get: &openapi.Operation{
				OperationID: "getSecret",
				Parameters: []*openapi.Parameter{{
					Name: "id", In: "path", Required: true,
					Schema: &openapi.Schema{Type: openapi.Type{openapi.TypeString}},
				}},
				Responses: openapi.Responses{
					"200": clienttest.JSONResponse(&openapi.Schema{Ref: "#/components/schemas/Secret"}),
				},
			}},
		},
	}
}

func TestGenerateDirectionalModels(t *testing.T) {
	dir := t.TempDir()
	if err := clientgen.Generate(directionDocument(), clientgen.Options{
		Out:     dir,
		Package: "directionapi",
		Module:  "example.com/sdk/directionapi",
	}); err != nil {
		t.Fatalf("clientgen.Generate() error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "models.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	models := string(data)
	normalized := strings.Join(strings.Fields(models), " ")
	for _, want := range []string{
		"type AccountInput struct",
		"type AccountOutput struct",
		"Password string",
		"Name string",
		"type TeamInput struct",
		"Members []AccountInput",
		"type TeamOutput struct",
		"Members []AccountOutput",
		"type Note struct",
		"type Secret struct",
	} {
		if !strings.Contains(normalized, want) {
			t.Errorf("models are missing %q:\n%s", want, models)
		}
	}
	if strings.Contains(normalized, "type Account struct") {
		t.Errorf("models contain a non-directional Account:\n%s", models)
	}
	accountInput := generatedStruct(t, models, "AccountInput")
	if strings.Contains(accountInput, "ID") || !strings.Contains(accountInput, "Password") {
		t.Errorf("AccountInput fields are wrong:\n%s", accountInput)
	}
	if strings.Contains(accountInput, "Identifier") || !strings.Contains(accountInput, "Credential") {
		t.Errorf("AccountInput reference directions are wrong:\n%s", accountInput)
	}
	accountOutput := generatedStruct(t, models, "AccountOutput")
	if !strings.Contains(accountOutput, "ID") || strings.Contains(accountOutput, "Password") {
		t.Errorf("AccountOutput fields are wrong:\n%s", accountOutput)
	}
	if !strings.Contains(accountOutput, "Identifier") || strings.Contains(accountOutput, "Credential") {
		t.Errorf("AccountOutput reference directions are wrong:\n%s", accountOutput)
	}
	secret := generatedStruct(t, models, "Secret")
	if strings.Contains(secret, "Token") {
		t.Errorf("Secret contains writeOnly token:\n%s", secret)
	}
	if strings.Contains(normalized, "type NoteInput") || strings.Contains(normalized, "type NoteOutput") {
		t.Errorf("Note should not have directional variants:\n%s", models)
	}

	clientData, err := os.ReadFile(filepath.Join(dir, "client.gen.go")) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatal(err)
	}
	client := string(clientData)
	normalizedClient := strings.Join(strings.Fields(client), " ")
	for _, want := range []string{
		"CreateAccount(ctx context.Context, body *AccountInput) error",
		"GetAccount(ctx context.Context, id string) (*AccountOutput, error)",
		"CreateTeam(ctx context.Context, body *TeamInput) error",
		"GetTeam(ctx context.Context, id string) (*TeamOutput, error)",
		"GetNote(ctx context.Context, id string) (*Note, error)",
		"GetSecret(ctx context.Context, id string) (*Secret, error)",
	} {
		if !strings.Contains(normalizedClient, want) {
			t.Errorf("client is missing %q:\n%s", want, client)
		}
	}

	const source = `package directionapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	zhclient "go.zerohttp.dev/client/v2"
)

func TestDirectionalModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/accounts":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if _, ok := body["id"]; ok {
				t.Errorf("input contains readOnly id: %v", body)
			}
			if body["password"] != "secret" || body["name"] != "Ada" {
				t.Errorf("input = %v", body)
			}
			w.WriteHeader(http.StatusNoContent)
		case "/accounts/1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(` + "`" + `{"id":"1","name":"Ada"}` + "`" + `))
		case "/teams":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			members, _ := body["members"].([]any)
			member, _ := members[0].(map[string]any)
			if _, ok := member["id"]; ok {
				t.Errorf("team input member contains id: %v", member)
			}
			w.WriteHeader(http.StatusNoContent)
		case "/teams/1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(` + "`" + `{"members":[{"id":"1","name":"Ada"}]}` + "`" + `))
		case "/notes/1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(` + "`" + `{"text":"hello"}` + "`" + `))
		case "/secrets/1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(` + "`" + `{}` + "`" + `))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c, err := NewClient(zhclient.WithBaseURL(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := c.CreateAccount(ctx, &AccountInput{Password: "secret", Name: "Ada"}); err != nil {
		t.Fatalf("CreateAccount() error = %v", err)
	}
	account, err := c.GetAccount(ctx, "1")
	if err != nil || account.ID != "1" || account.Name != "Ada" {
		t.Fatalf("GetAccount() = %+v, %v", account, err)
	}
	if err := c.CreateTeam(ctx, &TeamInput{Members: []AccountInput{{Password: "secret", Name: "Ada"}}}); err != nil {
		t.Fatalf("CreateTeam() error = %v", err)
	}
	team, err := c.GetTeam(ctx, "1")
	if err != nil || len(team.Members) != 1 || team.Members[0].ID != "1" {
		t.Fatalf("GetTeam() = %+v, %v", team, err)
	}
	note, err := c.GetNote(ctx, "1")
	if err != nil || note.Text != "hello" {
		t.Fatalf("GetNote() = %+v, %v", note, err)
	}
	if _, err := c.GetSecret(ctx, "1"); err != nil {
		t.Fatalf("GetSecret() error = %v", err)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "direction_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}

	clienttest.CompileGenerated(t, dir)
	clienttest.TestGenerated(t, dir)
}

func TestGenerateDirectionalNameCollision(t *testing.T) {
	doc := directionDocument()
	doc.Components.Schemas["AccountInput"] = &openapi.Schema{
		Type: openapi.Type{openapi.TypeObject},
		Properties: map[string]*openapi.Schema{
			"value": {Type: openapi.Type{openapi.TypeString}},
		},
	}
	err := clientgen.Generate(doc, clientgen.Options{
		Out:     t.TempDir(),
		Package: "directionapi",
		Module:  "example.com/sdk/directionapi",
	})
	if err == nil || !strings.Contains(err.Error(), "already used") {
		t.Fatalf("clientgen.Generate() = %v, want a variant name collision", err)
	}
}

func generatedStruct(t *testing.T, source, name string) string {
	t.Helper()
	start := strings.Index(source, "type "+name+" struct {")
	if start < 0 {
		t.Fatalf("type %s is missing", name)
	}
	rest := source[start:]
	before, _, ok := strings.Cut(rest, "\n}")
	if !ok {
		t.Fatalf("type %s has no closing brace", name)
	}
	return before
}
