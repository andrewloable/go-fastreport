package pdf_test

import (
	"bytes"
	"encoding/base64"
	"image/color"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/export/pdf"
	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/style"
)

// The page is 595×842 px = 446.25×631.5 pt.

func wantAll(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in:\n%s", want, got)
		}
	}
}

func fillCSS(w, h int) string {
	return "background: url('data:image/Png;base64," + base64.StdEncoding.EncodeToString(buildPNG(w, h)) + "') no-repeat !important;"
}

func gradient() style.Fill {
	return &style.LinearGradientFill{StartColor: color.RGBA{R: 255, A: 255}, EndColor: color.RGBA{B: 255, A: 255}}
}

func TestPDFExporter_HyperlinkScheme(t *testing.T) {
	for url, want := range map[string]bool{"https://example.com": true, "page.html": true, "javascript:alert(1)": false, " java\tscript:x": false, "data:text/html,x": false} {
		out := pdfOK(t, pageWithObjects([]preview.PreparedObject{{Kind: preview.ObjectTypeText, Text: "x", Width: 40, Height: 20, HyperlinkKind: 1, HyperlinkValue: url}}))
		if got := strings.Contains(out, "/Subtype /Link"); got != want {
			t.Errorf("%q: link = %v, want %v", url, got, want)
		}
	}
}

func TestPDFExporter_BackgroundPicture(t *testing.T) {
	// Cropped to the object: the picture is 60 px wide, the object 40.
	want := "q 30.0000 586.5000 30.0000 15.0000 re W n q 45.0000 0 0 15.0000 30.0000 586.5000 cm /Fi"
	for _, kind := range []preview.ObjectType{preview.ObjectTypeText, preview.ObjectTypePicture, preview.ObjectTypeBandBackground} {
		wantAll(t, objectContent(t, preview.PreparedObject{Kind: kind, BlobIdx: -1, Left: 40, Top: 40, Width: 40, Height: 20, BackgroundCSS: fillCSS(60, 20)}), want)
	}
	pp := preview.New()
	pp.AddPage(595, 842, 1)
	for top := range 2 {
		_ = pp.AddBand(&preview.PreparedBand{Left: 40, Top: 40 + 20*float32(top), Width: 40, Height: 20, BackgroundCSS: fillCSS(60, 20), FillColor: color.RGBA{G: 255, A: 255}})
	}
	out := pdfOK(t, pp)
	wantAll(t, out, want, "0.0000 1.0000 0.0000 rg 30.00 586.50 30.00 15.00 re f")
	if n := strings.Count(out, "/Subtype /Image"); n != 1 {
		t.Errorf("%d images for two equal fills, want 1", n)
	}
	objectContent(t, preview.PreparedObject{Width: 9, Height: 9, BackgroundCSS: "background: url('data:image/Png;base64,AAAA')"}) // must not panic
}

func TestPDFExporter_ShapeGradient(t *testing.T) {
	got := objectContent(t, preview.PreparedObject{Kind: preview.ObjectTypeShape, ShapeKind: 2, Left: 40, Top: 40, Width: 40, Height: 20, PolyFill: gradient()})
	wantAll(t, got, "h W n q 30.0000 0 0 15.0000 30.0000 586.5000 cm /Fi", "h S Q")
}

func TestPDFExporter_NoOutline(t *testing.T) {
	obj := preview.PreparedObject{Kind: preview.ObjectTypeShape, Width: 40, Height: 40, NoOutline: true}
	if got := objectContent(t, obj); strings.Contains(got, "S") {
		t.Errorf("container without border has an outline:\n%s", got)
	}
	obj.Border = redBorder(1)
	obj.Border.VisibleLines = style.BorderLinesLeft
	if got := objectContent(t, obj); strings.Count(got, " l S") != 1 {
		t.Errorf("want one border line:\n%s", got)
	}
}

func TestPDFExporter_BorderShadowAndDash(t *testing.T) {
	b := redBorder(2)
	b.VisibleLines = style.BorderLinesTop
	b.Lines[style.BorderTop].Style = style.LineStyleDashDot
	b.Shadow, b.ShadowWidth, b.ShadowColor = true, 4, color.RGBA{A: 255}
	got := objectContent(t, preview.PreparedObject{Left: 40, Top: 40, Width: 40, Height: 20, Border: b})
	wantAll(t, got, "33.00 583.50 30.00 3.00 re f", "60.00 586.50 3.00 12.00 re f", "[4.500 1.500 1.500 1.500] 0 d")
}

func TestPDFExporter_PartialAlpha(t *testing.T) {
	half := color.RGBA{R: 255, A: 51}
	b := redBorder(1)
	for _, l := range b.Lines {
		l.Color = half
	}
	out := pdfOK(t, pageWithObjects([]preview.PreparedObject{
		{Kind: preview.ObjectTypeShape, Width: 40, Height: 40, FillColor: half, Border: b},
		{Text: "a", Width: 40, Height: 40, TextColor: half},
	}))
	wantAll(t, out, "/Gsca51 << /Type /ExtGState /ca 0.2", "/GsCA51 << /Type /ExtGState /CA 0.2",
		"q /Gsca51 gs 1.0000 0.0000 0.0000 rg /GsCA51 gs 1.0000 0.0000 0.0000 RG", "q /Gsca51 gs 1.0000 0.0000 0.0000 rg\nBT")
}

func TestPDFExporter_HtmlTags(t *testing.T) {
	obj := preview.PreparedObject{
		Text: `one <b>two</b> <font color="#ff0000">three</font> <u>four</u> x<sup>2</sup>`, TextRenderType: 1,
		Font: style.Font{Name: "Arial", Size: 10}, TextColor: color.RGBA{A: 255}, Width: 300, Height: 40, WordWrap: true,
	}
	for _, htmlObject := range []bool{false, true} {
		if htmlObject {
			obj.Kind, obj.TextRenderType = preview.ObjectTypeHtml, 0
		}
		got := objectContent(t, obj)
		wantAll(t, got, sansHex("one "), "/EF1 10.00 Tf", "1.0000 0.0000 0.0000 rg\n", sansHex("three"), "/EF0 6.00 Tf", sansHex("2"))
		if strings.Contains(got, strings.Trim(sansHex("<"), "<>")) {
			t.Errorf("tags are printed:\n%s", got)
		}
		if n := strings.Count(got, " re f"); n != 1 {
			t.Errorf("%d rectangles, want 1 underline", n)
		}
	}
	// Wrapping goes on across a change of style, and every line keeps its styles.
	obj.Width = 60
	if got := objectContent(t, obj); !strings.Contains(got, " 609.5000 Tm") || !strings.Contains(got, " 597.5000 Tm") {
		t.Errorf("not wrapped:\n%s", got)
	}
}

func TestPDFExporter_Underlines(t *testing.T) {
	obj := preview.PreparedObject{Text: "a", Left: 40, Top: 40, Width: 40, Height: 50, Font: style.Font{Name: "Arial", Size: 10}, Underlines: true, Border: redBorder(1)}
	got := objectContent(t, obj) // 37.5pt high, 12pt pitch
	wantAll(t, got, "30.0000 588.7500 m 60.0000 588.7500 l S", "30.0000 576.7500 m")
	if n := strings.Count(got, " l S"); n != 3 {
		t.Errorf("%d lines, want 3", n)
	}
	obj.Angle = 90
	if strings.Contains(objectContent(t, obj), " l S") {
		t.Error("rotated text has underlines")
	}
}

func TestPDFExporter_LineCapsAndDashes(t *testing.T) {
	line := preview.PreparedObject{Kind: preview.ObjectTypeLine, LineDiagonal: true, Left: 40, Top: 40, Width: 80, Border: redBorder(2)}
	line.LineStartCap = preview.LineCap{Style: preview.LineCapStyleCircle, Width: 8, Height: 8}
	line.LineEndCap = preview.LineCap{Style: preview.LineCapStyleArrow, Width: 8, Height: 8}
	// The circle (radius 4 line widths = 6pt) shortens the line; the arrow points right.
	wantAll(t, objectContent(t, line), "36.0000 601.5000 m 90.0000 601.5000 l S",
		"0.000000 -1.500000 1.500000 0.000000 90.0000 601.5000 cm 1 w -8.0000 -8.0000 m 0 0 l 8.0000 -8.0000 l S")

	line.LineStartCap, line.LineEndCap = preview.LineCap{}, preview.LineCap{}
	line.Border.Lines[0].Style = style.LineStyleDash
	wantAll(t, objectContent(t, line), "1.500 w [4.500 1.500] 0 d")
	line.DashPattern = []float32{2, 0}
	wantAll(t, objectContent(t, line), "1.500 w [3.000 1.500] 0 d")
}

func TestPDFExporter_PolygonFillAndCurves(t *testing.T) {
	obj := preview.PreparedObject{
		Kind: preview.ObjectTypePolygon, Left: 40, Top: 40, Width: 40, Height: 40, Border: redBorder(2), FillColor: color.RGBA{B: 255, A: 255},
		PathPoints: [][3]float32{{0, 0, 0}, {40, 0, 1}, {40, 20, 3}, {20, 40, 3}, {0, 40, 3}},
	}
	wantAll(t, objectContent(t, obj), "0.0000 0.0000 1.0000 rg", "1.500 w", "30.0000 601.5000 m 60.0000 601.5000 l 60.0000 586.5000 45.0000 571.5000 30.0000 571.5000 c h B* Q")
	obj.PolyFill = gradient()
	wantAll(t, objectContent(t, obj), "c h W* n q 30.0000 0 0 30.0000 30.0000 571.5000 cm /Fi", "c h S Q")
}

func TestPDFExporter_PictureSizeModeAndAngle(t *testing.T) {
	pp := func(mode, angle int) *preview.PreparedPages {
		pp := picturePages(buildPNG(20, 10), 1) // 15 × 7.5 pt in a box of 30 × 30 pt
		obj := &pp.GetPage(0).Bands[0].Objects[0]
		obj.PictureSizeMode, obj.PictureAngle = mode, angle
		return pp
	}
	for _, tc := range []struct {
		mode, angle int
		want        string
	}{
		{0, 0, "15.0000 0.0000 0.0000 7.5000 0.0000 624.0000 cm"},     // Normal: top left
		{1, 0, "30.0000 0.0000 0.0000 30.0000 0.0000 601.5000 cm"},    // Stretch
		{3, 0, "15.0000 0.0000 0.0000 7.5000 7.5000 612.7500 cm"},     // Center
		{4, 0, "30.0000 0.0000 0.0000 15.0000 0.0000 609.0000 cm"},    // Zoom
		{4, 90, "0.0000 -30.0000 15.0000 0.0000 7.5000 631.5000 cm"},  // clockwise
		{1, 180, "-30.0000 -0.0000 0.0000 -30.0000 30.0000 631.5000"}, // upside down
		{0, 270, "-0.0000 15.0000 -7.5000 -0.0000 7.5000 601.5000 cm"},
	} {
		got := firstContent(t, pdfOK(t, pp(tc.mode, tc.angle)))
		if !strings.Contains(strings.ReplaceAll(got, "-0.0000", "0.0000"), strings.ReplaceAll(tc.want, "-0.0000", "0.0000")) {
			t.Errorf("mode %d angle %d: want %q in:\n%s", tc.mode, tc.angle, tc.want, got)
		}
	}
}

func TestPDFExporter_SignatureAppearanceIsForm(t *testing.T) {
	var buf bytes.Buffer
	if err := pdf.NewExporter().Export(pageWithObjects([]preview.PreparedObject{{Kind: preview.ObjectTypeDigitalSignature, Width: 40, Height: 20}}), &buf); err != nil {
		t.Fatal(err)
	}
	wantAll(t, buf.String(), "/Type /XObject /Subtype /Form /BBox [ 0 0 30")
}

func TestPDFExporter_CheckBoxSymbols(t *testing.T) {
	obj := preview.PreparedObject{Kind: preview.ObjectTypeCheckBox, Width: 20, Height: 20}
	if got := objectContent(t, obj); strings.Contains(got, " S") || strings.Contains(got, " re") {
		t.Errorf("unchecked box without symbol and border draws:\n%s", got)
	}
	obj.Checked, obj.CheckedSymbol, obj.CheckColor = true, 1, color.RGBA{R: 255, A: 255}
	got := objectContent(t, obj)
	if strings.Count(got, "1.0000 0.0000 0.0000 RG") != 2 || strings.Count(got, " S Q") != 2 || strings.Contains(got, " re") {
		t.Errorf("want two red lines and no box:\n%s", got)
	}
	obj.CheckedSymbol = 3
	obj.FillColor = color.RGBA{G: 255, A: 255}
	obj.Border = redBorder(1)
	obj.Border.VisibleLines = style.BorderLinesAll
	got = objectContent(t, obj)
	wantAll(t, got, "0.0000 1.0000 0.0000 rg", " f Q")
	if n := strings.Count(got, " S Q"); n != 4 {
		t.Errorf("%d border lines, want 4:\n%s", n, got)
	}
}
