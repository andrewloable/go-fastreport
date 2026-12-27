package pdf

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg" // register JPEG decoder
	_ "image/png"  // register PNG decoder
	"io"
	"math"
	"strings"

	"github.com/andrewloable/go-fastreport/export"
	"github.com/andrewloable/go-fastreport/export/pdf/core"
	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/style"
	"github.com/andrewloable/go-fastreport/utils"
)

// Exporter is a PDF export filter.
// It renders each PreparedPage as a PDF page with text, shapes, and images.
//
// Usage:
//
//	exp := pdf.NewExporter()
//	err := exp.Export(preparedPages, outputWriter)
type Exporter struct {
	export.ExportBase
	w       io.Writer
	writer  *Writer
	pages   *Pages
	catalog *Catalog
	curPage *Page
	pp      *preview.PreparedPages // access to blob store for images
	imgIdx  int                    // counter for unique XObject names
	fontMgr *pdfFontManager        // document-level TrueType font embedding
	docInfo *Info                  // /Info dictionary (metadata)

	// UseCMYK controls color space selection.
	// When true, colors are emitted using DeviceCMYK (k/K operators).
	// When false (default), DeviceRGB (rg/RG operators) is used.
	UseCMYK bool

	// sigFields accumulates /Widget annotation references for the /AcroForm.
	sigFields []*core.IndirectObject

	// Document metadata — written to the PDF /Info dictionary in Finish().
	// These match C# PDFSimpleExport.Config.cs properties.

	// ImageDpi controls the bitmap resolution scale for images rendered from
	// the report engine (range 96–1200; default 300, matching C# default).
	// For the Go port, this value is stored for compatibility but images are
	// embedded as-is from the BlobStore without resampling.
	ImageDpi int

	// JpegQuality controls JPEG compression quality (range 10–100; default 90).
	// Stored for compatibility; the Go port embeds JPEG images as-is.
	JpegQuality int

	// Author of the PDF document (/Author info entry).
	Author string

	// Title of the PDF document (/Title info entry).
	Title string

	// Subject of the PDF document (/Subject info entry).
	Subject string

	// Keywords of the PDF document (/Keywords info entry).
	Keywords string
}

// NewExporter creates an Exporter with default settings (all pages).
// ImageDpi defaults to 300, JpegQuality to 90, matching C# PDFSimpleExport defaults.
func NewExporter() *Exporter {
	return &Exporter{
		ExportBase:  export.NewExportBase(),
		ImageDpi:    300,
		JpegQuality: 90,
	}
}

// SetImageDpi sets ImageDpi, clamping to the valid range 96–1200.
// Matches C# PDFSimpleExport.ImageDpi setter (PDFSimpleExport.Config.cs).
func (e *Exporter) SetImageDpi(dpi int) {
	if dpi > 1200 {
		dpi = 1200
	} else if dpi < 96 {
		dpi = 96
	}
	e.ImageDpi = dpi
}

// SetJpegQuality sets JpegQuality, clamping to the valid range 10–100.
// Matches C# PDFSimpleExport.JpegQuality setter (PDFSimpleExport.Config.cs).
func (e *Exporter) SetJpegQuality(q int) {
	if q > 100 {
		q = 100
	} else if q < 10 {
		q = 10
	}
	e.JpegQuality = q
}

// Export writes the PreparedPages as a PDF document to w.
func (e *Exporter) Export(pp *preview.PreparedPages, w io.Writer) error {
	e.w = w
	e.pp = pp
	return e.ExportBase.Export(pp, w, e)
}

// ── Exporter interface implementation ─────────────────────────────────────────

// Start initialises the PDF writer and document structure.
// Matches C# PDFSimpleExport.Start() pipeline order (PDFSimpleExport.cs).
func (e *Exporter) Start() error {
	e.writer = NewWriter()

	// Build catalog → pages tree.
	e.pages = NewPages(e.writer)
	e.catalog = NewCatalog(e.writer, e.pages)

	// Create the /Info metadata dictionary.
	// Populated with Author/Title/Subject/Keywords in Finish().
	e.docInfo = NewInfo(e.writer)

	// Create document-level TrueType font manager.
	e.fontMgr = NewPDFFontManager(e.writer)

	return nil
}

// ExportPageBegin starts a new PDF page.
// Width and height are converted from pixels (96 dpi) to PDF points (72 dpi).
// For unlimited-height pages, the MediaBox expands to fit all band content,
// matching C#'s ExportUtils.GetPageHeight which uses UnlimitedHeightValue.
func (e *Exporter) ExportPageBegin(pg *preview.PreparedPage) error {
	pageW := pg.Width
	pageH := pg.Height

	// Expand page height to fit all content (unlimited-height pages).
	// Mirrors C# ExportUtils.GetPageHeight using UnlimitedHeightValue,
	// and the HTML exporter's maxBottom expansion in ExportPageEnd.
	for _, b := range pg.Bands {
		if bottom := b.Top + b.Height; bottom > pageH {
			pageH = bottom
		}
	}

	widthPt := float64(export.PixelsToPoints(pageW))
	heightPt := float64(export.PixelsToPoints(pageH))
	if widthPt <= 0 {
		widthPt = 595 // A4 width in points
	}
	if heightPt <= 0 {
		heightPt = 842 // A4 height in points
	}
	e.curPage = NewPage(e.writer, e.pages, widthPt, heightPt)
	return nil
}

// ExportBand renders a single band onto the current PDF page.
// It iterates PreparedBand.Objects and renders text objects as PDF text streams.
func (e *Exporter) ExportBand(b *preview.PreparedBand) error {
	if e.curPage == nil {
		return nil
	}
	contents := e.curPage.Contents()

	for _, obj := range b.Objects {
		switch obj.Kind {
		case preview.ObjectTypeText, preview.ObjectTypeHtml, preview.ObjectTypeRTF:
			if obj.Text == "" {
				continue
			}
			if obj.Kind == preview.ObjectTypeRTF {
				// Strip RTF control words — PDF renders plain text only.
				plain := obj
				plain.Text = utils.StripRTF(obj.Text)
				e.renderTextObject(contents, b, plain)
			} else {
				e.renderTextObject(contents, b, obj)
			}
		case preview.ObjectTypeLine:
			e.renderLineObject(contents, b, obj)
		case preview.ObjectTypeShape:
			e.renderShapeObject(contents, b, obj)
		case preview.ObjectTypePicture:
			if obj.IsBarcode && obj.BarcodeModules != nil {
				// Render barcode as PDF vector paths (crisp at any zoom).
				e.renderBarcodeVector(contents, b, obj)
			} else if e.pp != nil && obj.BlobIdx >= 0 {
				e.renderPictureObject(contents, b, obj)
			}
		case preview.ObjectTypePolyLine:
			e.renderPolyPath(contents, b, obj, false)
		case preview.ObjectTypePolygon:
			e.renderPolyPath(contents, b, obj, true)
		case preview.ObjectTypeCheckBox:
			e.renderCheckBoxObject(contents, b, obj)
		case preview.ObjectTypeDigitalSignature:
			e.renderDigitalSignatureField(b, obj)
		}

		// Add hyperlink annotation for any object that carries a hyperlink.
		if obj.HyperlinkKind != 0 && obj.HyperlinkValue != "" {
			e.renderHyperlinkAnnotation(b, obj)
		}
	}
	return nil
}

// renderCheckBoxObject draws a checkbox square and, when checked, a tick mark.
// The checkbox is drawn using PDF path operators at the object's position.
func (e *Exporter) renderCheckBoxObject(c *Contents, b *preview.PreparedBand, obj preview.PreparedObject) {
	objTopPx := b.Top + obj.Top
	xPt := float64(export.PixelsToPoints(obj.Left))
	yPt := e.curPage.Height - float64(export.PixelsToPoints(objTopPx+obj.Height))
	wPt := float64(export.PixelsToPoints(obj.Width))
	hPt := float64(export.PixelsToPoints(obj.Height))

	// Default line width.
	lw := 0.75
	if obj.Border.Lines[0].Width > 0 {
		lw = float64(export.PixelsToPoints(obj.Border.Lines[0].Width))
	}

	// Draw checkbox border rectangle.
	c.WriteString(fmt.Sprintf(
		"q %.3f w %s %.4f %.4f %.4f %.4f re S Q\n",
		lw, e.pdfStrokeColorOp(color.RGBA{A: 255}), xPt, yPt, wPt, hPt,
	))

	if obj.Checked {
		// Draw a tick mark (√) as two line segments inside the box.
		// First leg: bottom-left to lower-middle; second leg: lower-middle to top-right.
		margin := wPt * 0.15
		tickLW := lw * 1.5
		x1 := xPt + margin
		y1 := yPt + hPt*0.45
		x2 := xPt + wPt*0.4
		y2 := yPt + margin
		x3 := xPt + wPt - margin
		y3 := yPt + hPt - margin
		c.WriteString(fmt.Sprintf(
			"q %.3f w %s %.4f %.4f m %.4f %.4f l %.4f %.4f l S Q\n",
			tickLW, e.pdfStrokeColorOp(color.RGBA{A: 255}), x1, y1, x2, y2, x3, y3,
		))
	}
}

// renderTextObject writes PDF operators for a TextObject.
// It renders the fill background, border lines, and multi-line wrapped text.
func (e *Exporter) renderTextObject(c *Contents, b *preview.PreparedBand, obj preview.PreparedObject) {
	objTopPx := b.Top + obj.Top
	xPt := float64(export.PixelsToPoints(obj.Left))
	yPt := e.curPage.Height - float64(export.PixelsToPoints(objTopPx+obj.Height))
	wPt := float64(export.PixelsToPoints(obj.Width))
	hPt := float64(export.PixelsToPoints(obj.Height))

	// Fill background.
	if obj.FillColor.A > 0 {
		e.pdfFillRect(c, xPt, yPt, wPt, hPt, obj.FillColor)
	}

	// Border lines.
	e.pdfDrawBorder(c, xPt, yPt, wPt, hPt, &obj.Border)

	if obj.Text == "" {
		return
	}

	// Font selection.
	font := obj.Font
	if font.Name == "" {
		font = style.DefaultFont()
	}
	if font.Size <= 0 {
		font.Size = style.DefaultFont().Size
	}
	bold := font.Style&style.FontStyleBold != 0
	italic := font.Style&style.FontStyleItalic != 0
	var fontAlias string
	if e.fontMgr != nil {
		fontAlias = e.fontMgr.RegisterFont(font.Name, bold, italic)
	} else {
		fontAlias = pdfFontAlias(font.Name, bold, italic)
	}

	// Object padding applies to the unrotated box, as in C# TextObject.DrawText.
	padL, padT := float64(export.PixelsToPoints(obj.PaddingLeft)), float64(export.PixelsToPoints(obj.PaddingTop))
	padR, padB := float64(export.PixelsToPoints(obj.PaddingRight)), float64(export.PixelsToPoints(obj.PaddingBottom))
	open := "q "
	if obj.Clip {
		open += fmt.Sprintf("%.4f %.4f %.4f %.4f re W n ", xPt, yPt, wPt, hPt)
	}
	if wPt > padL+padR {
		xPt, wPt = xPt+padL, wPt-padL-padR
	}
	if hPt > padT+padB {
		yPt, hPt = yPt+padB, hPt-padT-padB
	}

	// Rotated text is laid out in a box centred on the origin, which the cm
	// operator below turns clockwise around the object's centre. 90° and 270°
	// lay out along the object's height.
	tc := obj.TextColor
	open += e.pdfFillColorOp(tc)
	if angle := ((obj.Angle % 360) + 360) % 360; angle != 0 {
		sin, cos := math.Sincos(float64(angle) * math.Pi / 180)
		open += fmt.Sprintf(" %.6f %.6f %.6f %.6f %.4f %.4f cm",
			cos, -sin, sin, cos, xPt+wPt/2, yPt+hPt/2)
		if angle == 90 || angle == 270 {
			wPt, hPt = hPt, wPt
		}
		xPt, yPt = -wPt/2, -hPt/2
	}

	// Line height: 1.2× font size (in points).
	fontPt := float64(font.Size)
	lineHeight := fontPt * 1.2

	// Split text into lines, respecting word-wrap and hard newlines.
	measureFn := func(text string) float64 {
		return e.measureText(fontAlias, text, fontPt)
	}
	lines := pdfWrapTextFn(obj.Text, wPt, measureFn, obj.WordWrap)
	if len(lines) == 0 {
		return
	}

	totalTextH := float64(len(lines)) * lineHeight

	// Vertical starting position based on VertAlign.
	// PDF y is bottom-up; yPt is the bottom of the object box. The baseline is
	// one font size below the top of a line, which leaves room for descenders
	// inside the (possibly clipped) box.
	var startY float64
	switch obj.VertAlign {
	case 1: // Center
		startY = yPt + (hPt+totalTextH)/2 - fontPt
	case 2: // Bottom
		startY = yPt + totalTextH - fontPt
	default: // Top (0)
		startY = yPt + hPt - fontPt
	}
	// Clamp so first line baseline is inside the box.
	if startY > yPt+hPt-fontPt {
		startY = yPt + hPt - fontPt
	}

	// Write PDF text block.
	// Use Tm (text matrix) for absolute line positioning to avoid Td accumulation.
	c.WriteString(open + "\nBT\n")
	c.WriteString(fmt.Sprintf("/%s %.2f Tf\n", fontAlias, fontPt))

	isEmbedded := strings.HasPrefix(fontAlias, "EF")

	// Underline and strikeout are drawn after ET: paths are not allowed inside
	// a text object.
	type rule struct{ x, y, w float64 }
	var rules []rule

	showText := func(x, y float64, text string) {
		// Tm sets text line matrix: [1 0 0 1 tx ty] = identity with translation.
		str := "(" + pdfEscape(text) + ")"
		if isEmbedded && e.fontMgr != nil {
			str = e.fontMgr.EncodeText(fontAlias, text)
		}
		c.WriteString(fmt.Sprintf("1 0 0 1 %.4f %.4f Tm %s Tj\n", x, y, str))
	}

	for i, line := range lines {
		lineY := startY - float64(i)*lineHeight
		if lineY < yPt-lineHeight { // below the object bottom — stop rendering
			break
		}

		// Horizontal alignment.
		lineX := xPt
		lineW := measureFn(line.text)
		switch obj.HorzAlign {
		case 1: // Center
			lineX = xPt + (wPt-lineW)/2
		case 2: // Right
			lineX = xPt + wPt - lineW
		}
		if lineX < xPt {
			lineX = xPt
		}

		// Justify all but the last line of each paragraph; ForceJustify adds the
		// very last line (C# TextRenderer.AlignLines). Every word is positioned
		// on its own because Tw does not apply to 2-byte (Identity-H) codes.
		justified := false
		if obj.HorzAlign == 3 && (!line.last || obj.ForceJustify && i == len(lines)-1) {
			words := strings.Fields(line.text)
			free := wPt
			for _, w := range words {
				free -= measureFn(w)
			}
			if len(words) > 1 && free > 0 {
				justified = true
				gap := free / float64(len(words)-1)
				wx := xPt
				for j, w := range words {
					next := wx + measureFn(w) + gap
					if j < len(words)-1 {
						w += " " // keeps the space for copy and search
					}
					showText(wx, lineY, w)
					wx = next
				}
				lineW = wPt
			}
		}
		if !justified {
			showText(lineX, lineY, line.text)
		}

		if lineW > 0 {
			if font.Style&style.FontStyleUnderline != 0 {
				rules = append(rules, rule{lineX, lineY - 0.1*fontPt, lineW})
			}
			if font.Style&style.FontStyleStrikeout != 0 {
				rules = append(rules, rule{lineX, lineY + 0.3*fontPt, lineW})
			}
		}
	}
	c.WriteString("ET\n")
	for _, r := range rules {
		e.pdfFillRect(c, r.x, r.y, r.w, 0.05*fontPt, tc)
	}
	c.WriteString("Q\n")
}

// pdfWrapText splits text into lines that fit within maxWidth (in points),
// using a rough character-width estimate (fontPt × 0.6 per character).
// Hard newlines (\n) are always honoured. If wordWrap is false, each paragraph
// is emitted as a single line without breaking.
func pdfWrapText(text string, maxWidth, fontPt float64, wordWrap bool) []string {
	var lines []string
	for _, l := range pdfWrapTextFn(text, maxWidth, func(s string) float64 {
		return pdfEstimateTextWidth(s, fontPt)
	}, wordWrap) {
		lines = append(lines, l.text)
	}
	return lines
}

// pdfLine is one laid-out line of text.
type pdfLine struct {
	text string
	last bool // last line of its paragraph
}

// pdfWrapTextFn is like pdfWrapText but accepts a custom width measurement
// function, enabling accurate glyph-advance-based measurement for embedded fonts.
// Words wider than maxWidth are broken between characters.
func pdfWrapTextFn(text string, maxWidth float64, measureFn func(string) float64, wordWrap bool) []pdfLine {
	// Split on hard newlines first.
	paragraphs := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var lines []pdfLine
	for _, para := range paragraphs {
		if !wordWrap {
			lines = append(lines, pdfLine{para, true})
			continue
		}
		// Word-wrap within this paragraph.
		current := ""
		for _, w := range strings.Fields(para) {
			if current != "" {
				if candidate := current + " " + w; measureFn(candidate) <= maxWidth {
					current = candidate
					continue
				}
				lines = append(lines, pdfLine{current, false})
			}
			// Break a word that is longer than the line.
			for measureFn(w) > maxWidth {
				n, width := len(w), 0.0
				for i, r := range w {
					width += measureFn(string(r))
					if i > 0 && width > maxWidth {
						n = i
						break
					}
				}
				if n == len(w) { // a single character
					break
				}
				lines = append(lines, pdfLine{w[:n], false})
				w = w[n:]
			}
			current = w
		}
		lines = append(lines, pdfLine{current, true})
	}
	return lines
}

// pdfEstimateTextWidth estimates the rendered width of text in points using the
// rough heuristic that the average glyph width is 0.6× the font point size.
func pdfEstimateTextWidth(text string, fontPt float64) float64 {
	return float64(len(text)) * fontPt * 0.6
}

// measureText returns the rendered width of text using either the embedded font
// manager (for EF-prefixed aliases) or the rough heuristic estimator.
func (e *Exporter) measureText(alias, text string, fontPt float64) float64 {
	if strings.HasPrefix(alias, "EF") && e.fontMgr != nil {
		return e.fontMgr.MeasureText(alias, text, fontPt)
	}
	return pdfEstimateTextWidth(text, fontPt)
}

// objectRectPt converts the object's bounds to PDF points. x, y is the
// bottom-left corner; w and h keep the sign of the object's size.
func (e *Exporter) objectRectPt(b *preview.PreparedBand, obj preview.PreparedObject) (x, y, w, h float64) {
	return float64(export.PixelsToPoints(obj.Left)),
		e.curPage.Height - float64(export.PixelsToPoints(b.Top+obj.Top+obj.Height)),
		float64(export.PixelsToPoints(obj.Width)),
		float64(export.PixelsToPoints(obj.Height))
}

// pdfPenOp returns the operators selecting the colour and width of a line or
// shape outline: the left border line, defaulting to a black 1px pen.
func (e *Exporter) pdfPenOp(b *style.Border) string {
	col, width := color.RGBA{A: 255}, float32(1)
	if l := b.Lines[0]; l != nil {
		if l.Color.A > 0 {
			col = l.Color
		}
		if l.Width > 0 {
			width = l.Width
		}
	}
	return fmt.Sprintf("%s %.3f w", e.pdfStrokeColorOp(col), float64(export.PixelsToPoints(width)))
}

// renderLineObject strokes a LineObject. A diagonal line runs from the
// object's Left/Top by its signed Width/Height; other lines run along the
// longer side.
// ponytail: dash styles and line caps are not drawn.
func (e *Exporter) renderLineObject(c *Contents, b *preview.PreparedBand, obj preview.PreparedObject) {
	x, y, w, h := e.objectRectPt(b, obj)
	x1, y1, x2, y2 := x, y+h, x+w, y
	if !obj.LineDiagonal {
		if math.Abs(w) >= math.Abs(h) {
			y1 = y + h/2
			y2 = y1
		} else {
			x1 = x + w/2
			x2 = x1
		}
	}
	c.WriteString(fmt.Sprintf("q %s %.4f %.4f m %.4f %.4f l S Q\n", e.pdfPenOp(&obj.Border), x1, y1, x2, y2))
}

// renderShapeObject fills and outlines a ShapeObject.
// Geometry follows C# ShapeObject.Draw (ShapeObject.cs).
func (e *Exporter) renderShapeObject(c *Contents, b *preview.PreparedBand, obj preview.PreparedObject) {
	x, y, w, h := e.objectRectPt(b, obj)

	// Containers arrive as rectangles too; their border has individual sides.
	if obj.ShapeKind == 0 && obj.Border.VisibleLines != style.BorderLinesNone {
		if obj.FillColor.A > 0 {
			e.pdfFillRect(c, x, y, w, h, obj.FillColor)
		}
		e.pdfDrawBorder(c, x, y, w, h, &obj.Border)
		return
	}

	var path string
	switch obj.ShapeKind {
	case 1: // RoundRectangle: Curve is the arc diameter in tens of pixels
		d := math.Min(w, h)
		if obj.ShapeCurve == 0 {
			d /= 4
		} else {
			d = math.Min(d, float64(export.PixelsToPoints(obj.ShapeCurve*10)))
		}
		path = pdfRoundRectPath(x, y, w, h, d/2, d/2)
	case 2: // Ellipse
		path = pdfRoundRectPath(x, y, w, h, w/2, h/2)
	case 3: // Triangle
		path = fmt.Sprintf("%.4f %.4f m %.4f %.4f l %.4f %.4f l h", x+w/2, y+h, x+w, y, x, y)
	case 4: // Diamond
		path = fmt.Sprintf("%.4f %.4f m %.4f %.4f l %.4f %.4f l %.4f %.4f l h",
			x+w/2, y+h, x+w, y+h/2, x+w/2, y, x, y+h/2)
	default: // Rectangle
		path = fmt.Sprintf("%.4f %.4f %.4f %.4f re", x, y, w, h)
	}

	pen := e.pdfPenOp(&obj.Border)
	if obj.FillColor.A > 0 {
		c.WriteString(fmt.Sprintf("q %s %s %s B Q\n", e.pdfFillColorOp(obj.FillColor), pen, path))
	} else {
		c.WriteString(fmt.Sprintf("q %s %s S Q\n", pen, path))
	}
}

// pdfRoundRectPath returns a closed path for a rectangle whose corners are
// quarter ellipses of radius rx, ry. With rx=w/2 and ry=h/2 it is an ellipse.
func pdfRoundRectPath(x, y, w, h, rx, ry float64) string {
	const k = 0.5523 // Bezier approximation of a quarter circle
	cx, cy := rx*(1-k), ry*(1-k)
	r, t := x+w, y+h
	var sb strings.Builder
	line := func(px, py float64) {
		if rx*2 != w || ry*2 != h { // an ellipse has no straight sides
			fmt.Fprintf(&sb, "%.4f %.4f l ", px, py)
		}
	}
	curve := func(x1, y1, x2, y2, x3, y3 float64) {
		fmt.Fprintf(&sb, "%.4f %.4f %.4f %.4f %.4f %.4f c ", x1, y1, x2, y2, x3, y3)
	}
	fmt.Fprintf(&sb, "%.4f %.4f m ", x+rx, t)
	line(r-rx, t)
	curve(r-cx, t, r, t-cy, r, t-ry)
	line(r, y+ry)
	curve(r, y+cy, r-cx, y, r-rx, y)
	line(x+rx, y)
	curve(x+cx, y, x, y+cy, x, y+ry)
	line(x, t-ry)
	curve(x, t-cy, x+cx, t, x+rx, t)
	sb.WriteString("h")
	return sb.String()
}

// renderPolyPath draws a polyline or polygon path in PDF.
// If closed is true the path is closed and stroked; otherwise it is just stroked.
func (e *Exporter) renderPolyPath(c *Contents, b *preview.PreparedBand, obj preview.PreparedObject, closed bool) {
	if len(obj.Points) < 2 {
		return
	}

	// Origin of the object in PDF coordinates (bottom-left origin, points).
	originXPt := float64(export.PixelsToPoints(obj.Left))
	originYPt := e.curPage.Height - float64(export.PixelsToPoints(b.Top+obj.Top+obj.Height))

	// Line color from the first border line, defaulting to black.
	lc := obj.Border.Lines[0]
	strokeCol := color.RGBA{A: 255} // black
	if lc != nil && lc.Color.A > 0 {
		strokeCol = lc.Color
	}

	heightPt := float64(export.PixelsToPoints(obj.Height))

	// Build the path.  Points are pixel offsets from the object's top-left corner.
	// PDF uses bottom-left origin, so y must be flipped.
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("q %s ", e.pdfStrokeColorOp(strokeCol)))

	for i, pt := range obj.Points {
		pxPt := originXPt + float64(export.PixelsToPoints(pt[0]))
		// pt[1] is down from top of object; flip for PDF.
		pyPt := originYPt + heightPt - float64(export.PixelsToPoints(pt[1]))
		if i == 0 {
			sb.WriteString(fmt.Sprintf("%.4f %.4f m ", pxPt, pyPt))
		} else {
			sb.WriteString(fmt.Sprintf("%.4f %.4f l ", pxPt, pyPt))
		}
	}

	if closed {
		sb.WriteString("h S Q\n")
	} else {
		sb.WriteString("S Q\n")
	}

	c.WriteString(sb.String())
}

// rgbaToCMYK converts an RGBA color to CMYK components in [0,1].
func rgbaToCMYK(col color.RGBA) (c, m, y, k float64) {
	r := float64(col.R) / 255.0
	g := float64(col.G) / 255.0
	b := float64(col.B) / 255.0
	k = 1.0 - math.Max(r, math.Max(g, b))
	if k == 1.0 {
		return 0, 0, 0, 1
	}
	c = (1.0 - r - k) / (1.0 - k)
	m = (1.0 - g - k) / (1.0 - k)
	y = (1.0 - b - k) / (1.0 - k)
	return
}

// pdfFillColorOp returns a PDF fill color operator string ("rg" or "k") for col.
func (e *Exporter) pdfFillColorOp(col color.RGBA) string {
	if e.UseCMYK {
		c, m, y, k := rgbaToCMYK(col)
		return fmt.Sprintf("%.4f %.4f %.4f %.4f k", c, m, y, k)
	}
	r := float64(col.R) / 255.0
	g := float64(col.G) / 255.0
	b := float64(col.B) / 255.0
	return fmt.Sprintf("%.4f %.4f %.4f rg", r, g, b)
}

// pdfStrokeColorOp returns a PDF stroke color operator string ("RG" or "K") for col.
func (e *Exporter) pdfStrokeColorOp(col color.RGBA) string {
	if e.UseCMYK {
		c, m, y, k := rgbaToCMYK(col)
		return fmt.Sprintf("%.4f %.4f %.4f %.4f K", c, m, y, k)
	}
	r := float64(col.R) / 255.0
	g := float64(col.G) / 255.0
	b := float64(col.B) / 255.0
	return fmt.Sprintf("%.4f %.4f %.4f RG", r, g, b)
}

// pdfFillRect draws a filled rectangle using the given color.
func (e *Exporter) pdfFillRect(c *Contents, x, y, w, h float64, col color.RGBA) {
	c.WriteString(fmt.Sprintf("q %s %.2f %.2f %.2f %.2f re f Q\n",
		e.pdfFillColorOp(col), x, y, w, h))
}

// pdfDrawBorder draws the visible border lines of b around the given rectangle.
func (e *Exporter) pdfDrawBorder(c *Contents, x, y, w, h float64, b *style.Border) {
	if b == nil || b.VisibleLines == style.BorderLinesNone {
		return
	}

	type sideInfo struct {
		flag style.BorderLines
		idx  int
		x1, y1, x2, y2 float64
	}
	sides := []sideInfo{
		{style.BorderLinesLeft, int(style.BorderLeft), x, y, x, y + h},
		{style.BorderLinesRight, int(style.BorderRight), x + w, y, x + w, y + h},
		{style.BorderLinesBottom, int(style.BorderBottom), x, y, x + w, y},
		{style.BorderLinesTop, int(style.BorderTop), x, y + h, x + w, y + h},
	}

	for _, s := range sides {
		if b.VisibleLines&s.flag == 0 {
			continue
		}
		line := b.Lines[s.idx]
		if line == nil {
			line = style.NewBorderLine()
		}
		lc := line.Color
		lw := float64(export.PixelsToPoints(line.Width))
		if lw < 0.5 {
			lw = 0.5
		}

		var dashCmd string
		switch line.Style {
		case style.LineStyleDash:
			dashCmd = "[4 2] 0 d "
		case style.LineStyleDot:
			dashCmd = "[1 2] 0 d "
		case style.LineStyleDashDot:
			dashCmd = "[4 2 1 2] 0 d "
		default:
			dashCmd = "[] 0 d " // solid
		}

		c.WriteString(fmt.Sprintf("q %s %.2f w %s%.2f %.2f m %.2f %.2f l S Q\n",
			e.pdfStrokeColorOp(lc), lw, dashCmd, s.x1, s.y1, s.x2, s.y2))
	}

	// Drop shadow.
	if b.Shadow && b.ShadowWidth > 0 {
		sw := float64(export.PixelsToPoints(b.ShadowWidth))
		sc := b.ShadowColor
		c.WriteString(fmt.Sprintf("q %s %.2f %.2f %.2f %.2f re f Q\n",
			e.pdfFillColorOp(sc), x+sw, y-sw, w, h))
	}
}

// renderHyperlinkAnnotation creates a PDF /Annot dictionary with /Subtype /Link
// for the given object and appends it to the current page's /Annots array.
// Supports URL (external) and PageNumber (internal GoTo) hyperlinks.
func (e *Exporter) renderHyperlinkAnnotation(b *preview.PreparedBand, obj preview.PreparedObject) {
	if e.curPage == nil {
		return
	}
	objTopPx := b.Top + obj.Top
	xPt := float64(export.PixelsToPoints(obj.Left))
	yPt := e.curPage.Height - float64(export.PixelsToPoints(objTopPx+obj.Height))
	wPt := float64(export.PixelsToPoints(obj.Width))
	hPt := float64(export.PixelsToPoints(obj.Height))

	// /Rect [llx lly urx ury] in PDF coordinates (bottom-left origin).
	rect := core.NewArray(
		core.NewFloat(xPt),
		core.NewFloat(yPt),
		core.NewFloat(xPt+wPt),
		core.NewFloat(yPt+hPt),
	)

	annotDict := core.NewDictionary()
	annotDict.Add("Type", core.NewName("Annot"))
	annotDict.Add("Subtype", core.NewName("Link"))
	annotDict.Add("Rect", rect)
	annotDict.Add("Border", core.NewArray(core.NewInt(0), core.NewInt(0), core.NewInt(0))) // no border

	const (
		hyperlinkURL        = 1
		hyperlinkPageNumber = 2
		hyperlinkBookmark   = 3
	)

	switch obj.HyperlinkKind {
	case hyperlinkURL:
		// External URI action.
		actionDict := core.NewDictionary()
		actionDict.Add("Type", core.NewName("Action"))
		actionDict.Add("S", core.NewName("URI"))
		actionDict.Add("URI", core.NewString(obj.HyperlinkValue))
		annotDict.Add("A", actionDict)

	case hyperlinkPageNumber:
		// Internal GoTo action — navigate to the Nth page.
		pages := e.pages.PageList()
		pageNo := 0
		for _, c := range obj.HyperlinkValue {
			if c >= '0' && c <= '9' {
				pageNo = pageNo*10 + int(c-'0')
			}
		}
		pageNo-- // convert 1-based to 0-based
		if pageNo >= 0 && pageNo < len(pages) {
			dest := core.NewArray(
				core.NewRef(pages[pageNo].Obj()),
				core.NewName("XYZ"),
				core.NewInt(0),
				core.NewFloat(pages[pageNo].Height),
				core.NewInt(0),
			)
			actionDict := core.NewDictionary()
			actionDict.Add("Type", core.NewName("Action"))
			actionDict.Add("S", core.NewName("GoTo"))
			actionDict.Add("D", dest)
			annotDict.Add("A", actionDict)
		}

	case hyperlinkBookmark:
		// GoTo named destination.
		actionDict := core.NewDictionary()
		actionDict.Add("Type", core.NewName("Action"))
		actionDict.Add("S", core.NewName("GoTo"))
		actionDict.Add("D", core.NewHexString(obj.HyperlinkValue))
		annotDict.Add("A", actionDict)
	}

	e.curPage.AddAnnotation(annotDict)
}

// renderDigitalSignatureField creates a PDF /Widget annotation for a digital
// signature field and registers it with the page /Annots array and the AcroForm
// /Fields array.  The field has /Subtype /Sig and an empty /V (unsigned).
// A minimal appearance stream draws a dashed border around the field area.
func (e *Exporter) renderDigitalSignatureField(b *preview.PreparedBand, obj preview.PreparedObject) {
	if e.curPage == nil || e.writer == nil {
		return
	}

	// Convert field rectangle to PDF coordinates (points, bottom-left origin).
	xPt := float64(export.PixelsToPoints(obj.Left))
	yPt := e.curPage.Height - float64(export.PixelsToPoints(b.Top+obj.Top+obj.Height))
	wPt := float64(export.PixelsToPoints(obj.Width))
	hPt := float64(export.PixelsToPoints(obj.Height))

	// Build the /Widget annotation dictionary.
	rect := core.NewArray(
		core.NewFloat(xPt), core.NewFloat(yPt),
		core.NewFloat(xPt+wPt), core.NewFloat(yPt+hPt),
	)

	// Build a minimal appearance stream that draws a dashed border.
	apContent := fmt.Sprintf(
		"q [2 2] 0 d 0.5 w %.4f %.4f %.4f %.4f re S Q\n",
		0.0, 0.0, wPt, hPt,
	)
	apStream := core.NewStream()
	apStream.Data = []byte(apContent)
	apStreamObj := e.writer.NewObject(apStream)

	// Build appearance /AP dict.
	apDict := core.NewDictionary()
	apDict.Add("N", core.NewRef(apStreamObj))

	// Signature value dict (empty = unsigned field).
	sigValDict := core.NewDictionary()
	sigValDict.Add("Type", core.NewName("Sig"))
	sigValDict.Add("Filter", core.NewName("Adobe.PPKLite"))
	sigValDict.Add("SubFilter", core.NewName("adbe.pkcs7.detached"))

	// The field name: use object name or default.
	fieldName := obj.Name
	if fieldName == "" {
		fieldName = "Signature"
	}

	widgetDict := core.NewDictionary()
	widgetDict.Add("Type", core.NewName("Annot"))
	widgetDict.Add("Subtype", core.NewName("Widget"))
	widgetDict.Add("FT", core.NewName("Sig"))
	widgetDict.Add("Rect", rect)
	widgetDict.Add("T", core.NewHexString(fieldName))
	widgetDict.Add("F", core.NewInt(4)) // Print flag
	widgetDict.Add("AP", apDict)
	widgetDict.Add("V", sigValDict)

	widgetObj := e.writer.NewObject(widgetDict)
	e.curPage.AddAnnotation(widgetDict)
	e.sigFields = append(e.sigFields, widgetObj)
}

// finalizeAcroForm builds the /AcroForm dictionary and registers it in the
// catalog when there are signature fields.  Called from Finish().
func (e *Exporter) finalizeAcroForm() {
	if len(e.sigFields) == 0 || e.catalog == nil {
		return
	}
	fields := core.NewArray()
	for _, f := range e.sigFields {
		fields.Add(core.NewRef(f))
	}
	acroForm := core.NewDictionary()
	acroForm.Add("Fields", fields)
	acroForm.Add("SigFlags", core.NewInt(3)) // 3 = AppendOnly | SignaturesExist
	e.catalog.SetAcroForm(acroForm)
}

// pdfFontAlias selects the pre-registered PDF font alias based on the font
// family name and bold/italic flags. Maps common Windows names to PDF Type1 fonts.
func pdfFontAlias(name string, bold, italic bool) string {
	lower := strings.ToLower(name)
	var family int // 0=Helvetica, 1=Times, 2=Courier
	if strings.Contains(lower, "times") || strings.Contains(lower, "garamond") ||
		strings.Contains(lower, "palatino") || strings.Contains(lower, "georgia") {
		family = 1
	} else if strings.Contains(lower, "courier") || strings.Contains(lower, "consolas") ||
		strings.Contains(lower, "monaco") || strings.Contains(lower, "monospace") {
		family = 2
	}
	switch family {
	case 1: // Times
		switch {
		case bold && italic:
			return "F8"
		case bold:
			return "F6"
		case italic:
			return "F7"
		default:
			return "F5"
		}
	case 2: // Courier
		switch {
		case bold && italic:
			return "F12"
		case bold:
			return "F10"
		case italic:
			return "F11"
		default:
			return "F9"
		}
	default: // Helvetica (Arial and others)
		switch {
		case bold && italic:
			return "F4"
		case bold:
			return "F2"
		case italic:
			return "F3"
		default:
			return "F1"
		}
	}
}

// ExportPageEnd finalises the current PDF page, rendering any watermark.
func (e *Exporter) ExportPageEnd(pg *preview.PreparedPage) error {
	if e.curPage != nil {
		if pg != nil && pg.Watermark != nil && pg.Watermark.Enabled {
			e.renderWatermark(e.curPage.Contents(), pg)
		}
		e.curPage.Contents().Finalize()
		e.curPage = nil
	}
	return nil
}

// renderWatermark draws the watermark (text and/or image) on the PDF page.
// It respects ShowTextOnTop / ShowImageOnTop ordering: items not "on top"
// are emitted first (behind content), items "on top" after (this function is
// called twice from ExportPageEnd — once before content via ExportPageBegin
// and once after via ExportPageEnd using the onTop flag).
func (e *Exporter) renderWatermark(c *Contents, pg *preview.PreparedPage) {
	wm := pg.Watermark
	if wm == nil || !wm.Enabled {
		return
	}
	// Render image watermark (behind text in Z order).
	if wm.ImageBlobIdx >= 0 && e.pp != nil {
		e.renderWatermarkImage(c, pg, wm)
	}
	// Render text watermark on top of image watermark.
	if wm.Text != "" {
		e.renderWatermarkText(c, pg, wm)
	}
}

// renderWatermarkImage embeds a blob-stored image as a full-page (or sized) watermark.
func (e *Exporter) renderWatermarkImage(c *Contents, pg *preview.PreparedPage, wm *preview.PreparedWatermark) {
	data := e.pp.BlobStore.Get(wm.ImageBlobIdx)
	if len(data) == 0 {
		return
	}

	widthPt := float64(export.PixelsToPoints(pg.Width))
	heightPt := float64(export.PixelsToPoints(pg.Height))

	// Decode image to obtain dimensions.
	imgCfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return
	}
	imgW := float64(imgCfg.Width)
	imgH := float64(imgCfg.Height)

	// Build PDF image stream (same as renderPictureObject).
	imgStream := core.NewStream()
	imgStream.Dict.Add("Type", core.NewName("XObject"))
	imgStream.Dict.Add("Subtype", core.NewName("Image"))

	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xD8 {
		imgStream.Compressed = false
		imgStream.Dict.Add("Filter", core.NewName("DCTDecode"))
		imgStream.Data = data
	} else {
		img, _, decErr := image.Decode(bytes.NewReader(data))
		if decErr != nil {
			return
		}
		bounds := img.Bounds()
		rgba := image.NewNRGBA(bounds)
		draw.Draw(rgba, bounds, img, bounds.Min, draw.Src)
		rgb := make([]byte, 0, bounds.Dx()*bounds.Dy()*3)
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				px := rgba.NRGBAAt(x, y)
				rgb = append(rgb, px.R, px.G, px.B)
			}
		}
		imgStream.Compressed = true
		imgStream.Data = rgb
	}
	imgStream.Dict.Add("Width", core.NewInt(int(imgW)))
	imgStream.Dict.Add("Height", core.NewInt(int(imgH)))
	imgStream.Dict.Add("ColorSpace", core.NewName("DeviceRGB"))
	imgStream.Dict.Add("BitsPerComponent", core.NewInt(8))

	xObjRef := e.writer.NewObject(imgStream)
	imgName := fmt.Sprintf("WmIm%d", e.imgIdx)
	e.imgIdx++
	e.curPage.AddXObject(imgName, xObjRef)

	// Transparency.
	opacity := 1.0 - float64(wm.ImageTransparency)
	if opacity < 0 {
		opacity = 0
	}
	gsDict := core.NewDictionary()
	gsDict.Add("Type", core.NewName("ExtGState"))
	gsDict.Add("ca", core.NewFloat(opacity))
	gsDict.Add("CA", core.NewFloat(opacity))
	gsName := fmt.Sprintf("WmGs%d", e.imgIdx)
	e.curPage.AddExtGState(gsName, gsDict)

	// Compute destination rectangle in PDF points (origin bottom-left).
	var dstX, dstY, dstW, dstH float64
	imgPtW := imgW * 72.0 / 96.0 // pixels → points (assuming 96 dpi)
	imgPtH := imgH * 72.0 / 96.0

	switch wm.ImageSize {
	case preview.WatermarkImageSizeStretch:
		dstX, dstY, dstW, dstH = 0, 0, widthPt, heightPt
	case preview.WatermarkImageSizeCenter:
		dstW, dstH = imgPtW, imgPtH
		dstX = (widthPt - dstW) / 2
		dstY = (heightPt - dstH) / 2
	case preview.WatermarkImageSizeZoom:
		scaleX := widthPt / imgPtW
		scaleY := heightPt / imgPtH
		scale := math.Min(scaleX, scaleY)
		dstW, dstH = imgPtW*scale, imgPtH*scale
		dstX = (widthPt - dstW) / 2
		dstY = (heightPt - dstH) / 2
	default: // Normal
		dstW, dstH = imgPtW, imgPtH
		dstX, dstY = 0, heightPt-dstH // top-left
	}

	c.WriteString(fmt.Sprintf("q /%s gs\n", gsName))
	if wm.ImageSize == preview.WatermarkImageSizeTile {
		// Tile: repeat across the page.
		for y := heightPt - imgPtH; y > -imgPtH; y -= imgPtH {
			for x := 0.0; x < widthPt; x += imgPtW {
				c.WriteString(fmt.Sprintf("q %.4f 0 0 %.4f %.4f %.4f cm /%s Do Q\n",
					imgPtW, imgPtH, x, y, imgName))
			}
		}
	} else {
		c.WriteString(fmt.Sprintf("%.4f 0 0 %.4f %.4f %.4f cm /%s Do\n",
			dstW, dstH, dstX, dstY, imgName))
	}
	c.WriteString("Q\n")
}

// renderWatermarkText draws the watermark text (if any) as a centred, semi-transparent
// text string on the PDF page using the cm (current transformation matrix) operator
// to rotate the text diagonally.
func (e *Exporter) renderWatermarkText(c *Contents, pg *preview.PreparedPage, wm *preview.PreparedWatermark) {
	if wm.Text == "" {
		return
	}
	widthPt := float64(export.PixelsToPoints(pg.Width))
	heightPt := float64(export.PixelsToPoints(pg.Height))

	// Rotation angle in radians.
	var angleDeg float64
	switch wm.TextRotation {
	case preview.WatermarkTextRotationVertical:
		angleDeg = 90
	case preview.WatermarkTextRotationForwardDiagonal:
		angleDeg = 45
	case preview.WatermarkTextRotationBackwardDiagonal:
		angleDeg = -45
	default: // Horizontal
		angleDeg = 0
	}
	angleRad := angleDeg * 3.14159265358979 / 180.0
	cos := math.Cos(angleRad)
	sin := math.Sin(angleRad)

	// Font size in points — use the watermark font size directly (already in pt).
	fontSize := float64(wm.Font.Size)
	if fontSize <= 0 {
		fontSize = 60
	}

	// Centre of the page.
	cx := widthPt / 2
	cy := heightPt / 2

	// Encode the watermark text as a PDF string literal (basic ASCII escape).
	escaped := pdfEscape(wm.Text)

	col := wm.TextColor
	// alpha: col.A = 0 → fully opaque; col.A = 255 → invisible.
	// Convert to PDF /ca fill opacity (0.0 = transparent, 1.0 = opaque).
	fillOpacity := 1.0 - float64(col.A)/255.0
	if fillOpacity > 0.9 {
		fillOpacity = 0.3 // default light transparency when no alpha specified
	}

	// Register an ExtGState with the fill opacity (/ca) for this watermark.
	gsDict := core.NewDictionary()
	gsDict.Add("Type", core.NewName("ExtGState"))
	gsDict.Add("ca", core.NewFloat(fillOpacity)) // fill opacity
	gsDict.Add("CA", core.NewFloat(fillOpacity)) // stroke opacity
	e.curPage.AddExtGState("WM1", gsDict)

	// Write PDF operators: rotate+centre transformation, apply ExtGState, draw text.
	c.WriteString("q\n")
	// Set fill colour.
	c.WriteString(fmt.Sprintf("%s\n", e.pdfFillColorOp(col)))
	// Apply rotation matrix centred at (cx, cy).
	c.WriteString(fmt.Sprintf("%.6f %.6f %.6f %.6f %.4f %.4f cm\n",
		cos, sin, -sin, cos, cx, cy))
	// Apply graphics state with proper transparency.
	c.WriteString("/WM1 gs\n")
	// Text block.
	c.WriteString("BT\n")
	c.WriteString(fmt.Sprintf("/F1 %.2f Tf\n", fontSize))
	c.WriteString("0 Tr\n") // Tr 0 = fill (normal rendering mode)
	// Centre the text horizontally (approximate: half the font size * num chars).
	approxW := fontSize * float64(len(wm.Text)) * 0.5
	c.WriteString(fmt.Sprintf("%.4f %.4f Td\n", -approxW/2, -fontSize/2))
	c.WriteString(fmt.Sprintf("(%s) Tj\n", escaped))
	c.WriteString("ET\n")
	c.WriteString("Q\n")
}

// Finish writes the complete PDF document to the output stream.
// Matches C# PDFSimpleExport.Finish() — writes /Info metadata then flushes.
// C# reference: PDFSimpleExport.cs Finish() → pdfWriter.Write(info) → pdfWriter.Finish().
func (e *Exporter) Finish() error {
	if e.writer == nil {
		return nil
	}
	if e.catalog != nil && e.pp != nil {
		e.writeOutlines()
		e.writeNamedDests()
	}
	e.finalizeAcroForm()

	// Populate /Info metadata fields from the exporter config.
	// Matches C# PDFSimpleExport.Finish(): info.Title = Title; info.Author = Author; etc.
	if e.docInfo != nil {
		e.docInfo.SetTitle(e.Title)
		e.docInfo.SetAuthor(e.Author)
		e.docInfo.SetSubject(e.Subject)
		e.docInfo.SetKeywords(e.Keywords)
	}

	// Finalize embedded font objects and register them in every page's /Font dict.
	if e.fontMgr != nil {
		e.fontMgr.Finalize()
		for _, page := range e.pages.PageList() {
			e.fontMgr.AddToPage(page.FontDict())
		}
	}

	return e.writer.Write(e.w)
}

// writeOutlines builds the PDF outline tree from PreparedPages.Outline and
// registers it in the catalog under /Outlines.
func (e *Exporter) writeOutlines() {
	outline := e.pp.Outline
	if outline == nil || len(outline.Root.Children) == 0 {
		return
	}
	pages := e.pages.PageList()

	// Recursive builder — returns the outline item indirect object.
	// We forward-declare buildItem so it can recurse.
	type outlineRef struct {
		obj *core.IndirectObject
	}
	refs := make([]outlineRef, 0)

	var buildItem func(item *preview.OutlineItem, parentRef *core.IndirectObject) *core.IndirectObject
	buildItem = func(item *preview.OutlineItem, parentRef *core.IndirectObject) *core.IndirectObject {
		dict := core.NewDictionary()
		dict.Add("Title", core.NewHexString(item.Text))
		dict.Add("Parent", core.NewRef(parentRef))

		// /Dest [pageRef /XYZ left top zoom]
		if item.PageIdx >= 0 && item.PageIdx < len(pages) {
			pg := pages[item.PageIdx]
			// Y in PDF is bottom-up; convert OffsetY (top-down pixels) to points.
			yPt := pg.Height - float64(export.PixelsToPoints(item.OffsetY))
			dest := core.NewArray(
				core.NewRef(pg.Obj()),
				core.NewName("XYZ"),
				core.NewInt(0),
				core.NewFloat(yPt),
				core.NewInt(0),
			)
			dict.Add("Dest", dest)
		}

		obj := e.writer.NewObject(dict)
		refs = append(refs, outlineRef{obj: obj})

		if len(item.Children) > 0 {
			childObjs := make([]*core.IndirectObject, len(item.Children))
			for i, child := range item.Children {
				childObjs[i] = buildItem(child, obj)
			}
			dict.Add("First", core.NewRef(childObjs[0]))
			dict.Add("Last", core.NewRef(childObjs[len(childObjs)-1]))
			dict.Add("Count", core.NewInt(-len(childObjs))) // negative = collapsed
			// Link siblings.
			for i := range childObjs {
				if i+1 < len(childObjs) {
					// We need to add Next to child dict — but child dicts were
					// already registered. We can add at any time before Write().
					if d, ok := childObjs[i].Value.(*core.Dictionary); ok {
						d.Add("Next", core.NewRef(childObjs[i+1]))
					}
				}
				if i > 0 {
					if d, ok := childObjs[i].Value.(*core.Dictionary); ok {
						d.Add("Prev", core.NewRef(childObjs[i-1]))
					}
				}
			}
		}
		return obj
	}

	// Build root outline dictionary.
	rootDict := core.NewDictionary()
	rootDict.Add("Type", core.NewName("Outlines"))
	rootObj := e.writer.NewObject(rootDict)

	topChildren := outline.Root.Children
	topObjs := make([]*core.IndirectObject, len(topChildren))
	for i, child := range topChildren {
		topObjs[i] = buildItem(child, rootObj)
	}
	if len(topObjs) > 0 {
		rootDict.Add("First", core.NewRef(topObjs[0]))
		rootDict.Add("Last", core.NewRef(topObjs[len(topObjs)-1]))
		rootDict.Add("Count", core.NewInt(len(refs)))
		// Link top-level siblings.
		for i := range topObjs {
			if i+1 < len(topObjs) {
				if d, ok := topObjs[i].Value.(*core.Dictionary); ok {
					d.Add("Next", core.NewRef(topObjs[i+1]))
				}
			}
			if i > 0 {
				if d, ok := topObjs[i].Value.(*core.Dictionary); ok {
					d.Add("Prev", core.NewRef(topObjs[i-1]))
				}
			}
		}
	}

	e.catalog.SetOutlines(rootObj)
}

// writeNamedDests builds the /Names /Dests name tree from PreparedPages.Bookmarks
// and registers it in the catalog.
func (e *Exporter) writeNamedDests() {
	bk := e.pp.Bookmarks
	if bk == nil || bk.Count() == 0 {
		return
	}
	pages := e.pages.PageList()

	// Build a flat /Names array: [(name1) dest1 (name2) dest2 ...]
	namesArr := core.NewArray()
	for _, bookmark := range bk.All() {
		if bookmark.PageIdx < 0 || bookmark.PageIdx >= len(pages) {
			continue
		}
		pg := pages[bookmark.PageIdx]
		yPt := pg.Height - float64(export.PixelsToPoints(bookmark.OffsetY))
		dest := core.NewArray(
			core.NewRef(pg.Obj()),
			core.NewName("XYZ"),
			core.NewInt(0),
			core.NewFloat(yPt),
			core.NewInt(0),
		)
		namesArr.Add(core.NewHexString(bookmark.Name))
		namesArr.Add(dest)
	}

	destsDict := core.NewDictionary()
	destsDict.Add("Names", namesArr)
	destsObj := e.writer.NewObject(destsDict)
	e.catalog.SetNamedDests(destsObj)
}

// renderPictureObject embeds an image from the blob store as a PDF XObject.
// It supports JPEG (embedded directly with /DCTDecode) and any format
// decodable by the Go standard library (converted to raw RGB + /FlateDecode).
func (e *Exporter) renderPictureObject(c *Contents, b *preview.PreparedBand, obj preview.PreparedObject) {
	data := e.pp.BlobStore.Get(obj.BlobIdx)
	if len(data) == 0 {
		return
	}

	// Build the PDF image stream.
	imgStream := core.NewStream()
	imgStream.Dict.Add("Type", core.NewName("XObject"))
	imgStream.Dict.Add("Subtype", core.NewName("Image"))

	var imgW, imgH int

	// Detect JPEG by magic bytes (0xFF 0xD8).
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xD8 {
		// JPEG: embed raw bytes with DCTDecode filter (no re-compression).
		imgStream.Compressed = false
		imgStream.Dict.Add("Filter", core.NewName("DCTDecode"))
		imgStream.Data = data

		// Decode just to get dimensions.
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return
		}
		imgW, imgH = cfg.Width, cfg.Height
	} else {
		// Generic: decode via Go's image package, emit raw 8-bit RGB + FlateDecode.
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return
		}
		bounds := img.Bounds()
		imgW, imgH = bounds.Dx(), bounds.Dy()

		// Convert to NRGBA then extract RGB bytes.
		rgba := image.NewNRGBA(bounds)
		draw.Draw(rgba, bounds, img, bounds.Min, draw.Src)
		rgb := make([]byte, 0, imgW*imgH*3)
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				c4 := rgba.NRGBAAt(x, y)
				rgb = append(rgb, c4.R, c4.G, c4.B)
			}
		}
		imgStream.Compressed = true // FlateDecode via Stream.WriteTo
		imgStream.Data = rgb
	}

	imgStream.Dict.Add("Width", core.NewInt(imgW))
	imgStream.Dict.Add("Height", core.NewInt(imgH))
	imgStream.Dict.Add("ColorSpace", core.NewName("DeviceRGB"))
	imgStream.Dict.Add("BitsPerComponent", core.NewInt(8))

	// Register as an indirect object and add to page resources.
	xObjRef := e.writer.NewObject(imgStream)
	imgName := fmt.Sprintf("Im%d", e.imgIdx)
	e.imgIdx++
	e.curPage.AddXObject(imgName, xObjRef)

	// Emit content stream operators to place the image.
	// PDF coordinate origin is bottom-left; Y increases upward.
	xPt := float64(export.PixelsToPoints(obj.Left))
	yPt := e.curPage.Height - float64(export.PixelsToPoints(b.Top+obj.Top+obj.Height))
	wPt := float64(export.PixelsToPoints(obj.Width))
	hPt := float64(export.PixelsToPoints(obj.Height))

	c.WriteString(fmt.Sprintf(
		"q %.4f 0 0 %.4f %.4f %.4f cm /%s Do Q\n",
		wPt, hPt, xPt, yPt, imgName,
	))
}

// ── helpers ───────────────────────────────────────────────────────────────────

// pdfEscape replaces characters that are special inside a PDF literal string.
func pdfEscape(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '(', ')', '\\':
			out = append(out, '\\', c)
		default:
			if c >= 0x20 && c <= 0x7E {
				out = append(out, c)
			}
		}
	}
	return string(out)
}

// renderBarcodeVector renders a barcode as PDF vector paths (filled rectangles),
// one rectangle per dark module. This produces crisp output at any zoom level,
// unlike raster image embedding which can appear blurry when zoomed.
//
// The module matrix from PreparedObject.BarcodeModules is scaled to fit the
// object's rendered bounds.
func (e *Exporter) renderBarcodeVector(c *Contents, b *preview.PreparedBand, obj preview.PreparedObject) {
	modules := obj.BarcodeModules
	if len(modules) == 0 || len(modules[0]) == 0 {
		return
	}
	rows := len(modules)
	cols := len(modules[0])

	// Convert object bounds from pixels to PDF points (bottom-up coordinates).
	objTopPx := b.Top + obj.Top
	xPt := float64(export.PixelsToPoints(obj.Left))
	yPt := e.curPage.Height - float64(export.PixelsToPoints(objTopPx+obj.Height))
	wPt := float64(export.PixelsToPoints(obj.Width))
	hPt := float64(export.PixelsToPoints(obj.Height))
	if wPt <= 0 || hPt <= 0 {
		return
	}

	// Module size in points.
	modW := wPt / float64(cols)
	modH := hPt / float64(rows)

	// Use the barcode color (default black).
	bc := obj.TextColor
	if bc.A == 0 {
		bc.A = 255 // default opaque black
	}

	c.WriteString(fmt.Sprintf("q %s\n", e.pdfFillColorOp(bc)))
	for row := 0; row < rows; row++ {
		for col := 0; col < cols; col++ {
			if !modules[row][col] {
				continue
			}
			// PDF y is bottom-up: row 0 is at the top of the barcode bounding box.
			mx := xPt + float64(col)*modW
			my := yPt + float64(rows-1-row)*modH
			// Draw filled rectangle for this dark module.
			c.WriteString(fmt.Sprintf("%.4f %.4f %.4f %.4f re f\n", mx, my, modW, modH))
		}
	}
	c.WriteString("Q\n")

}
