package data

import "testing"

func TestCoerceNumeric(t *testing.T) {
	for in, want := range map[string]any{
		"12": int64(12), "-3": int64(-3), "0": int64(0), "0.5": 0.5, "-0.5": -0.5, "3.50": 3.5,
		"123456789012345": int64(123456789012345),
	} {
		if got := CoerceNumeric(in); got != want {
			t.Errorf("CoerceNumeric(%q) = %v (%T), want %v", in, got, got, want)
		}
	}
	for _, in := range []string{
		"", "00123", "00.5", "1e5", "NaN", "Inf", "+1", " 1", "1.", ".5", "0x10", "1_000",
		"1234567890123456", "1234567890.123456", "12\n", "abc",
	} {
		if got := CoerceNumeric(in); got != in {
			t.Errorf("CoerceNumeric(%q) = %v (%T), want the string unchanged", in, got, got)
		}
	}
	if got := CoerceNumeric(7); got != 7 {
		t.Errorf("non-string changed: %v", got)
	}
}
