package expr

import (
	"testing"
	"time"
)

// Text + date and integer-to-float arguments are two compiler options; both
// have to work in one expression and with a program taken from the cache.
func TestEval_TextPlusDateWithIntegerArgument(t *testing.T) {
	cache := make(ProgramCache)
	d := time.Date(2024, 1, 15, 0, 0, 0, 0, time.UTC)
	for _, qty := range []any{int64(2), 2.0, int64(3)} {
		ev := NewEvaluatorWithCache(Env{"D": d, "Qty": qty}, cache)
		v, err := ev.Eval(`"On " + AddDays(D, Qty)`)
		if err != nil {
			t.Fatalf("Qty %T: %v", qty, err)
		}
		want, _ := NewEvaluator(Env{"D": d.AddDate(0, 0, map[any]int{int64(2): 2, 2.0: 2, int64(3): 3}[qty])}).Eval(`"On " + D`)
		if v != want {
			t.Errorf("Qty %v (%T) = %q, want %q", qty, qty, v, want)
		}
	}
}
