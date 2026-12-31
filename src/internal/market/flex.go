package market

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// FlexFloat decodes JSON numbers or stringified numbers while gracefully treating
// "-", "", null, "N/A", NaN/Inf, and unexpected tokens as invalid/missing instead of failing.
type FlexFloat struct {
	Val   float64
	Valid bool
}

// Float64 returns the parsed value, or 0 if invalid.
func (f FlexFloat) Float64() float64 {
	if !f.Valid {
		return 0
	}
	return f.Val
}

// Ptr returns a pointer to a copy of the value when valid, or nil otherwise.
func (f FlexFloat) Ptr() *float64 {
	if !f.Valid || math.IsNaN(f.Val) || math.IsInf(f.Val, 0) {
		return nil
	}
	v := f.Val
	return &v
}

// MarshalJSON encodes invalid, NaN, or Inf values as JSON null.
func (f FlexFloat) MarshalJSON() ([]byte, error) {
	if !f.Valid || math.IsNaN(f.Val) || math.IsInf(f.Val, 0) {
		return []byte("null"), nil
	}
	return json.Marshal(f.Val)
}

// UnmarshalJSON parses a JSON value permissively without panicking.
func (f *FlexFloat) UnmarshalJSON(data []byte) error {
	f.Val = 0
	f.Valid = false

	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return nil
		}
		v, ok := parseFlexFloatString(s)
		if ok {
			f.Val = v
			f.Valid = true
		}
		return nil
	}
	if v, ok := parseFlexFloatString(string(trimmed)); ok {
		f.Val = v
		f.Valid = true
	}
	return nil
}

// FlexInt decodes JSON integers, numeric floats, or stringified numbers while
// gracefully treating "-", "", null, "N/A", and unexpected tokens as invalid/missing.
type FlexInt struct {
	Val   int64
	Valid bool
}

// Int64 returns the parsed value, or 0 if invalid.
func (i FlexInt) Int64() int64 {
	if !i.Valid {
		return 0
	}
	return i.Val
}

// Int returns the parsed value truncated to int, or 0 if invalid.
func (i FlexInt) Int() int {
	if !i.Valid {
		return 0
	}
	return int(i.Val)
}

// Ptr returns a pointer to a copy of the value when valid, or nil otherwise.
func (i FlexInt) Ptr() *int64 {
	if !i.Valid {
		return nil
	}
	v := i.Val
	return &v
}

// IntPtr returns a pointer to an int copy when valid, or nil otherwise.
func (i FlexInt) IntPtr() *int {
	if !i.Valid {
		return nil
	}
	v := int(i.Val)
	return &v
}

// MarshalJSON encodes invalid values as JSON null.
func (i FlexInt) MarshalJSON() ([]byte, error) {
	if !i.Valid {
		return []byte("null"), nil
	}
	return json.Marshal(i.Val)
}

// UnmarshalJSON parses a JSON value permissively without panicking.
func (i *FlexInt) UnmarshalJSON(data []byte) error {
	i.Val = 0
	i.Valid = false

	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return nil
		}
		v, ok := parseFlexIntString(s)
		if ok {
			i.Val = v
			i.Valid = true
		}
		return nil
	}
	if v, ok := parseFlexIntString(string(trimmed)); ok {
		i.Val = v
		i.Valid = true
	}
	return nil
}

func isMissingNumericToken(s string) bool {
	if s == "" || s == "-" || s == "--" {
		return true
	}
	switch strings.ToLower(s) {
	case "n/a", "na", "null", "none", "nan", "inf", "+inf", "-inf", "infinity", "+infinity", "-infinity":
		return true
	default:
		return false
	}
}

func parseFlexFloatString(raw string) (float64, bool) {
	s := strings.TrimSpace(raw)
	if isMissingNumericToken(s) {
		return 0, false
	}
	s = strings.ReplaceAll(s, ",", "")
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func parseFlexIntString(raw string) (int64, bool) {
	s := strings.TrimSpace(raw)
	if isMissingNumericToken(s) {
		return 0, false
	}
	s = strings.ReplaceAll(s, ",", "")
	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		return v, true
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	if f > float64(math.MaxInt64) || f < float64(math.MinInt64) {
		return 0, false
	}
	return int64(f), true
}

// ParseFlexFloat parses an arbitrary decoded JSON/Go value into a finite float64.
func ParseFlexFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case nil:
		return 0, false
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false
		}
		return x, true
	case float32:
		f := float64(x)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case int32:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint64:
		return float64(x), true
	case json.Number:
		return parseFlexFloatString(x.String())
	case string:
		return parseFlexFloatString(x)
	case FlexFloat:
		return x.Val, x.Valid
	case FlexInt:
		if !x.Valid {
			return 0, false
		}
		return float64(x.Val), true
	default:
		return 0, false
	}
}

// ParseFlexInt parses an arbitrary decoded JSON/Go value into an int64.
func ParseFlexInt(v any) (int64, bool) {
	switch x := v.(type) {
	case nil:
		return 0, false
	case int:
		return int64(x), true
	case int64:
		return x, true
	case int32:
		return int64(x), true
	case uint:
		return int64(x), true
	case uint64:
		if x > math.MaxInt64 {
			return 0, false
		}
		return int64(x), true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) || x > float64(math.MaxInt64) || x < float64(math.MinInt64) {
			return 0, false
		}
		return int64(x), true
	case float32:
		f := float64(x)
		if math.IsNaN(f) || math.IsInf(f, 0) || f > float64(math.MaxInt64) || f < float64(math.MinInt64) {
			return 0, false
		}
		return int64(f), true
	case json.Number:
		return parseFlexIntString(x.String())
	case string:
		return parseFlexIntString(x)
	case FlexInt:
		return x.Val, x.Valid
	case FlexFloat:
		if !x.Valid {
			return 0, false
		}
		return ParseFlexInt(x.Val)
	default:
		return 0, false
	}
}

func floatPtrOrNil(v any) *float64 {
	f, ok := ParseFlexFloat(v)
	if !ok {
		return nil
	}
	return &f
}

func asString(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case nil:
		return ""
	default:
		return fmt.Sprint(s)
	}
}
