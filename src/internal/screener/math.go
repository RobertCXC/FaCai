package screener

import (
	"math"
	"sort"
	"strconv"
)

// RoundHalfEven rounds v to the specified decimal places using banker's rounding
// (half-to-even), matching Python's built-in round() semantics on exact IEEE-754 values.
// Non-finite values (NaN, Inf) are returned unchanged.
func RoundHalfEven(v float64, decimals int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return v
	}
	if decimals >= 0 {
		s := strconv.FormatFloat(v, 'f', decimals, 64)
		if r, err := strconv.ParseFloat(s, 64); err == nil {
			return normalizeNegZero(r)
		}
	}
	pow := math.Pow10(-decimals)
	return normalizeNegZero(math.RoundToEven(v/pow) * pow)
}

func normalizeNegZero(v float64) float64 {
	if v == 0 {
		return 0
	}
	return v
}

// isFinite reports whether v is neither NaN nor Inf.
func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// CleanFloat converts NaN and Inf float64 values to nil for safe JSON encoding.
func CleanFloat(v float64) any {
	if !isFinite(v) {
		return nil
	}
	return normalizeNegZero(v)
}

// CleanMap recursively replaces NaN/Inf floats with nil and nil slices with empty slices.
func CleanMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = cleanValue(v)
	}
	return out
}

func cleanValue(v any) any {
	switch tv := v.(type) {
	case nil:
		return nil
	case float64:
		return CleanFloat(tv)
	case float32:
		f := float64(tv)
		if !isFinite(f) {
			return nil
		}
		return normalizeNegZero(f)
	case *float64:
		if tv == nil || !isFinite(*tv) {
			return nil
		}
		return normalizeNegZero(*tv)
	case map[string]any:
		return CleanMap(tv)
	case []any:
		if tv == nil {
			return []any{}
		}
		out := make([]any, len(tv))
		for i, item := range tv {
			out[i] = cleanValue(item)
		}
		return out
	case []map[string]any:
		if tv == nil {
			return []map[string]any{}
		}
		out := make([]map[string]any, len(tv))
		for i, item := range tv {
			out[i] = CleanMap(item)
		}
		return out
	default:
		return v
	}
}

// SMA returns the rolling simple moving average of vals over window,
// matching pandas rolling(window).mean(): positions with fewer than window
// samples or any NaN/Inf inside the window yield NaN.
func SMA(vals []float64, window int) []float64 {
	n := len(vals)
	out := make([]float64, n)
	for i := range out {
		out[i] = math.NaN()
	}
	if window <= 0 || n < window {
		return out
	}
	sum := 0.0
	badCount := 0
	for i := 0; i < n; i++ {
		v := vals[i]
		if !isFinite(v) {
			badCount++
		} else {
			sum += v
		}
		if i >= window {
			old := vals[i-window]
			if !isFinite(old) {
				badCount--
			} else {
				sum -= old
			}
		}
		if i >= window-1 && badCount == 0 {
			out[i] = sum / float64(window)
		}
	}
	return out
}

// EMA returns the exponential moving average with span (pandas ewm(span=span, adjust=false).mean()).
// Leading non-finite entries remain NaN; subsequent non-finite entries carry forward the previous EMA.
func EMA(vals []float64, span int) []float64 {
	n := len(vals)
	out := make([]float64, n)
	for i := range out {
		out[i] = math.NaN()
	}
	if span <= 0 || n == 0 {
		return out
	}
	alpha := 2.0 / float64(span+1)
	started := false
	prev := math.NaN()
	for i, v := range vals {
		if !isFinite(v) {
			if started {
				out[i] = prev
			}
			continue
		}
		if !started {
			prev = v
			started = true
		} else {
			prev = alpha*v + (1.0-alpha)*prev
		}
		out[i] = prev
	}
	return out
}

// SlopePct computes the percentage change from prev to cur: (cur - prev) / prev * 100.
// Returns NaN if either input is non-finite or prev <= 0.
func SlopePct(cur, prev float64) float64 {
	if !isFinite(cur) || !isFinite(prev) || prev <= 0 {
		return math.NaN()
	}
	return (cur - prev) / prev * 100.0
}

// MaxSlice returns the maximum finite value in vals, or NaN if none exist.
func MaxSlice(vals []float64) float64 {
	found := false
	best := 0.0
	for _, v := range vals {
		if !isFinite(v) {
			continue
		}
		if !found || v > best {
			best = v
			found = true
		}
	}
	if !found {
		return math.NaN()
	}
	return best
}

// MinSlice returns the minimum finite value in vals, or NaN if none exist.
func MinSlice(vals []float64) float64 {
	found := false
	best := 0.0
	for _, v := range vals {
		if !isFinite(v) {
			continue
		}
		if !found || v < best {
			best = v
			found = true
		}
	}
	if !found {
		return math.NaN()
	}
	return best
}

// MeanSlice returns the arithmetic mean of finite values in vals, or NaN if none exist.
func MeanSlice(vals []float64) float64 {
	sum := 0.0
	count := 0
	for _, v := range vals {
		if !isFinite(v) {
			continue
		}
		sum += v
		count++
	}
	if count == 0 {
		return math.NaN()
	}
	return sum / float64(count)
}

// MedianSlice returns the median of finite values in vals, or NaN if none exist.
func MedianSlice(vals []float64) float64 {
	finite := make([]float64, 0, len(vals))
	for _, v := range vals {
		if isFinite(v) {
			finite = append(finite, v)
		}
	}
	n := len(finite)
	if n == 0 {
		return math.NaN()
	}
	sort.Float64s(finite)
	mid := n / 2
	if n%2 == 1 {
		return finite[mid]
	}
	return (finite[mid-1] + finite[mid]) / 2.0
}

// StdSlice returns the sample standard deviation (ddof=1, matching pandas Series.std())
// of finite values in vals, or NaN if fewer than 2 finite values exist.
func StdSlice(vals []float64) float64 {
	sum := 0.0
	count := 0
	for _, v := range vals {
		if !isFinite(v) {
			continue
		}
		sum += v
		count++
	}
	if count < 2 {
		return math.NaN()
	}
	mean := sum / float64(count)
	ss := 0.0
	for _, v := range vals {
		if !isFinite(v) {
			continue
		}
		d := v - mean
		ss += d * d
	}
	return math.Sqrt(ss / float64(count-1))
}

func ptrFloat(v float64) *float64 {
	return &v
}

func ptrInt(v int) *int {
	return &v
}

func validPtrFloat(p *float64) bool {
	return p != nil && isFinite(*p)
}
