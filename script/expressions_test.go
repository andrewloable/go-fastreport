package script

import (
	"testing"
)

// evalScript evaluates one C# expression in an empty context.
func evalScript(expr string) any {
	return evalExpr(&Context{Vars: map[string]any{}}, expr)
}

func TestCompareStrings(t *testing.T) {
	for expr, want := range map[string]bool{
		`"a" == "b"`:    false,
		`"a" != "b"`:    true,
		`"a" == "a"`:    true,
		`"1" == "1.0"`:  false,
		`1 == 1.0`:      true,
		`true == false`: false,
		`true != false`: true,
	} {
		if got := evalScript(expr); got != want {
			t.Errorf("%s = %v, want %v", expr, got, want)
		}
	}
}

func TestArithmeticPrecedence(t *testing.T) {
	for expr, want := range map[string]any{
		`1 + 2 * 3`:          7.0,
		`10 - 4 / 2`:         8.0,
		`10 - 4 - 3`:         3.0,
		`2 * -3`:             -6.0,
		`-2 + 5`:             3.0,
		`-(2 + 5)`:           -7.0,
		`7 % 4 + 1`:          4.0,
		`(1 + 2) * 3`:        9.0,
		`1e-1 * 10`:          1.0,
		`(int)-2.5 + 1`:      -1.0,
		`"n" + 1 + 2`:        "n12",
		`1 + 2 > 2`:          true,
		`3 > (1 == 1 ? 1:5)`: true,
	} {
		if got := evalScript(expr); got != want {
			t.Errorf("%s = %v, want %v", expr, got, want)
		}
	}
}

func TestLogicalPrecedence(t *testing.T) {
	for expr, want := range map[string]any{
		`true || false && false`:         true,
		`false && true || true`:          true,
		`!true && false`:                 false,
		`!false && true`:                 true,
		`!true || true`:                  true,
		`1 == 1 == true`:                 true,
		`true ? "a" : false ? "b" : "c"`: "a",
		`false ? "a" : true ? "b" : "c"`: "b",
		`true ? false ? "a" : "b" : "c"`: "b",
	} {
		if got := evalScript(expr); got != want {
			t.Errorf("%s = %v, want %v", expr, got, want)
		}
	}
}
