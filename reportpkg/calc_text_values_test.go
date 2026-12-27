package reportpkg

import (
	"testing"

	"github.com/andrewloable/go-fastreport/data"
)

// calcRowReport returns a report whose calc context is one row of values,
// exposed as columns of data source "T".
func calcRowReport(t *testing.T, row map[string]any) *Report {
	t.Helper()
	ds := data.NewBaseDataSource("T")
	for name := range row {
		ds.AddColumn(data.Column{Name: name})
	}
	ds.AddRow(row)
	if err := ds.Init(); err != nil {
		t.Fatal(err)
	}
	if err := ds.First(); err != nil {
		t.Fatal(err)
	}
	r := NewReport()
	r.SetCalcContext(ds)
	return r
}

func TestCalcText_StringColumnsKeepTheirText(t *testing.T) {
	r := calcRowReport(t, map[string]any{"Zip": "00123", "Sku": "1e5", "Qty": "12", "Price": "3.50"})
	for in, want := range map[string]string{
		"[T.Zip]": "00123",
		"[T.Sku]": "1e5",
	} {
		got, err := r.CalcText(in)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("CalcText(%s) = %q, want %q", in, got, want)
		}
	}
	if v, err := r.Calc("[T.Qty] * [T.Price]"); err != nil || v != 42.0 {
		t.Errorf("Qty * Price = %v, %v; want 42", v, err)
	}
}

func TestCalcText_LargeFloat(t *testing.T) {
	r := calcRowReport(t, map[string]any{"V": 1234567.0})
	for _, in := range []string{"[T.V]", "[Str([T.V])]"} {
		if got, _ := r.CalcText(in); got != "1234567" {
			t.Errorf("CalcText(%s) = %q, want 1234567", in, got)
		}
	}
}
