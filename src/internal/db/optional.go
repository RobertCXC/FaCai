package db

import (
	"bytes"
	"encoding/json"
)

// Optional models JSON three-state PATCH semantics:
//   - absent field: Set == false, Valid == false
//   - explicit null: Set == true, Valid == false
//   - concrete value: Set == true, Valid == true, Value == v
type Optional[T any] struct {
	Set   bool
	Valid bool
	Value T
}

// OptionalValue constructs a set Optional containing a non-null value.
func OptionalValue[T any](v T) Optional[T] {
	return Optional[T]{Set: true, Valid: true, Value: v}
}

// OptionalNull constructs a set Optional representing explicit JSON null.
func OptionalNull[T any]() Optional[T] {
	return Optional[T]{Set: true, Valid: false}
}

// UnsetOptional constructs an unset Optional representing an omitted JSON field.
func UnsetOptional[T any]() Optional[T] {
	return Optional[T]{}
}

// UnmarshalJSON distinguishes explicit null from non-null values.
// Absent fields are never passed to UnmarshalJSON, leaving Set == false.
func (o *Optional[T]) UnmarshalJSON(data []byte) error {
	o.Set = true
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		var zero T
		o.Value = zero
		o.Valid = false
		return nil
	}
	var v T
	if err := json.Unmarshal(trimmed, &v); err != nil {
		return err
	}
	o.Value = v
	o.Valid = true
	return nil
}

// MarshalJSON emits JSON null for unset or explicit-null Optionals, otherwise the underlying value.
func (o Optional[T]) MarshalJSON() ([]byte, error) {
	if !o.Set || !o.Valid {
		return []byte("null"), nil
	}
	return json.Marshal(o.Value)
}
