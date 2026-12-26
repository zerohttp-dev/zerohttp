package client

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

type objectPayload struct {
	Role   string           `json:"role"`
	Active *bool            `json:"active,omitempty"`
	Note   Optional[string] `json:"note"`
	Skip   string           `json:"-"`
}

func TestObjectFields(t *testing.T) {
	active := true
	fields, err := ObjectFields(objectPayload{
		Role:   "admin",
		Active: &active,
		Note:   Some("hello"),
		Skip:   "hidden",
	})
	if err != nil {
		t.Fatalf("ObjectFields() error = %v", err)
	}
	if len(fields) != 3 {
		t.Fatalf("fields = %+v", fields)
	}
	if fields[0].Name != "role" || fields[0].Value != "admin" {
		t.Fatalf("role = %+v", fields[0])
	}
	if fields[1].Name != "active" || fields[1].Value != true {
		t.Fatalf("active = %+v", fields[1])
	}
	if fields[2].Name != "note" || fields[2].Value != "hello" {
		t.Fatalf("note = %+v", fields[2])
	}

	fields, err = ObjectFields(objectPayload{Role: "admin", Note: Null[string]()})
	if err != nil {
		t.Fatalf("ObjectFields() error = %v", err)
	}
	if len(fields) != 1 {
		t.Fatalf("fields = %+v, want the role only", fields)
	}
}

func TestObjectFieldsOmitsTypedNilOptional(t *testing.T) {
	type payload struct {
		Note *Optional[string] `json:"note"`
	}
	fields, err := ObjectFields(payload{})
	if err != nil {
		t.Fatalf("ObjectFields() error = %v", err)
	}
	if len(fields) != 0 {
		t.Fatalf("fields = %+v", fields)
	}
}

func TestObjectFieldsErrors(t *testing.T) {
	type nested struct {
		Value []string `json:"value"`
	}
	if _, err := ObjectFields(nested{}); err == nil {
		t.Fatal("ObjectFields() accepted a slice member")
	}
	if _, err := ObjectFields("scalar"); err == nil {
		t.Fatal("ObjectFields() accepted a scalar")
	}
	if _, err := ObjectFields(map[int]string{1: "a"}); err == nil {
		t.Fatal("ObjectFields() accepted non-string map keys")
	}
}

func TestObjectByteMembers(t *testing.T) {
	type octet uint8
	type paramBytes []byte
	type payload struct {
		Digest paramBytes `json:"digest"`
		Array  [3]byte    `json:"array"`
		Named  [4]octet   `json:"named"`
	}
	value := payload{
		Digest: paramBytes("hello"),
		Array:  [3]byte{1, 2, 3},
		Named:  [4]octet{1, 2, 3, 4},
	}
	values, err := ObjectValues(value)
	if err != nil {
		t.Fatal(err)
	}
	if got := values.Get("digest"); got != "aGVsbG8=" {
		t.Fatalf("ObjectValues() digest = %q", got)
	}
	if got := values.Get("array"); got != "AQID" {
		t.Fatalf("ObjectValues() array = %q", got)
	}
	if got := values.Get("named"); got != "AQIDBA==" {
		t.Fatalf("ObjectValues() named array = %q", got)
	}
	deep, err := DeepObject("filter", value)
	if err != nil {
		t.Fatal(err)
	}
	if got := deep.Get("filter[digest]"); got != "aGVsbG8=" {
		t.Fatalf("DeepObject() digest = %q", got)
	}
}

func TestObjectSerialization(t *testing.T) {
	payload := objectPayload{Role: "admin", Note: Some("hello")}
	got, err := JoinObject(payload, true, ",")
	if err != nil || got != "role=admin,note=hello" {
		t.Fatalf("JoinObject(explode) = %q, %v", got, err)
	}
	got, err = JoinObject(payload, false, "|")
	if err != nil || got != "role|admin|note|hello" {
		t.Fatalf("JoinObject() = %q, %v", got, err)
	}

	values, err := DeepObject("filter", payload)
	if err != nil {
		t.Fatal(err)
	}
	if values.Get("filter[role]") != "admin" || values.Get("filter[note]") != "hello" {
		t.Fatalf("DeepObject() = %v", values)
	}
}

func TestJoinValuesSep(t *testing.T) {
	if got := JoinValuesSep([]int{1, 2, 3}, "|"); got != "1|2|3" {
		t.Fatalf("JoinValuesSep() = %q", got)
	}
	if got := JoinValuesSep([]string(nil), ","); got != "" {
		t.Fatalf("JoinValuesSep(nil) = %q", got)
	}
}

func TestQueryValueReserved(t *testing.T) {
	if got := QueryValueReserved("a/b:c?d=e"); got != "a/b:c?d=e" {
		t.Fatalf("QueryValueReserved() = %q", got)
	}
	if got := QueryValueReserved("a&b#c"); strings.ContainsAny(got, "&#") {
		t.Fatalf("QueryValueReserved() = %q, want ampersand and hash escaped", got)
	}
	if got := QueryValueReserved("a+b;c"); got != "a%2Bb%3Bc" {
		t.Fatalf("QueryValueReserved() = %q, want plus and semicolon escaped", got)
	}
}

func TestRequestRawQuery(t *testing.T) {
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("extra"); got != "a/b:c" {
			t.Errorf("extra = %q", got)
		}
		if !strings.Contains(r.URL.RawQuery, "extra=a/b:c") {
			t.Errorf("RawQuery = %q", r.URL.RawQuery)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	c := newTestClient(t, srv.URL)
	err := c.Do(context.Background(), Request{
		Method:   http.MethodGet,
		Path:     "/items",
		RawQuery: "&extra=a/b:c",
	}, nil)
	if err != nil {
		t.Fatalf("Do() error = %v", err)
	}
}
