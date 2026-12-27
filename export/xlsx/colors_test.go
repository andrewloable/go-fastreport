package xlsx_test

import (
	"archive/zip"
	"bytes"
	"image/color"
	"io"
	"regexp"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/export/xlsx"
	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/style"
)

func stylesXML(t *testing.T, objs ...preview.PreparedObject) string {
	t.Helper()
	pp := preview.New()
	pp.AddPage(400, 400, 1)
	_ = pp.AddBand(&preview.PreparedBand{Height: 100, Objects: objs})
	var buf bytes.Buffer
	if err := xlsx.NewExporter().Export(pp, &buf); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	f, err := zr.Open("xl/styles.xml")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestXLSXColors(t *testing.T) {
	border := func(c color.RGBA, width float32) style.Border {
		b := *style.NewBorder()
		b.VisibleLines = style.BorderLinesLeft
		b.Lines[style.BorderLeft] = &style.BorderLine{Color: c, Width: width}
		b.Lines[style.BorderTop] = nil
		return b
	}
	red := color.RGBA{R: 255, A: 255}
	blue := color.RGBA{B: 255, A: 255}
	green := color.RGBA{G: 128, A: 255}
	xml := stylesXML(t,
		preview.PreparedObject{Text: "a", TextColor: red, FillColor: color.RGBA{R: 255, G: 255, A: 255}, Border: border(blue, 1)},
		// Same but for the border: must not reuse the cached style.
		preview.PreparedObject{Text: "b", Left: 50, TextColor: red, FillColor: color.RGBA{R: 255, G: 255, A: 255}, Border: border(green, 3)},
		preview.PreparedObject{Text: "c", Left: 90, Border: style.Border{VisibleLines: style.BorderLinesAll}},
		// Black fill and no fill are different styles.
		preview.PreparedObject{Text: "d", Left: 130, TextColor: red},
		preview.PreparedObject{Text: "e", Left: 170, TextColor: red, FillColor: color.RGBA{A: 255}},
	)
	for _, want := range []string{
		`rgb="FFFF0000"`, `rgb="FFFFFF00"`, `<fgColor rgb="FF000000">`,
		`<left style="thin"><color rgb="FF0000FF">`, `<left style="thick"><color rgb="FF008000">`,
		`<top style="thin"><color rgb="FF000000">`,
	} {
		if !strings.Contains(xml, want) {
			t.Errorf("styles.xml misses %s", want)
		}
	}
	for _, m := range regexp.MustCompile(`rgb="([^"]*)"`).FindAllStringSubmatch(xml, -1) {
		if len(m[1]) != 8 {
			t.Errorf("color %q does not have 8 digits", m[1])
		}
	}
}
