package pdf_test

import (
	"fmt"
	"image/color"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/style"
)

// firstContent returns the content stream of the first page of a PDF.
func firstContent(t *testing.T, out string) string {
	t.Helper()
	_, rest, ok := strings.Cut(out, "stream\n")
	if !ok {
		t.Fatal("no stream in PDF")
	}
	content, _, ok := strings.Cut(rest, "\nendstream")
	if !ok {
		t.Fatal("unterminated stream in PDF")
	}
	count := map[string]int{}
	for _, tok := range strings.Fields(content) {
		count[tok]++
	}
	if count["q"] != count["Q"] {
		t.Errorf("unbalanced q/Q: %d/%d in\n%s", count["q"], count["Q"], content)
	}
	return content
}

func objectContent(t *testing.T, obj preview.PreparedObject) string {
	t.Helper()
	return firstContent(t, pdfOK(t, pageWithObjects([]preview.PreparedObject{obj})))
}

func redBorder(width float32) style.Border {
	bl := &style.BorderLine{Color: color.RGBA{R: 255, A: 255}, Width: width}
	return style.Border{Lines: [4]*style.BorderLine{bl, bl, bl, bl}}
}

// The page is 595×842 px = 446.25×631.5 pt.

func TestPDFExporter_Line_Geometry(t *testing.T) {
	cases := []struct {
		name       string
		l, t, w, h float32
		diagonal   bool
		want       string
	}{
		{"diagonal down", 40, 40, 80, 40, true, "30.0000 601.5000 m 90.0000 571.5000 l S"},
		{"diagonal up", 40, 80, 80, -40, true, "30.0000 571.5000 m 90.0000 601.5000 l S"},
		{"diagonal left", 120, 40, -80, 40, true, "90.0000 601.5000 m 30.0000 571.5000 l S"},
		{"horizontal", 40, 40, 80, 4, false, "30.0000 600.0000 m 90.0000 600.0000 l S"},
		{"vertical", 40, 40, 4, 80, false, "31.5000 601.5000 m 31.5000 541.5000 l S"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := objectContent(t, preview.PreparedObject{
				Kind: preview.ObjectTypeLine, LineDiagonal: tc.diagonal,
				Left: tc.l, Top: tc.t, Width: tc.w, Height: tc.h, Border: redBorder(2),
			})
			if !strings.Contains(got, tc.want) {
				t.Errorf("want %q in:\n%s", tc.want, got)
			}
			if !strings.Contains(got, "1.0000 0.0000 0.0000 RG 1.500 w") {
				t.Errorf("line colour/width missing in:\n%s", got)
			}
			if strings.Contains(got, " re") {
				t.Errorf("line drawn as rectangle:\n%s", got)
			}
		})
	}
}

func TestPDFExporter_Shape_Geometry(t *testing.T) {
	cases := []struct {
		kind                   int
		curves, segments, rect int
	}{
		{0, 0, 0, 1}, // rectangle
		{1, 4, 4, 0}, // rounded rectangle
		{2, 4, 0, 0}, // ellipse
		{3, 0, 2, 0}, // triangle
		{4, 0, 3, 0}, // diamond
	}
	for _, tc := range cases {
		t.Run(fmt.Sprint(tc.kind), func(t *testing.T) {
			for _, filled := range []bool{false, true} {
				obj := preview.PreparedObject{
					Kind: preview.ObjectTypeShape, ShapeKind: tc.kind, ShapeCurve: 1,
					Left: 40, Top: 40, Width: 80, Height: 40, Border: redBorder(1),
				}
				paint := " S Q"
				if filled {
					obj.FillColor = color.RGBA{B: 255, A: 255}
					paint = " B Q"
				}
				got := objectContent(t, obj)
				if c, l, re := strings.Count(got, " c "), strings.Count(got, " l "), strings.Count(got, " re "); c != tc.curves || l != tc.segments || re != tc.rect {
					t.Errorf("c=%d l=%d re=%d, want %+v in:\n%s", c, l, re, tc, got)
				}
				if !strings.Contains(got, paint) {
					t.Errorf("want paint operator %q in:\n%s", paint, got)
				}
			}
		})
	}
}

func TestPDFExporter_LineAndShape_NilBorderLines(t *testing.T) {
	for _, kind := range []preview.ObjectType{preview.ObjectTypeLine, preview.ObjectTypeShape} {
		got := objectContent(t, preview.PreparedObject{Kind: kind, ShapeKind: 2, Width: 40, Height: 40})
		if !strings.Contains(got, "0.0000 0.0000 0.0000 RG 0.750 w") {
			t.Errorf("want black 1px default pen in:\n%s", got)
		}
	}
}

// C# ShapeObject.Draw: Curve is in tens of pixels and gives the arc diameter;
// 0 means a quarter of the short side.
func TestPDFExporter_RoundRect_Radius(t *testing.T) {
	for curve, want := range map[float32]string{
		0: "33.7500 601.5000 m", // diameter 10px, radius 3.75pt
		2: "37.5000 601.5000 m", // diameter 20px
		9: "45.0000 601.5000 m", // capped at the short side, 40px
	} {
		got := objectContent(t, preview.PreparedObject{
			Kind: preview.ObjectTypeShape, ShapeKind: 1, ShapeCurve: curve,
			Left: 40, Top: 40, Width: 80, Height: 40,
		})
		if !strings.Contains(got, want) {
			t.Errorf("curve %v: want %q in:\n%s", curve, want, got)
		}
	}
}

func TestPDFExporter_Text_Rotation(t *testing.T) {
	base := preview.PreparedObject{
		Kind: preview.ObjectTypeText, Text: "Rotated", WordWrap: true,
		Font: style.Font{Name: "Arial", Size: 10}, TextColor: color.RGBA{A: 255},
		Left: 40, Top: 40, Width: 40, Height: 120, // centre 60,100 px = 45, 556.5 pt
	}
	for angle, want := range map[int]string{
		90:  "0.000000 -1.000000 1.000000 0.000000 45.0000 556.5000 cm",
		180: "-1.000000 -0.000000 0.000000 -1.000000 45.0000 556.5000 cm",
		270: "-0.000000 1.000000 -1.000000 -0.000000 45.0000 556.5000 cm",
		-90: "-0.000000 1.000000 -1.000000 -0.000000 45.0000 556.5000 cm",
		45:  "0.707107 -0.707107 0.707107 0.707107 45.0000 556.5000 cm",
	} {
		obj := base
		obj.Angle = angle
		if got := objectContent(t, obj); !strings.Contains(got, want) {
			t.Errorf("angle %d: want %q in:\n%s", angle, want, got)
		}
	}
	// 90 and 270 lay the text out along the object's height: this text fits on
	// one line of 120px but not of 40px.
	obj := base
	obj.Text = "one two three"
	if n := strings.Count(objectContent(t, obj), "Tj"); n < 2 {
		t.Fatalf("unrotated text should wrap, got %d lines", n)
	}
	obj.Angle = 90
	if got := objectContent(t, obj); strings.Count(got, "Tj") != 1 {
		t.Errorf("rotated text should be one line:\n%s", got)
	}
	if got := objectContent(t, base); strings.Contains(got, " cm") {
		t.Errorf("unrotated text has a cm:\n%s", got)
	}
}

func TestPDFExporter_Text_UnderlineStrikeout(t *testing.T) {
	for st, want := range map[style.FontStyle]int{
		0:                        0,
		style.FontStyleUnderline: 2,
		style.FontStyleStrikeout: 2,
		style.FontStyleUnderline | style.FontStyleStrikeout: 4,
	} {
		got := objectContent(t, preview.PreparedObject{
			Kind: preview.ObjectTypeText, Text: "first\nsecond",
			Font: style.Font{Name: "Arial", Size: 20, Style: st}, TextColor: color.RGBA{R: 255, A: 255},
			Left: 40, Top: 40, Width: 200, Height: 100,
		})
		if n := strings.Count(got, " re f"); n != want {
			t.Errorf("style %v: %d rects, want %d in:\n%s", st, n, want, got)
		}
		if n := strings.Count(got, " 1.00 re f"); n != want { // 20pt × 0.05
			t.Errorf("style %v: %d rects of 1pt, want %d in:\n%s", st, n, want, got)
		}
	}
}

func TestPDFExporter_Text_PaddingAndClip(t *testing.T) {
	obj := preview.PreparedObject{
		Kind: preview.ObjectTypeText, Text: "text",
		Font: style.Font{Name: "Arial", Size: 10}, TextColor: color.RGBA{A: 255},
		Left: 40, Top: 40, Width: 200, Height: 40, // 30, 571.5, 150 × 30 pt
		PaddingLeft: 20, PaddingTop: 8,
	}
	got := objectContent(t, obj)
	if want := "1 0 0 1 45.0000 585.5000 Tm"; !strings.Contains(got, want) { // 601.5 - 6 - 10
		t.Errorf("want %q in:\n%s", want, got)
	}
	if strings.Contains(got, "W n") {
		t.Errorf("clip without Clip:\n%s", got)
	}
	obj.Clip = true
	obj.Angle = 90 // the clip box is not rotated
	got = objectContent(t, obj)
	if want := "30.0000 571.5000 150.0000 30.0000 re W n"; !strings.Contains(got, want) {
		t.Errorf("want %q in:\n%s", want, got)
	}
}

func TestPDFExporter_Text_BreaksLongWord(t *testing.T) {
	got := objectContent(t, preview.PreparedObject{
		Kind: preview.ObjectTypeText, Text: "a mmmmmmmmmmmmmmmmmmmm b", WordWrap: true,
		Font: style.Font{Name: "Arial", Size: 10}, TextColor: color.RGBA{A: 255},
		Left: 40, Top: 40, Width: 100, Height: 200,
	})
	// 20 m's of 8.33pt do not fit 75pt: 9 + 9 + "mm b", after the line "a".
	if n := strings.Count(got, "Tj"); n != 4 {
		t.Errorf("got %d lines, want 4 in:\n%s", n, got)
	}
}
