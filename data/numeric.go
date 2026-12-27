package data

import (
	"regexp"
	"strconv"
)

var plainNumberRE = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)

// CoerceNumeric converts a string that is a plain decimal number to int64 or
// float64, so that arithmetic and comparisons work on data sources that store
// every value as text (XML, CSV). Text that only looks like a number stays a
// string: leading zeros ("00123"), exponents ("1e5"), "NaN", a "+" sign, or
// more than 15 digits, which a float64 cannot hold exactly. Values of other
// types are returned as they are.
func CoerceNumeric(v any) any {
	s, ok := v.(string)
	if !ok || !plainNumberRE.MatchString(s) {
		return v
	}
	digits := 0
	for _, c := range s {
		if c >= '0' && c <= '9' {
			digits++
		}
	}
	if digits > 15 {
		return v
	}
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return i
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return v
	}
	return f
}
