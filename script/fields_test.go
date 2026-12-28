package script_test

import "testing"

func TestFieldInitialValue(t *testing.T) {
	for _, c := range []struct {
		field, body string
		want        any
	}{
		{`private int x = 5;`, `x += 1;`, 6.0},
		{`private int x;`, `x += 1;`, 1.0},
		{`private int a = 2; private int x = a * 3;`, ``, 6.0},
		{`private const decimal x = 1.5m;`, ``, 1.5},
		{`private string x = "a";`, `x += "b";`, "ab"},
		{`private string x;`, `x = "set";`, "set"},
		{`private bool x = true;`, `if (x) { x = false; }`, false},
		{`private bool x;`, ``, false},
	} {
		if got := runBody(t, c.field, c.body)["x"]; got != c.want {
			t.Errorf("%s %s: x = %v, want %v", c.field, c.body, got, c.want)
		}
	}
}

func TestVarDeclaration(t *testing.T) {
	wantVars(t, `var y = 2 + 1; long z = y; object o = "s"; int n; n = 4;`, vars{"y": 3.0, "z": 3.0, "o": "s", "n": 4.0})
}
