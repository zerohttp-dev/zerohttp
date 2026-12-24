package client

import (
	"bytes"
	"encoding/json"
	"errors"
)

// Optional holds a value that can be absent, null, or present. Generated
// clients use it for fields that are both optional and nullable, so callers
// can distinguish an omitted member from an explicit JSON null.
//
// The zero Optional is absent. Some and Null construct present values. When a
// model containing Optional fields is encoded, absent fields are omitted;
// present fields, including explicit nulls, are written.
type Optional[T any] struct {
	value T
	set   bool
	null  bool
}

// Some returns an Optional holding value.
func Some[T any](value T) Optional[T] {
	return Optional[T]{value: value, set: true}
}

// Null returns a present Optional that holds JSON null.
func Null[T any]() Optional[T] {
	return Optional[T]{set: true, null: true}
}

// IsSet reports whether the value was set, either to a value or to null.
func (o Optional[T]) IsSet() bool {
	return o.set
}

// IsNull reports whether the value was explicitly set to null.
func (o Optional[T]) IsNull() bool {
	return o.null
}

// Get returns the value and whether it is present and non-null.
func (o Optional[T]) Get() (T, bool) {
	return o.value, o.set && !o.null
}

// Value returns the value, or the zero value when absent or null.
func (o Optional[T]) Value() T {
	return o.value
}

// FormValue reports the present non-null value for form encoding.
func (o Optional[T]) FormValue() (any, bool) {
	if !o.set || o.null {
		return nil, false
	}
	return o.value, true
}

// Or returns the value when present and non-null, and fallback otherwise.
func (o Optional[T]) Or(fallback T) T {
	if o.set && !o.null {
		return o.value
	}
	return fallback
}

// Set stores value and marks the Optional present and non-null.
func (o *Optional[T]) Set(value T) {
	o.value = value
	o.set = true
	o.null = false
}

// SetNull marks the Optional present with a null value.
func (o *Optional[T]) SetNull() {
	var zero T
	o.value = zero
	o.set = true
	o.null = true
}

// Clear marks the Optional absent.
func (o *Optional[T]) Clear() {
	var zero T
	o.value = zero
	o.set = false
	o.null = false
}

// MarshalJSON encodes a present value or null. The zero Optional also encodes
// as null; generated models omit absent optionals before encoding.
func (o Optional[T]) MarshalJSON() ([]byte, error) {
	if !o.set || o.null {
		return []byte("null"), nil
	}
	return json.Marshal(o.value)
}

// UnmarshalJSON decodes a JSON value or null and marks the Optional present.
func (o *Optional[T]) UnmarshalJSON(data []byte) error {
	if o == nil {
		return errors.New("client: cannot unmarshal into a nil Optional")
	}
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		o.SetNull()
		return nil
	}
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	o.Set(value)
	return nil
}
