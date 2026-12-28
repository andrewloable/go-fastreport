package export

import (
	"reflect"
	"testing"

	"github.com/andrewloable/go-fastreport/preview"
)

// The box is 18.9 px (5 mm) wide, where C# insets the symbol by 4 px and uses a
// 1.6 px pen; here it is twice as large.
func TestCheckBoxSymbol(t *testing.T) {
	type p = [2]float32
	const lo, hi, mid = 8, 29.8, 18.9
	for _, c := range []struct {
		checked   bool
		on, off   int
		want      [][]p
		wantSolid bool
	}{
		{true, 0, 0, [][]p{{{8, 18.9}, {16.72, 27.62}, {29.8, 10.18}}}, false},
		{true, 1, 0, [][]p{{{lo, lo}, {hi, hi}}, {{lo, hi}, {hi, lo}}}, false},
		{true, 2, 0, [][]p{{{lo, mid}, {hi, mid}}, {{mid, lo}, {mid, hi}}}, false},
		{true, 3, 0, [][]p{{{lo, lo}, {hi, lo}, {hi, hi}, {lo, hi}}}, true},
		{false, 1, 0, nil, false},
		{false, 0, 1, [][]p{{{lo, lo}, {hi, hi}}, {{lo, hi}, {hi, lo}}}, false},
		{false, 0, 2, [][]p{{{lo, mid}, {hi, mid}}}, false},
		{false, 0, 3, [][]p{{{lo, hi}, {hi, lo}}}, false},
		{false, 0, 4, [][]p{{{lo, lo}, {hi, hi}}}, false},
	} {
		got := NewCheckBoxSymbol(&preview.PreparedObject{Width: 37.8, Height: 37.8, Checked: c.checked, CheckedSymbol: c.on, UncheckedSymbol: c.off, CheckWidthRatio: 1})
		round := func(v float32) float32 { return float32(int(v*100+0.5)) / 100 }
		for _, line := range got.Lines {
			for i := range line {
				line[i] = p{round(line[i][0]), round(line[i][1])}
			}
		}
		if !reflect.DeepEqual(got.Lines, c.want) || got.Filled != c.wantSolid || round(got.Width) != 3.2 {
			t.Errorf("checked %v, symbols %d %d: %+v, want %v", c.checked, c.on, c.off, got, c.want)
		}
	}
}
