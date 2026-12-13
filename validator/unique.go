package validator

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"hash"
	"math"
	"reflect"
	"sort"
)

const (
	// maxUniqueFallbackComparisons bounds the pairwise DeepEqual work left for
	// elements that cannot be fingerprinted, such as functions or cycles. It
	// keeps a client from forcing quadratic validation work.
	maxUniqueFallbackComparisons = 100_000
)

var (
	errUniqueElements        = errors.New("must have unique elements")
	errUniqueComparisonLimit = errors.New("too many elements to validate uniqueness")
)

// validateUniqueElements reports whether value contains duplicate elements.
//
// Comparable elements use Go map equality. Other elements, such as maps,
// slices, and structs containing them, are fingerprinted with a deterministic
// hash and confirmed with reflect.DeepEqual on hash matches. Values that cannot
// be fingerprinted fall back to a bounded number of pairwise comparisons.
func validateUniqueElements(value reflect.Value) error {
	n := value.Len()
	if n < 2 {
		return nil
	}

	// Do not size the map from an untrusted length. A large array should not
	// allocate a large map before the first element is inspected.
	seen := make(map[any]struct{}, min(n, 1024))

	var hashed map[[sha256.Size]byte][]reflect.Value
	comparisons := 0

	for i := range n {
		elem := value.Index(i)
		if elem.Comparable() {
			key := elem.Interface()
			if _, exists := seen[key]; exists {
				return errUniqueElements
			}
			seen[key] = struct{}{}
			continue
		}

		if fingerprint, ok := uniqueElementFingerprint(elem); ok {
			if hashed == nil {
				hashed = make(map[[sha256.Size]byte][]reflect.Value)
			}
			for _, previous := range hashed[fingerprint] {
				comparisons++
				if comparisons > maxUniqueFallbackComparisons {
					return errUniqueComparisonLimit
				}
				if reflect.DeepEqual(previous.Interface(), elem.Interface()) {
					return errUniqueElements
				}
			}
			hashed[fingerprint] = append(hashed[fingerprint], elem)
			continue
		}

		// The element contains a value that cannot be fingerprinted, such as
		// a function or a cycle. Compare it with earlier unhashable elements
		// under the same comparison budget.
		for j := range i {
			previous := value.Index(j)
			if previous.Comparable() {
				continue
			}
			comparisons++
			if comparisons > maxUniqueFallbackComparisons {
				return errUniqueComparisonLimit
			}
			if reflect.DeepEqual(previous.Interface(), elem.Interface()) {
				return errUniqueElements
			}
		}
	}
	return nil
}

type uniqueVisit struct {
	typ reflect.Type
	ptr uintptr
	len int
}

const (
	uniqueTagNil byte = iota
	uniqueTagBool
	uniqueTagInt
	uniqueTagUint
	uniqueTagFloat
	uniqueTagComplex
	uniqueTagString
	uniqueTagPointer
	uniqueTagSlice
	uniqueTagArray
	uniqueTagMap
	uniqueTagStruct
)

// uniqueElementFingerprint returns a deterministic hash for v. ok is false for
// values the encoder cannot represent faithfully, including cycles, functions,
// channels, NaN floats, and types that reflection cannot safely inspect.
func uniqueElementFingerprint(v reflect.Value) (fingerprint [sha256.Size]byte, ok bool) {
	defer func() {
		if recover() != nil {
			fingerprint = [sha256.Size]byte{}
			ok = false
		}
	}()

	h := sha256.New()
	if !writeUniqueValue(h, v, make(map[uniqueVisit]struct{})) {
		return fingerprint, false
	}
	copy(fingerprint[:], h.Sum(nil))
	return fingerprint, true
}

func writeUniqueValue(h hash.Hash, v reflect.Value, seen map[uniqueVisit]struct{}) bool {
	if !v.IsValid() {
		writeUniqueTag(h, uniqueTagNil)
		return true
	}

	writeUniqueType(h, v.Type())

	if v.Kind() == reflect.Interface {
		if v.IsNil() {
			writeUniqueTag(h, uniqueTagNil)
			return true
		}
		return writeUniqueValue(h, v.Elem(), seen)
	}

	switch v.Kind() {
	case reflect.Bool:
		writeUniqueTag(h, uniqueTagBool)
		if v.Bool() {
			_, _ = h.Write([]byte{1})
		} else {
			_, _ = h.Write([]byte{0})
		}
		return true

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		writeUniqueTag(h, uniqueTagInt)
		writeUniqueInt64(h, v.Int())
		return true

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		writeUniqueTag(h, uniqueTagUint)
		writeUniqueUint64(h, v.Uint())
		return true

	case reflect.Float32:
		writeUniqueTag(h, uniqueTagFloat)
		f := v.Float()
		if math.IsNaN(f) {
			return false
		}
		if f == 0 {
			writeUniqueUint64(h, 0)
			return true
		}
		writeUniqueUint64(h, uint64(math.Float32bits(float32(f))))
		return true

	case reflect.Float64:
		writeUniqueTag(h, uniqueTagFloat)
		f := v.Float()
		if math.IsNaN(f) {
			return false
		}
		if f == 0 {
			writeUniqueUint64(h, 0)
			return true
		}
		writeUniqueUint64(h, math.Float64bits(f))
		return true

	case reflect.Complex64, reflect.Complex128:
		writeUniqueTag(h, uniqueTagComplex)
		c := v.Complex()
		realPart, imagPart := real(c), imag(c)
		if math.IsNaN(realPart) || math.IsNaN(imagPart) {
			return false
		}
		if v.Kind() == reflect.Complex64 {
			if realPart == 0 {
				realPart = 0
			}
			if imagPart == 0 {
				imagPart = 0
			}
			writeUniqueUint64(h, uint64(math.Float32bits(float32(realPart))))
			writeUniqueUint64(h, uint64(math.Float32bits(float32(imagPart))))
			return true
		}
		if realPart == 0 {
			realPart = 0
		}
		if imagPart == 0 {
			imagPart = 0
		}
		writeUniqueUint64(h, math.Float64bits(realPart))
		writeUniqueUint64(h, math.Float64bits(imagPart))
		return true

	case reflect.String:
		writeUniqueTag(h, uniqueTagString)
		writeUniqueString(h, v.String())
		return true

	case reflect.Pointer:
		if v.IsNil() {
			writeUniqueTag(h, uniqueTagNil)
			return true
		}
		visit := uniqueVisit{typ: v.Type(), ptr: v.Pointer()}
		if _, ok := seen[visit]; ok {
			return false
		}
		seen[visit] = struct{}{}
		defer delete(seen, visit)
		writeUniqueTag(h, uniqueTagPointer)
		return writeUniqueValue(h, v.Elem(), seen)

	case reflect.Slice:
		if v.IsNil() {
			writeUniqueTag(h, uniqueTagNil)
			return true
		}
		visit := uniqueVisit{typ: v.Type(), ptr: v.Pointer(), len: v.Len()}
		if _, ok := seen[visit]; ok {
			return false
		}
		seen[visit] = struct{}{}
		defer delete(seen, visit)
		writeUniqueTag(h, uniqueTagSlice)
		writeUniqueUint64(h, uint64(v.Len())) //nolint:gosec // v.Len() is non-negative
		for i := range v.Len() {
			if !writeUniqueValue(h, v.Index(i), seen) {
				return false
			}
		}
		return true

	case reflect.Array:
		writeUniqueTag(h, uniqueTagArray)
		writeUniqueUint64(h, uint64(v.Len())) //nolint:gosec // v.Len() is non-negative
		for i := range v.Len() {
			if !writeUniqueValue(h, v.Index(i), seen) {
				return false
			}
		}
		return true

	case reflect.Map:
		if v.IsNil() {
			writeUniqueTag(h, uniqueTagNil)
			return true
		}
		visit := uniqueVisit{typ: v.Type(), ptr: v.Pointer(), len: v.Len()}
		if _, ok := seen[visit]; ok {
			return false
		}
		seen[visit] = struct{}{}
		defer delete(seen, visit)
		writeUniqueTag(h, uniqueTagMap)
		writeUniqueUint64(h, uint64(v.Len())) //nolint:gosec // v.Len() is non-negative

		type mapEntry struct {
			key   [sha256.Size]byte
			value [sha256.Size]byte
		}
		entries := make([]mapEntry, 0, v.Len())
		iter := v.MapRange()
		for iter.Next() {
			keyHash, ok := uniqueValueFingerprint(iter.Key(), seen)
			if !ok {
				return false
			}
			valueHash, ok := uniqueValueFingerprint(iter.Value(), seen)
			if !ok {
				return false
			}
			entries = append(entries, mapEntry{key: keyHash, value: valueHash})
		}
		sort.Slice(entries, func(i, j int) bool {
			if cmp := bytes.Compare(entries[i].key[:], entries[j].key[:]); cmp != 0 {
				return cmp < 0
			}
			return bytes.Compare(entries[i].value[:], entries[j].value[:]) < 0
		})
		for _, entry := range entries {
			_, _ = h.Write(entry.key[:])
			_, _ = h.Write(entry.value[:])
		}
		return true

	case reflect.Struct:
		writeUniqueTag(h, uniqueTagStruct)
		t := v.Type()
		writeUniqueUint64(h, uint64(t.NumField())) //nolint:gosec // NumField is non-negative
		for i := range t.NumField() {
			field := t.Field(i)
			writeUniqueString(h, field.Name)
			writeUniqueString(h, field.PkgPath)
			writeUniqueType(h, field.Type)
			if !writeUniqueValue(h, v.Field(i), seen) {
				return false
			}
		}
		return true
	}

	return false
}

func uniqueValueFingerprint(v reflect.Value, seen map[uniqueVisit]struct{}) ([sha256.Size]byte, bool) {
	h := sha256.New()
	if !writeUniqueValue(h, v, seen) {
		return [sha256.Size]byte{}, false
	}
	var fingerprint [sha256.Size]byte
	copy(fingerprint[:], h.Sum(nil))
	return fingerprint, true
}

func writeUniqueTag(h hash.Hash, tag byte) {
	_, _ = h.Write([]byte{tag})
}

func writeUniqueInt64(h hash.Hash, value int64) {
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutVarint(buf[:], value)
	_, _ = h.Write(buf[:n])
}

func writeUniqueUint64(h hash.Hash, value uint64) {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], value)
	_, _ = h.Write(buf[:])
}

func writeUniqueString(h hash.Hash, value string) {
	writeUniqueUint64(h, uint64(len(value)))
	_, _ = h.Write([]byte(value))
}

func writeUniqueType(h hash.Hash, t reflect.Type) {
	writeUniqueString(h, t.PkgPath())
	writeUniqueString(h, t.String())
}
