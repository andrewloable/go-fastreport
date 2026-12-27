package format

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"time"
)

// GeneralFormat is a no-op formatter that returns ToText(v).
// It matches the C# GeneralFormat which calls value.ToString().
type GeneralFormat struct{}

// NewGeneralFormat returns a GeneralFormat.
func NewGeneralFormat() *GeneralFormat { return &GeneralFormat{} }

// FormatType implements Format.
func (f *GeneralFormat) FormatType() string { return "General" }

// FormatValue implements Format. Returns ToText(v), or "" for nil.
// Matches C# GeneralFormat.FormatValue which returns "" for null.
func (f *GeneralFormat) FormatValue(v any) string {
	return ToText(v)
}

// ToText returns the default text of v, like C# value.ToString(). Floats print
// as plain decimals ("1234567"), very large or small ones with an exponent;
// dates as "3/5/2024 2:07:09 PM"; booleans as "True".
func ToText(v any) string {
	// Typed nil pointers (e.g. (*string)(nil)) produce "<nil>" via fmt.Sprint,
	// but C# returns "" for null — so treat them the same way.
	if isNilPointer(v) {
		return ""
	}
	switch f := v.(type) {
	case float64:
		return floatText(f, 64)
	case float32:
		return floatText(float64(f), 32)
	case bool:
		if f {
			return "True"
		}
		return "False"
	case time.Time:
		// DateTime.ToString() in the en-US culture; .NET 6+ writes a narrow
		// no-break space before AM/PM.
		return f.Format("1/2/2006 3:04:05\u202fPM")
	}
	return fmt.Sprint(v)
}

func floatText(f float64, bits int) string {
	if abs := math.Abs(f); f == 0 || abs >= 1e-5 && abs < 1e15 {
		return strconv.FormatFloat(f, 'f', -1, bits)
	}
	return strconv.FormatFloat(f, 'G', -1, bits)
}

// Clone returns a new GeneralFormat.
// Mirrors C# GeneralFormat.Clone().
func (f *GeneralFormat) Clone() Format {
	return &GeneralFormat{}
}

// Equals reports whether other is also a GeneralFormat.
// Mirrors C# GeneralFormat.Equals().
func (f *GeneralFormat) Equals(other Format) bool {
	_, ok := other.(*GeneralFormat)
	return ok
}

// GetSampleValue returns a representative formatted string for UI preview.
// Mirrors C# GeneralFormat.GetSampleValue() which returns "".
func (f *GeneralFormat) GetSampleValue() string {
	return ""
}

// isNilPointer reports whether v is a typed nil pointer.
func isNilPointer(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	return rv.Kind() == reflect.Pointer && rv.IsNil()
}
