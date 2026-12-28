package script_test

import "testing"

func TestLoops(t *testing.T) {
	const fields = `List<int> list = new List<int>(); string[] names = new string[] { "a", "b", "c" };`
	for body, want := range map[string]any{
		`for (int i = 0; i <= 3; i++) { n += i; }`:                                                6.0,
		`for (int i = 0; i < 3; i++) n += 2; n += 1;`:                                             7.0,
		`for (int i = 0; i < 2; i++) for (int j = 0; j < 3; j++) n++;`:                            6.0,
		`for (int i = 5; i < 3; i++) { n = 9; }`:                                                  0.0,
		`for (;;) { n++; if (n == 4) break; }`:                                                    4.0,
		`while (n < 5) n += 2;`:                                                                   6.0,
		`while (false) { n = 9; }`:                                                                0.0,
		`do { n++; } while (n < 3); n = n * 10;`:                                                  30.0,
		`do n++; while (false);`:                                                                  1.0,
		`list.Add(4); list.Add(5); foreach (int v in list) { n += v; }`:                           9.0,
		`foreach (var s in names) if (s != "b") n++;`:                                             2.0,
		`foreach (var s in missing) { n = 9; }`:                                                   0.0,
		`for (int i = 0; i < 9; i++) { if (i % 2 == 0) continue; if (i > 5) { break; } n += i; }`: 9.0,
		`for (int i = 0; i < 2; i++) { for (;;) { break; } n++; }`:                                2.0,
		`while (true) { n++; if (n > 2) { return; } } n = 9;`:                                     3.0,
		`if (n == 1) { for (int i = 0; i < 2; i++) n++; } else { n = 7; }`:                        7.0,
		`for (int i = 0; i < 2; i++) { if (i == 0) n += 1; else n += 10; }`:                       11.0,
	} {
		if got := runBody(t, "int n;"+fields, body)["n"]; got != want {
			t.Errorf("%s\nn = %v, want %v", body, got, want)
		}
	}
}

func TestEndlessLoopStops(t *testing.T) {
	runBody(t, "", `while (true) { }`)
	runBody(t, "", `for (;;) for (;;) for (;;) { x = 1; }`)
}

func TestSwitchIsSkipped(t *testing.T) {
	wantVars(t, `x = 1; switch (x) { case 1: x = 2; break; default: x = 3; break; } y = 4;`, vars{"x": 1.0, "y": 4.0})
	wantVars(t, `try { x = 1; } catch (Exception e) { x = 2; } y = 4;`, vars{"x": 1.0, "y": 4.0})
}

func TestLocalHidesField(t *testing.T) {
	// The helper overlays fields: the field keeps its value, y saw the local one.
	got := runBody(t, "int x = 1; int y;", `int x = 5; x += 1; y = x;`)
	if got["x"] != 1.0 || got["y"] != 6.0 {
		t.Errorf("field x = %v, y = %v, want 1, 6", got["x"], got["y"])
	}
}
