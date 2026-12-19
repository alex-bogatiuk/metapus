package automation

import (
	"math"
	"strconv"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

// SanitizePayloadNumbers recursively walks a map[string]any (typically produced
// by json.UnmarshalPreserveNumbers) and converts whole numbers to int64.
//
// Why: unmarshalling into map[string]any would otherwise leave JSON numbers as
// float64 or json.Number. Large integers then render as "1e+07" in Go templates.
//
// By converting whole numbers → int64 at the JSON↔engine boundary:
//   - Go templates render "10000000" (not "1e+07")
//   - CEL evaluation works correctly (int64 is a native CEL type)
//   - No template changes needed (no custom {{num .field}} function)
//   - Works for ALL entity types, not just crypto
func SanitizePayloadNumbers(m map[string]any) map[string]any {
	for k, v := range m {
		m[k] = sanitizeValue(v)
	}
	return m
}

func sanitizeValue(v any) any {
	switch val := v.(type) {
	case float64:
		if val == math.Trunc(val) && val >= math.MinInt64 && val < -math.MinInt64 {
			return int64(val)
		}
		return val

	case json.Number:
		if i, err := val.Int64(); err == nil {
			return i
		}
		f, err := val.Float64()
		if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return val
		}
		if f != math.Trunc(f) {
			return f
		}
		return sanitizeIntegralNumber(val, f)

	case map[string]any:
		return SanitizePayloadNumbers(val)

	case []any:
		for i, elem := range val {
			val[i] = sanitizeValue(elem)
		}
		return val

	default:
		return v
	}
}

// A rounded float can be integral even when the exact decimal is fractional.
// Determine integrality from its digits and decimal exponent without expanding
// the exponent or allocating a big.Rat. Only construct a bounded int64 literal.
func sanitizeIntegralNumber(value json.Number, f float64) any {
	literal := value.String()
	mantissa := literal
	exponent := 0
	if i := strings.IndexAny(literal, "eE"); i >= 0 {
		mantissa = literal[:i]
		parsed, err := strconv.Atoi(literal[i+1:])
		if err != nil {
			return f
		}
		exponent = parsed
	}
	negative := strings.HasPrefix(mantissa, "-")
	mantissa = strings.TrimPrefix(mantissa, "-")
	whole, fraction, _ := strings.Cut(mantissa, ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return int64(0)
	}
	if f == 0 {
		return f
	}
	significant := strings.TrimRight(digits, "0")
	// Use bounded comparisons before subtracting to avoid exponent overflow.
	fractionalPlaces := len(fraction) - (len(digits) - len(significant))
	if exponent < fractionalPlaces {
		return f
	}
	if len(significant) > 19 || exponent > fractionalPlaces+19-len(significant) {
		return value
	}
	integer := significant + strings.Repeat("0", exponent-fractionalPlaces)
	if negative {
		integer = "-" + integer
	}
	if exact, err := strconv.ParseInt(integer, 10, 64); err == nil {
		return exact
	}
	return value
}
