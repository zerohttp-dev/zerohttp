package openapi

import (
	"encoding/json"
	"testing"
)

func TestResponseReferenceJSON(t *testing.T) {
	ref := &Response{Ref: "#/components/responses/Ok"}
	data, err := json.Marshal(ref)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	if got, want := string(data), `{"$ref":"#/components/responses/Ok"}`; got != want {
		t.Fatalf("Marshal() = %s, want %s", got, want)
	}

	var decoded Response
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if decoded.Ref != ref.Ref || decoded.Description != "" {
		t.Fatalf("Unmarshal() = %+v", decoded)
	}
}
