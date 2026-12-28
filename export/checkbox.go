package export

import (
	"image/color"

	"github.com/andrewloable/go-fastreport/preview"
)

// CheckBoxSymbol is the symbol of a check box, in pixels from the top left corner
// of the object. Only the symbol is drawn: C# draws no box around it.
type CheckBoxSymbol struct {
	Lines  [][][2]float32 // polylines, or the outline of the area to fill
	Filled bool
	Width  float32 // of the pen
	Color  color.RGBA
}

// NewCheckBoxSymbol returns the symbol that obj shows in its state.
// C# ref: CheckBoxObject.cs DrawCheck, line 205.
func NewCheckBoxSymbol(obj *preview.PreparedObject) CheckBoxSymbol {
	type point = [2]float32
	s := CheckBoxSymbol{Color: obj.CheckColor}
	if s.Color.A == 0 {
		s.Color = color.RGBA{A: 255}
	}
	const fiveMM = 18.9
	ratio := obj.Width / fiveMM
	s.Width = 1.6 * ratio
	if obj.CheckWidthRatio > 0 {
		s.Width *= obj.CheckWidthRatio
	}
	l, t := 4*ratio, 4*ratio
	r, b := obj.Width-l, obj.Height-t
	midX, midY := (l+r)/2, (t+b)/2
	slash, backSlash := []point{{l, b}, {r, t}}, []point{{l, t}, {r, b}}
	minus := []point{{l, midY}, {r, midY}}
	if obj.Checked {
		switch obj.CheckedSymbol {
		case 0: // check
			s.Lines = [][]point{{{l, midY}, {l + (r-l)*0.4, b - (b-t)*0.1}, {r, t + (b-t)*0.1}}}
		case 1: // cross
			s.Lines = [][]point{backSlash, slash}
		case 2: // plus
			s.Lines = [][]point{minus, {{midX, t}, {midX, b}}}
		case 3: // fill
			s.Lines, s.Filled = [][]point{{{l, t}, {r, t}, {r, b}, {l, b}}}, true
		}
		return s
	}
	switch obj.UncheckedSymbol {
	case 1: // cross
		s.Lines = [][]point{backSlash, slash}
	case 2:
		s.Lines = [][]point{minus}
	case 3:
		s.Lines = [][]point{slash}
	case 4:
		s.Lines = [][]point{backSlash}
	}
	return s
}
