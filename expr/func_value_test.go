package expr

import (
	"reflect"
	"testing"
	"time"
)

// "[Year]" without such a column names the function, whose address was printed.
func TestFunctionNameIsAnError(t *testing.T) {
	custom := func() int { return 1 }
	ev := NewEvaluator(Env{"Custom": custom, "d": time.Date(2024, 5, 3, 0, 0, 0, 0, time.UTC)})
	for _, src := range []string{"Year", "(Year)", "Custom", `"x" + Year`, "true ? Year : 1"} {
		if got, err := ev.Eval(src); err == nil {
			t.Errorf("%s = %T, want an error", src, got)
		}
	}
	for src, want := range map[string]any{"Year(d)": 2024, "Custom()": 1} {
		if got, err := ev.Eval(src); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %v, %v; want %v", src, got, err, want)
		}
	}
	ev.SetVar("Year", 1999)
	if got, err := ev.Eval("Year"); err != nil || got != 1999 {
		t.Errorf("column Year = %v, %v", got, err)
	}
}
