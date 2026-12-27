package reportpkg

import (
	"fmt"
	"testing"

	"github.com/andrewloable/go-fastreport/data"
)

func calcCacheReport(tb testing.TB, rows ...any) (*Report, *data.BaseDataSource) {
	tb.Helper()
	ds := data.NewBaseDataSource("T")
	ds.AddColumn(data.Column{Name: "A"})
	for _, v := range rows {
		ds.AddRow(map[string]any{"A": v})
	}
	if err := ds.Init(); err != nil {
		tb.Fatal(err)
	}
	if err := ds.First(); err != nil {
		tb.Fatal(err)
	}
	r := NewReport()
	r.SetCalcContext(ds)
	return r, ds
}

func BenchmarkCalc(b *testing.B) {
	r, _ := calcCacheReport(b, 21)
	for b.Loop() {
		if v, err := r.Calc("[T.A] * 2 + 1"); err != nil || v != 43 {
			b.Fatal(v, err)
		}
	}
}

// Programs are compiled for the types of the values an expression uses, so a
// cached one must not be reused for a row with other types, or change how an
// undefined name fails.
func TestCalc_CachedProgramsFollowValueTypes(t *testing.T) {
	r, ds := calcCacheReport(t, 1, "x", 2, nil, 2.5, "y", "7")
	want := []any{2, "xx", 4, nil, 5.0, "yy", 14}
	for i, w := range want {
		v, err := r.Calc("[T.A] + [T.A]")
		if w == nil {
			if err == nil {
				t.Errorf("row %d: nil + nil = %v, want an error", i, v)
			}
		} else if err != nil || v != w {
			t.Errorf("row %d: got %v (%T), %v; want %v", i, v, v, err, w)
		}
		if err := ds.Next(); err != nil && i < len(want)-1 {
			t.Fatal(err)
		}
	}
	if n := len(r.programs); n == 0 || n > 6 {
		t.Errorf("%d cached programs, want one per value type", n)
	}

	// Undefined, then defined, then undefined again.
	for i := range 2 {
		if v, err := r.Calc("[Later] + 1"); err == nil {
			t.Errorf("pass %d: undefined name gave %v, want an error", i, v)
		}
		r.SetExtraCalcVar("Later", 41)
		if v, err := r.Calc("[Later] + 1"); err != nil || v != 42 {
			t.Errorf("pass %d: got %v, %v; want 42", i, v, err)
		}
		r.SetExtraCalcVar("Later", nil)
	}
}

func TestCalc_CacheIsBounded(t *testing.T) {
	r := NewReport()
	for i := range 2500 {
		if v, err := r.Calc(fmt.Sprintf("%d + 1", i)); err != nil || v != i+1 {
			t.Fatal(i, v, err)
		}
	}
	if n := len(r.programs); n == 0 || n > 1000 {
		t.Errorf("%d cached programs, want 1..1000", n)
	}
}
