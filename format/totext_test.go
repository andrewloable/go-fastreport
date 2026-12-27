package format

import "testing"

func TestToText(t *testing.T) {
	for _, c := range []struct {
		v    any
		want string
	}{
		{1234567.0, "1234567"}, {-1234567.5, "-1234567.5"}, {0.1, "0.1"}, {0.0, "0"},
		{0.00001, "0.00001"}, {1e20, "1E+20"}, {1e15, "1E+15"},
		{float32(1.1), "1.1"}, {float32(1234567), "1234567"},
		{42, "42"}, {true, "True"}, {false, "False"}, {"x", "x"}, {nil, ""}, {(*string)(nil), ""},
	} {
		if got := ToText(c.v); got != c.want {
			t.Errorf("ToText(%v) = %q, want %q", c.v, got, c.want)
		}
	}
	if got := NewGeneralFormat().FormatValue(1234567.0); got != "1234567" {
		t.Errorf("GeneralFormat = %q", got)
	}
}
