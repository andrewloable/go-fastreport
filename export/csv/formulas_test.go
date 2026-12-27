package csv_test

import (
	"bytes"
	"encoding/csv"
	"slices"
	"testing"

	csvexp "github.com/andrewloable/go-fastreport/export/csv"
	"github.com/andrewloable/go-fastreport/preview"
)

func TestEscapeFormulas(t *testing.T) {
	in := []string{"=1+1", "+1+1", "-1+1", "@SUM(A1)", "\t=1", "\r=1", "-5", "+5.25", "-1e3", "a=1", "", "'x"}
	escaped := []string{"'=1+1", "'+1+1", "'-1+1", "'@SUM(A1)", "'\t=1", "'\r=1", "-5", "+5.25", "-1e3", "a=1", "", "'x"}

	band := &preview.PreparedBand{Name: "b", Height: 10}
	for i, s := range in {
		band.Objects = append(band.Objects, preview.PreparedObject{Name: "=h", Text: s, Left: float32(i)})
	}
	pp := preview.New()
	pp.AddPage(100, 100, 1)
	_ = pp.AddBand(band)

	export := func(escape, header bool) [][]string {
		exp := csvexp.NewExporter()
		if exp.EscapeFormulas {
			t.Error("EscapeFormulas must be off by default")
		}
		exp.EscapeFormulas = escape
		exp.HeaderRow = header
		var buf bytes.Buffer
		if err := exp.Export(pp, &buf); err != nil {
			t.Fatal(err)
		}
		rows, err := csv.NewReader(&buf).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	for _, header := range []bool{false, true} {
		plain, safe := export(false, header), export(true, header)
		if got := plain[len(plain)-1]; !slices.Equal(got, in) {
			t.Errorf("header %v, default: got %q", header, got)
		}
		if got := safe[len(safe)-1]; !slices.Equal(got, escaped) {
			t.Errorf("header %v, escaped: got %q", header, got)
		}
		if header && (plain[0][0] != "=h" || safe[0][0] != "'=h") {
			t.Errorf("header cells: %q, %q", plain[0][0], safe[0][0])
		}
	}
}
