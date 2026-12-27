package pdf_test

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/export"
	"github.com/andrewloable/go-fastreport/export/pdf"
	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/style"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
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

// picturePages returns n pages that each show the same blob.
func picturePages(data []byte, n int) *preview.PreparedPages {
	pp := preview.New()
	idx := pp.BlobStore.Add("img", data)
	for i := 0; i < n; i++ {
		pp.AddPage(595, 842, i+1)
		_ = pp.AddBand(&preview.PreparedBand{Name: "b", Height: 50, Objects: []preview.PreparedObject{
			{Kind: preview.ObjectTypePicture, BlobIdx: idx, Width: 40, Height: 40},
		}})
	}
	return pp
}

func TestPDFExporter_Image_AlphaBecomesSMask(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	img.SetNRGBA(0, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 128})
	img.SetNRGBA(1, 0, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	out := pdfOK(t, picturePages(buf.Bytes(), 1))
	if !strings.Contains(out, "/SMask ") || !strings.Contains(out, "/DeviceGray") {
		t.Fatal("transparent PNG has no /SMask")
	}
	var streams []string
	for _, part := range strings.Split(out, "\nstream\n")[1:] {
		zr, err := zlib.NewReader(strings.NewReader(part))
		if err != nil {
			continue // uncompressed content
		}
		data, _ := io.ReadAll(zr)
		streams = append(streams, string(data))
	}
	joined := strings.Join(streams, "|")
	if want := string([]byte{200, 100, 50, 10, 20, 30}); !strings.Contains(joined, want) {
		t.Errorf("colours are not un-premultiplied RGB: %q", streams)
	}
	if want := string([]byte{128, 255}); !strings.Contains(joined, want) {
		t.Errorf("alpha channel missing: %q", streams)
	}

	if out := pdfOK(t, picturePages(buildPNG(2, 2), 1)); strings.Contains(out, "/SMask") {
		t.Error("opaque PNG has an /SMask")
	}
}

func TestPDFExporter_Image_JPEGColorSpace(t *testing.T) {
	var gray bytes.Buffer
	if err := jpeg.Encode(&gray, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	// image/jpeg cannot encode CMYK; the exporter only reads the frame header.
	cmyk := []byte{0xFF, 0xD8,
		0xFF, 0xC0, 0, 20, 8, 0, 8, 0, 8, 4, 1, 0x11, 0, 2, 0x11, 0, 3, 0x11, 0, 4, 0x11, 0,
		0xFF, 0xDA, 0, 2}
	for want, data := range map[string][]byte{
		"/ColorSpace /DeviceRGB":  buildJPEG(8, 8),
		"/ColorSpace /DeviceGray": gray.Bytes(),
		"/ColorSpace /DeviceCMYK": cmyk,
	} {
		out := pdfOK(t, picturePages(data, 1))
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
		if got := strings.Contains(out, "/Decode [ 1 0 1 0 1 0 1 0 ]"); got != (want == "/ColorSpace /DeviceCMYK") {
			t.Errorf("%s: inverted /Decode = %v", want, got)
		}
	}
}

func TestPDFExporter_Image_SharedBetweenPages(t *testing.T) {
	pp := picturePages(buildPNG(4, 4), 3)
	pp.GetPage(0).Watermark = &preview.PreparedWatermark{Enabled: true, ImageBlobIdx: 0}
	exp := pdf.NewExporter()
	for run := 0; run < 2; run++ { // the second run must not reuse objects of the first
		out := pdfOKWith(t, pp, exp)
		if n := strings.Count(out, "/Subtype /Image"); n != 1 {
			t.Errorf("run %d: %d image XObjects, want 1", run, n)
		}
	}
}

// sansHex returns text as the embedded regular sans font encodes it.
func sansHex(text string) string {
	fm := pdf.NewPDFFontManager(pdf.NewWriter())
	return fm.EncodeText(fm.RegisterFont("Arial", false, false), text)
}

func watermarkPage(wm preview.PreparedWatermark) *preview.PreparedPages {
	pp := pageWithObjects([]preview.PreparedObject{{
		Kind: preview.ObjectTypeText, Text: "band", Width: 100, Height: 20,
		Font: style.Font{Name: "Arial", Size: 10}, TextColor: color.RGBA{A: 255},
	}})
	wm.Enabled = true
	wm.ImageBlobIdx = pp.BlobStore.Add("wm", buildPNG(2, 2))
	pp.GetPage(0).Watermark = &wm
	return pp
}

func TestPDFExporter_Watermark_ZOrder(t *testing.T) {
	for _, textOnTop := range []bool{false, true} {
		for _, imageOnTop := range []bool{false, true} {
			got := firstContent(t, pdfOK(t, watermarkPage(preview.PreparedWatermark{
				Text: "mark", ShowTextOnTop: textOnTop, ShowImageOnTop: imageOnTop,
			})))
			band, text, img := strings.Index(got, sansHex("band")), strings.Index(got, sansHex("mark")), strings.Index(got, "/WmIm0 Do")
			if band < 0 || text < 0 || img < 0 {
				t.Fatalf("missing content in:\n%s", got)
			}
			if (text > band) != textOnTop || (img > band) != imageOnTop {
				t.Errorf("textOnTop=%v imageOnTop=%v: band@%d text@%d image@%d", textOnTop, imageOnTop, band, text, img)
			}
		}
	}
}

func TestPDFExporter_Watermark_TextFontAndOpacity(t *testing.T) {
	out := pdfOK(t, watermarkPage(preview.PreparedWatermark{
		Text: "Чернь", Font: style.Font{Name: "Arial", Size: 60},
		TextColor: color.RGBA{R: 128, A: 255}, TextRotation: preview.WatermarkTextRotationVertical,
		ImageTransparency: 0.25,
	}))
	hex := sansHex("Чернь")
	if strings.Contains(hex, "0000") || !strings.Contains(out, hex) {
		t.Errorf("Cyrillic watermark %s not written", hex)
	}
	if _, gs, _ := strings.Cut(out, "/WM1 << "); !strings.HasPrefix(gs, "/Type /ExtGState /ca 1.0000") && !strings.HasPrefix(gs, "/Type /ExtGState /ca 1 ") {
		t.Errorf("opaque text colour is not opaque: %.80q", gs)
	}
	if _, gs, _ := strings.Cut(out, "/WmGs << "); !strings.HasPrefix(gs, "/Type /ExtGState /ca 0.75") {
		t.Errorf("image opacity should be 0.75: %.80q", gs)
	}
	// Vertical runs bottom to top around the page centre (446.25 × 631.5 pt).
	if want := "-0.000000 1.000000 -1.000000 -0.000000 223.1250 315.7500 cm"; !strings.Contains(out, want) {
		t.Errorf("want %q", want)
	}
}

func TestPDFExporter_AddFont(t *testing.T) {
	exp := pdf.NewExporter()
	if err := exp.AddFont("My", false, false, gomono.TTF); err != nil {
		t.Fatal(err)
	}
	if err := exp.AddFont("My", true, false, gomonobold.TTF); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		family string
		style  style.FontStyle
		want   string
	}{
		{"My", 0, "GoMono"},
		{"mY", style.FontStyleBold, "GoMono#2DBold"}, // case-insensitive, exact style; #2D is "-"
		{"My", style.FontStyleItalic, "GoMono"},      // same family, regular
		{"Other", 0, "GoRegular"},                    // built-in fallback
		{"sans", style.FontStyleBold, "GoBold"},      // not confused with a user family
		{"Courier New", 0, "GoMono"},                 // built-in fallback
		{"My Other", style.FontStyleBold, "GoBold"},  // no partial match
	} {
		out := pdfOKWith(t, pageWithObjects([]preview.PreparedObject{{
			Kind: preview.ObjectTypeText, Text: "text", Width: 100, Height: 20,
			Font: style.Font{Name: tc.family, Size: 10, Style: tc.style}, TextColor: color.RGBA{A: 255},
		}}), exp)
		// The descendant CIDFont holds the plain name.
		if !strings.Contains(out, "/BaseFont /"+tc.want+" ") {
			t.Errorf("%s style %v: BaseFont %s not found", tc.family, tc.style, tc.want)
		}
	}
}

func TestPDFExporter_AddFont_Invalid(t *testing.T) {
	exp := pdf.NewExporter()
	otf := append([]byte("OTTO"), gomono.TTF[4:]...) // CFF outlines cannot go in FontFile2
	for name, data := range map[string][]byte{"nil": nil, "garbage": []byte("not a font"), "otf": otf} {
		if err := exp.AddFont("My", false, false, data); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if err := exp.AddFont("", false, false, gomono.TTF); err == nil {
		t.Error("empty family: want an error")
	}
}

// linkedPages returns three pages; page 1 links to targets, one link each.
func linkedPages(targets ...string) *preview.PreparedPages {
	pp := preview.New()
	for i := 0; i < 3; i++ {
		pp.AddPage(595, 842, i+1)
		b := &preview.PreparedBand{Name: "b", Height: 50}
		if i == 0 {
			for _, target := range targets {
				b.Objects = append(b.Objects, preview.PreparedObject{
					Kind: preview.ObjectTypeText, Text: "link", Width: 40, Height: 20,
					Font:          style.Font{Name: "Arial", Size: 10},
					HyperlinkKind: 2, HyperlinkValue: target,
				})
			}
		}
		_ = pp.AddBand(b)
		pp.Outline.Add(fmt.Sprintf("Page %d", i+1), i, 0)
		pp.Outline.LevelUp()
		// Named in reverse order: the name tree must be sorted.
		pp.Bookmarks.Add(&preview.Bookmark{Name: string(rune('C' - i)), PageIdx: i})
	}
	return pp
}

// pageRefs returns the "N 0 R" references of the pages, in order.
func pageRefs(t *testing.T, out string) []string {
	t.Helper()
	m := regexp.MustCompile(`/Kids \[ ((?:\d+ 0 R )*)\]`).FindStringSubmatch(out)
	if m == nil {
		t.Fatal("no /Kids")
	}
	return regexp.MustCompile(`\d+ 0 R`).FindAllString(m[1], -1)
}

// dests returns the page references of all entries matching prefix [ N 0 R /XYZ.
func dests(out, prefix string) []string {
	var refs []string
	for _, m := range regexp.MustCompile(prefix+` \[ (\d+ 0 R) /XYZ`).FindAllStringSubmatch(out, -1) {
		refs = append(refs, m[1])
	}
	return refs
}

func TestPDFExporter_PageLinks(t *testing.T) {
	out := pdfOK(t, linkedPages("2", "3", "1", "4", "x"))
	pages := pageRefs(t, out)
	if got, want := dests(out, "/D"), []string{pages[1], pages[2], pages[0]}; !reflect.DeepEqual(got, want) {
		t.Errorf("link targets %v, want %v", got, want)
	}
	if n := strings.Count(out, "/Subtype /Link"); n != 3 {
		t.Errorf("%d link annotations, want 3 (links to missing pages are dropped)", n)
	}
	// Bookmarks A, B, C are on pages 3, 2, 1.
	if got, want := dests(out, "<FEFF00..>"), []string{pages[2], pages[1], pages[0]}; !reflect.DeepEqual(got, want) {
		t.Errorf("named destinations %v, want %v", got, want)
	}
}

func TestPDFExporter_PageLinks_CustomRange(t *testing.T) {
	exp := pdf.NewExporter()
	exp.PageRange = export.PageRangeCustom
	exp.PageNumbers = "1,3"
	out := pdfOKWith(t, linkedPages("2", "3"), exp)
	pages := pageRefs(t, out)
	if got, want := dests(out, "/D"), []string{pages[1]}; !reflect.DeepEqual(got, want) {
		t.Errorf("link targets %v, want %v", got, want)
	}
	// The outline item "Page 3" points at the second exported page.
	if got, want := dests(out, `0033> /Parent \d+ 0 R /Dest`), []string{pages[1]}; !reflect.DeepEqual(got, want) {
		t.Errorf("outline target of page 3 is %v, want %v", got, want)
	}
	if got, want := dests(out, `/Dest`), []string{pages[0], pages[1]}; !reflect.DeepEqual(got, want) {
		t.Errorf("outline targets %v, want %v", got, want)
	}
	if got, want := dests(out, "<FEFF00..>"), []string{pages[1], pages[0]}; !reflect.DeepEqual(got, want) {
		t.Errorf("named destinations %v, want %v", got, want)
	}

	exp.PageNumbers = "2"
	out = pdfOKWith(t, linkedPages(), exp)
	if got, want := dests(out, "/Dest"), pageRefs(t, out); !reflect.DeepEqual(got, want) {
		t.Errorf("outline targets %v, want only page 2 = %v", got, want)
	}
}
