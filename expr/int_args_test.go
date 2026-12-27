package expr

import (
	"strings"
	"testing"
	"time"
)

// Column values are int64 or float64; C# functions with int parameters take them.
func TestEval_WholeNumberForIntParameter(t *testing.T) {
	ev := NewEvaluator(Env{"n": int64(5), "f": 3.0, "bad": 2.5, "s": "abcdef", "u": uint8(2), "a": any(nil)})
	for src, want := range map[string]any{
		"MaxInt(n, f)":                      5,
		"MaxInt(1, 2)":                      2,
		"Chr(n * 13)":                       "A",
		"MonthName(n)":                      "May",
		"MonthName(IIF(true, n, f))":        "May",
		`PadLeft("7", f)`:                   "  7",
		"DateSerial(2024, n, f)":            time.Date(2024, 5, 3, 0, 0, 0, 0, time.UTC),
		"ToRoman(n)":                        "V",
		"Substring(s, u, f)":                "cde",
		"MonthName(MaxInt(f, u))":           "March",
		"FormatNumber(n, u)":                "5.00",
		"MonthName(Round(bad))":             "March",
		"MaxInt(ToInt32(\"9\"), Length(s))": 9,
	} {
		if got, err := ev.Eval(src); err != nil || got != want {
			t.Errorf("%s = %v, %v; want %v", src, got, err, want)
		}
	}
	for _, src := range []string{"MonthName(bad)", "MonthName(1e30)", "MaxInt(1, IIF(true, bad, n))"} {
		if _, err := ev.Eval(src); err == nil || !strings.Contains(err.Error(), "whole number") {
			t.Errorf("%s: error = %v, want one about a whole number", src, err)
		}
	}
	if _, err := ev.Eval(`MonthName("3")`); err == nil {
		t.Error("a string must still be rejected")
	}
}

// C# concatenates when one operand of + is a string.
func TestEval_StringPlusValue(t *testing.T) {
	ev := NewEvaluator(Env{"n": int64(3), "f": 2.5, "s": "x", "b": true, "null": nil})
	for src, want := range map[string]any{
		`"Qty: " + n`:                    "Qty: 3",
		`n + " pcs"`:                     "3 pcs",
		`"a" + 1 + 2`:                    "a12",
		`1 + 2 + "a"`:                    "3a",
		`"a" + n * f`:                    "a7.5",
		`s + 1234567.0`:                  "x1234567",
		`IIF(true, "a", "b") + n`:        "a3",
		`IIF(true, n, "b") + n`:          6,
		`"a" + null + "b"`:               "ab",
		`"is " + b`:                      "is True",
		`Upper("a" + n + s)`:             "A3X",
		`n + f`:                          5.5,
		`n + 1`:                          4,
		`s + s`:                          "xx",
		`"a" + n == "a3" ? "yes" : "no"`: "yes",
	} {
		if got, err := ev.Eval(src); err != nil || got != want {
			t.Errorf("%s = %#v, %v; want %#v", src, got, err, want)
		}
	}
	if _, err := ev.Eval("b + 1"); err == nil {
		t.Error("bool + int must still be an error")
	}
	// The same text with other operand types must not reuse the program.
	cache := make(ProgramCache)
	for _, c := range []struct{ v, want any }{{int64(1), 2}, {"1", "11"}, {1.5, 2.5}} {
		if got, err := NewEvaluatorWithCache(Env{"v": c.v}, cache).Eval("v + 1"); err != nil || got != c.want {
			t.Errorf("v + 1 with %T = %#v, %v; want %#v", c.v, got, err, c.want)
		}
	}
}

func TestEval_FormatBothArgumentOrders(t *testing.T) {
	ev := NewEvaluator(Env{"n": int64(1234), "f": 2.5, "s": "ab", "d": time.Date(2024, 5, 3, 0, 0, 0, 0, time.UTC)})
	for src, want := range map[string]any{
		`Format(f, "0.00")`:                                   "2.50",
		`Format(s, "0.00")`:                                   "ab",
		`Format("{0:0.00}", f)`:                               "2.50",
		`Format("{0:N0} of {1}", n, s)`:                       "1,234 of ab",
		`Format("{1}-{0}-{1}", n, s)`:                         "ab-1234-ab",
		`Format("{{{0}}} [{1,5}|{1,-5}|{2,8:0.0}]", n, s, f)`: "{1234} [   ab|ab   |     2.5]",
		`Format("{0:yyyy-MM-dd}", d)`:                         "2024-05-03",
	} {
		if got, err := ev.Eval(src); err != nil || got != want {
			t.Errorf("%s = %#v, %v; want %#v", src, got, err, want)
		}
	}
	for _, src := range []string{`Format("{1}", n)`, `Format("{0", n)`, `Format("{0}} x", n)`, `Format("{0} {x}", n)`, `Format(n)`, `Format(n, 5)`, `Format(n, "0", 1)`, `Format()`} {
		if got, err := ev.Eval(src); err == nil {
			t.Errorf("%s = %v, want an error", src, got)
		}
	}
}
