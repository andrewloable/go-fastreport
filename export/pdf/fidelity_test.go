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
	if q, Q := strings.Count(" "+strings.ReplaceAll(content, "\n", " ")+" ", " q "), strings.Count(" "+strings.ReplaceAll(content, "\n", " ")+" ", " Q "); q != Q {
		t.Errorf("unbalanced q/Q: %d/%d in\n%s", q, Q, content)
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
