package client

import (
	"encoding/json"
	"testing"
)

func TestOptionalZero(t *testing.T) {
	var o Optional[int]
	if o.IsSet() || o.IsNull() {
		t.Fatalf("zero Optional = set:%v null:%v", o.IsSet(), o.IsNull())
	}
	if _, ok := o.Get(); ok {
		t.Fatal("zero Optional Get reported a value")
	}
	if o.Value() != 0 || o.Or(7) != 7 {
		t.Fatalf("zero Optional Value/Or = %d/%d", o.Value(), o.Or(7))
	}
	data, err := json.Marshal(o)
	if err != nil || string(data) != "null" {
		t.Fatalf("Marshal() = %s, %v", data, err)
	}
}

func TestOptionalSome(t *testing.T) {
	o := Some(3)
	if !o.IsSet() || o.IsNull() {
		t.Fatalf("Some = set:%v null:%v", o.IsSet(), o.IsNull())
	}
	if got, ok := o.Get(); !ok || got != 3 {
		t.Fatalf("Get() = %d, %v", got, ok)
	}
	if o.Value() != 3 || o.Or(7) != 3 {
		t.Fatalf("Value/Or = %d/%d", o.Value(), o.Or(7))
	}
	data, err := json.Marshal(o)
	if err != nil || string(data) != "3" {
		t.Fatalf("Marshal() = %s, %v", data, err)
	}

	var decoded Optional[int]
	if err := json.Unmarshal([]byte("4"), &decoded); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if got, ok := decoded.Get(); !ok || got != 4 {
		t.Fatalf("decoded Get() = %d, %v", got, ok)
	}
}

func TestOptionalNull(t *testing.T) {
	o := Null[int]()
	if !o.IsSet() || !o.IsNull() {
		t.Fatalf("Null = set:%v null:%v", o.IsSet(), o.IsNull())
	}
	if _, ok := o.Get(); ok {
		t.Fatal("Null Get reported a value")
	}
	data, err := json.Marshal(o)
	if err != nil || string(data) != "null" {
		t.Fatalf("Marshal() = %s, %v", data, err)
	}

	var decoded Optional[int]
	if err := json.Unmarshal([]byte("null"), &decoded); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if !decoded.IsSet() || !decoded.IsNull() {
		t.Fatalf("decoded null = set:%v null:%v", decoded.IsSet(), decoded.IsNull())
	}
}

func TestOptionalMutators(t *testing.T) {
	var o Optional[string]
	o.Set("x")
	if got, _ := o.Get(); got != "x" {
		t.Fatalf("Set() = %q", got)
	}
	o.SetNull()
	if !o.IsNull() {
		t.Fatal("SetNull() did not mark null")
	}
	o.Clear()
	if o.IsSet() || o.IsNull() {
		t.Fatalf("Clear() = set:%v null:%v", o.IsSet(), o.IsNull())
	}
}

func TestOptionalUnmarshalNilReceiver(t *testing.T) {
	var o *Optional[int]
	if err := o.UnmarshalJSON([]byte("1")); err == nil {
		t.Fatal("nil Optional accepted UnmarshalJSON")
	}
}
