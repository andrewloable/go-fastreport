package expr

import "testing"

// Data sources return whole numbers as int64; C# converts them implicitly when
// a function takes a double.
func TestEval_IntegerForFloatParameter(t *testing.T) {
	ev := NewEvaluator(Env{
		"n": int64(-3), "i": 4, "f": 2.5,
		"custom": func(label string, vs ...float64) float64 { return vs[0] + vs[1] },
	})
	for src, want := range map[string]any{
		"Abs(n)":               3.0,
		"Abs(n - 1)":           4.0,
		"Abs(-3)":              3.0,
		"Round(Abs(n) + f)":    6.0,
		"Pow(i, 2)":            16.0,
		"FormatNumber(n, 2)":   "-3.00",
		`custom("x", n, f)`:    -0.5,
		"Sqrt(ToInt32(\"9\"))": 3.0,
	} {
		if got, err := ev.Eval(src); err != nil || got != want {
			t.Errorf("%s = %v, %v; want %v", src, got, err, want)
		}
	}
	if _, err := ev.Eval(`Abs("3")`); err == nil {
		t.Error("a string must still be rejected")
	}
}
