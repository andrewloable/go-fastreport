package pdf

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // register JPEG decoder
	_ "image/png"  // register PNG decoder
	"io"
	"math"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/andrewloable/go-fastreport/export"
	imgexp "github.com/andrewloable/go-fastreport/export/image"
	"github.com/andrewloable/go-fastreport/export/pdf/core"
	"github.com/andrewloable/go-fastreport/object"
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
	images  map[int]*pdfImage      // embedded images by blob index
	fills   map[string]*pdfImage   // embedded pictures of fills, by PNG data
	fontMgr *pdfFontManager        // document-level TrueType font embedding
	docInfo *Info                  // /Info dictionary (metadata)

	userFonts map[fontKey][]byte // fonts registered with AddFont

	// UseCMYK controls color space selection.
	// When true, colors are emitted using DeviceCMYK (k/K operators).
	// When false (default), DeviceRGB (rg/RG operators) is used.
	UseCMYK bool

	// sigFields accumulates /Widget annotation references for the /AcroForm.
	sigFields []*core.IndirectObject

	// pageLinks holds page-number links until Finish, when all pages exist.
	pageLinks []pageLink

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
	e.images = nil
	e.fills = nil
	e.sigFields = nil
	e.pageLinks = nil

	// Build catalog → pages tree.
	e.pages = NewPages(e.writer)
	e.catalog = NewCatalog(e.writer, e.pages)

	// Create the /Info metadata dictionary.
	// Populated with Author/Title/Subject/Keywords in Finish().
	e.docInfo = NewInfo(e.writer)

	// Create document-level TrueType font manager.
	e.fontMgr = NewPDFFontManager(e.writer)
	e.fontMgr.userFonts = e.userFonts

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
	e.renderWatermark(e.curPage.Contents(), pg, false)
	return nil
}

// ExportBand renders a single band onto the current PDF page.
// It draws the band's own fill and border, then its objects.
func (e *Exporter) ExportBand(b *preview.PreparedBand) error {
	if e.curPage == nil {
		return nil
	}
	contents := e.curPage.Contents()

	// The same area as the HTML exporter (renderBandBackground).
	if !b.NoBackground {
		back := preview.PreparedObject{
			Left: b.Left, Width: b.Width, Height: b.Height,
			FillColor: b.FillColor, BackgroundCSS: b.BackgroundCSS, Border: b.Border,
		}
		if b.Width <= 0 {
			back.Left, back.Width = 0, float32(e.curPage.Width*96/72)
		}
		if b.BackgroundHeight > 0 {
			back.Height = b.BackgroundHeight
		}
		e.renderTextObject(contents, b, back)
	}

	for _, obj := range b.Objects {
		switch obj.Kind {
		case preview.ObjectTypeText, preview.ObjectTypeHtml, preview.ObjectTypeRTF, preview.ObjectTypeBandBackground:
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
			x, y, w, h := e.objectRectPt(b, obj)
			e.pdfBackground(contents, x, y, w, h, obj.FillColor, obj.BackgroundCSS)
			if obj.IsBarcode && obj.BarcodeModules != nil {
				// Render barcode as PDF vector paths (crisp at any zoom).
				e.renderBarcodeVector(contents, b, obj)
			} else if e.pp != nil && obj.BlobIdx >= 0 {
				e.renderPictureObject(contents, b, obj)
			}
			e.pdfDrawBorder(contents, x, y, w, h, &obj.Border)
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

// pdfPenOp returns the operators selecting the colour, width and dashes of a line
// or shape outline: the left border line, defaulting to a black 1px pen.
func (e *Exporter) pdfPenOp(obj *preview.PreparedObject) string {
	col, width := color.RGBA{A: 255}, float32(1)
	if l := obj.Border.Lines[0]; l != nil {
		if l.Color != (color.RGBA{}) {
			col = l.Color
		}
		if l.Width > 0 {
			width = l.Width
		}
	}
	w := float64(export.PixelsToPoints(width))
	return fmt.Sprintf("%s %.3f w%s", e.pdfStrokeColorOp(col), w, pdfDashOp(penPattern(obj), w))
}

// penPattern returns the dash pattern of a line or shape outline.
func penPattern(obj *preview.PreparedObject) []float32 {
	if len(obj.DashPattern) > 0 {
		return obj.DashPattern
	}
	if l := obj.Border.Lines[0]; l != nil {
		return dashPatterns[l.Style]
	}
	return nil
}

// dashPatterns are the patterns of the GDI+ DashStyle values, in line widths.
var dashPatterns = map[style.LineStyle][]float32{
	style.LineStyleDash:       {3, 1},
	style.LineStyleDot:        {1, 1},
	style.LineStyleDashDot:    {3, 1, 1, 1},
	style.LineStyleDashDotDot: {3, 1, 1, 1, 1, 1},
}

// pdfDashOp returns the operator for a dash pattern in multiples of the line
// width w, or "" for a solid line. Like C#, it uses 1 for values that are not
// positive.
func pdfDashOp(pattern []float32, w float64) string {
	if len(pattern) == 0 {
		return ""
	}
	parts := make([]string, len(pattern))
	for i, v := range pattern {
		if v <= 0 {
			v = 1
		}
		parts[i] = fmt.Sprintf("%.3f", float64(v)*w)
	}
	return " [" + strings.Join(parts, " ") + "] 0 d"
}

// renderLineObject strokes a LineObject. A diagonal line runs from the
// object's Left/Top by its signed Width/Height; other lines run along the
// longer side. Caps follow C# LineObject.Draw.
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
	pen := e.pdfPenOp(&obj)
	scale := 1.0 // the caps grow with the line width
	if l := obj.Border.Lines[0]; l != nil && l.Width > 0 {
		scale = float64(l.Width)
	}
	scale = scale * 72 / 96
	startCap, startInset := pdfLineCap(obj.LineStartCap)
	endCap, endInset := pdfLineCap(obj.LineEndCap)
	if startCap == "" && endCap == "" {
		c.WriteString(fmt.Sprintf("q %s %.4f %.4f m %.4f %.4f l S Q\n", pen, x1, y1, x2, y2))
		return
	}
	length := math.Hypot(x2-x1, y2-y1)
	if length == 0 {
		return
	}
	ux, uy := (x2-x1)/length, (y2-y1)/length // direction of the line
	startInset, endInset = startInset*scale, endInset*scale
	c.WriteString(fmt.Sprintf("q %s %.4f %.4f m %.4f %.4f l S Q\n", pen,
		x1+ux*startInset, y1+uy*startInset, x2-ux*endInset, y2-uy*endInset))
	// drawCap draws a cap whose tip is at px, py and points along dx, dy.
	// The cm scales the cap and its line width of 1.
	drawCap := func(path string, px, py, dx, dy float64) {
		if path != "" {
			c.WriteString(fmt.Sprintf("q %s %.6f %.6f %.6f %.6f %.4f %.4f cm 1 w%s %s S Q\n", pen,
				dy*scale, -dx*scale, dx*scale, dy*scale, px, py, pdfDashOp(penPattern(&obj), 1), path))
		}
	}
	drawCap(startCap, x1, y1, -ux, -uy)
	drawCap(endCap, x2, y2, ux, uy)
}

// pdfLineCap returns the outline of a line cap that ends at the origin and points
// along +y, and how much it shortens the line, in line widths.
// C# ref: CapSettings.GetCustomCapPath.
func pdfLineCap(lc preview.LineCap) (path string, inset float64) {
	w, h := float64(lc.Width), float64(lc.Height)
	if w <= 0 {
		w = 8
	}
	if h <= 0 {
		h = 8
	}
	switch lc.Style {
	case preview.LineCapStyleArrow:
		return fmt.Sprintf("%.4f %.4f m 0 0 l %.4f %.4f l", -w, -h, w, -h), 0
	case preview.LineCapStyleCircle:
		return pdfRoundRectPath(-w/2, -h/2, w, h, w/2, h/2), h / 2
	case preview.LineCapStyleSquare:
		return fmt.Sprintf("%.4f %.4f %.4f %.4f re", -w/2, -h/2, w, h), h / 2
	case preview.LineCapStyleDiamond:
		w, h = w/1.4, h/1.4
		return fmt.Sprintf("0 %.4f m %.4f 0 l 0 %.4f l %.4f 0 l h", -h, -w, h, w), h
	}
	return "", 0
}

// renderShapeObject fills and outlines a ShapeObject.
// Geometry follows C# ShapeObject.Draw (ShapeObject.cs).
func (e *Exporter) renderShapeObject(c *Contents, b *preview.PreparedBand, obj preview.PreparedObject) {
	x, y, w, h := e.objectRectPt(b, obj)

	if obj.NoOutline { // a container or table
		e.pdfBackground(c, x, y, w, h, obj.FillColor, obj.BackgroundCSS)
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

	e.pdfFillAndStroke(c, path, "", x, y, w, h, &obj)
}

// pdfFillAndStroke fills a closed path with the fill of obj and outlines it.
// x, y, w, h is the box that a gradient, hatch or texture covers. rule is "" for
// the non-zero winding rule or "*" for the even-odd rule.
func (e *Exporter) pdfFillAndStroke(c *Contents, path, rule string, x, y, w, h float64, obj *preview.PreparedObject) {
	pen := e.pdfPenOp(obj)
	if _, solid := obj.PolyFill.(*style.SolidFill); !solid && obj.PolyFill != nil {
		// Drawn at 96 dpi, like the engine draws the fills of other objects.
		png := imgexp.RenderFillPNG(obj.PolyFill, int(math.Ceil(w*96/72)), int(math.Ceil(h*96/72)))
		if img := e.embedFill(png); img != nil {
			c.WriteString("q " + path + " W" + rule + " n ")
			e.pdfDrawImage(c, img, x, y, w, h)
			c.WriteString("Q\n")
		}
	} else if obj.FillColor.A > 0 {
		c.WriteString(fmt.Sprintf("q %s %s %s B%s Q\n", e.pdfFillColorOp(obj.FillColor), pen, path, rule))
		return
	}
	c.WriteString(fmt.Sprintf("q %s %s S Q\n", pen, path))
}

// embedFill embeds the PNG picture of a fill, once per document.
func (e *Exporter) embedFill(png []byte) *pdfImage {
	if len(png) == 0 {
		return nil
	}
	if img, ok := e.fills[string(png)]; ok {
		return img
	}
	img := e.newImage(png)
	if e.fills == nil {
		e.fills = make(map[string]*pdfImage)
	}
	e.fills[string(png)] = img
	return img
}

// pdfDrawImage draws img stretched to the given box.
func (e *Exporter) pdfDrawImage(c *Contents, img *pdfImage, x, y, w, h float64) {
	name := fmt.Sprintf("Fi%d", img.obj.Number)
	e.curPage.AddXObject(name, img.obj)
	c.WriteString(fmt.Sprintf("q %.4f 0 0 %.4f %.4f %.4f cm /%s Do Q\n", w, h, x, y, name))
}

// pdfBackground fills a box with a colour and the picture of a gradient, glass or
// texture fill (see export.BackgroundImage).
func (e *Exporter) pdfBackground(c *Contents, x, y, w, h float64, col color.RGBA, css string) {
	if w <= 0 || h <= 0 {
		return
	}
	if col.A > 0 {
		e.pdfFillRect(c, x, y, w, h, col)
	}
	img := e.embedFill(export.BackgroundImage(css))
	if img == nil {
		return
	}
	// The picture has whole pixels: stretch it over the fraction of a pixel that
	// the object may be larger. A larger picture is cropped.
	const px = 72.0 / 96
	iw, ih := float64(img.w)*px, float64(img.h)*px
	if w > iw && w < iw+px {
		iw = w
	}
	if h > ih && h < ih+px {
		ih = h
	}
	c.WriteString(fmt.Sprintf("q %.4f %.4f %.4f %.4f re W n ", x, y, w, h))
	e.pdfDrawImage(c, img, x, y+h-ih, iw, ih)
	c.WriteString("Q\n")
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

// renderPolyPath draws a polyline or a closed, filled polygon.
// C# ref: PolyLineObject.drawPoly, PolygonObject.drawPoly.
func (e *Exporter) renderPolyPath(c *Contents, b *preview.PreparedBand, obj preview.PreparedObject, closed bool) {
	x, y, w, h := e.objectRectPt(b, obj)

	// PathPoints has the curves, Points only the corners. Both are pixel offsets
	// from the object's top-left corner.
	pts := obj.PathPoints
	if len(pts) < 2 {
		pts = nil
		for i, pt := range obj.Points {
			pts = append(pts, [3]float32{pt[0], pt[1], float32(min(i, 1))})
		}
	}
	if len(pts) < 2 {
		return
	}
	var sb strings.Builder
	curve := 0
	for _, pt := range pts {
		fmt.Fprintf(&sb, "%.4f %.4f ", x+float64(export.PixelsToPoints(pt[0])), y+h-float64(export.PixelsToPoints(pt[1])))
		switch int(pt[2]) {
		case 0:
			sb.WriteString("m ")
		case 3: // two control points and the end point of a Bézier curve
			if curve++; curve%3 == 0 {
				sb.WriteString("c ")
			}
		default:
			sb.WriteString("l ")
		}
	}
	if closed {
		e.pdfFillAndStroke(c, sb.String()+"h", "*", x, y, w, h, &obj)
	} else {
		c.WriteString(fmt.Sprintf("q %s %sS Q\n", e.pdfPenOp(&obj), sb.String()))
	}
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

// pdfAlphaOp returns the operator that sets the opacity of fills (key "ca") or
// strokes (key "CA") until the graphics state is restored.
func (e *Exporter) pdfAlphaOp(key string, a uint8) string {
	name := fmt.Sprintf("Gs%s%d", key, a)
	gs := core.NewDictionary()
	gs.Add("Type", core.NewName("ExtGState"))
	gs.Add(key, core.NewFloat(float64(a)/255))
	e.curPage.AddExtGState(name, gs)
	return "/" + name + " gs "
}

// pdfFillColorOp returns a PDF fill color operator string ("rg" or "k") for col.
func (e *Exporter) pdfFillColorOp(col color.RGBA) string {
	alpha := ""
	if col.A < 255 && col != (color.RGBA{}) { // the zero value is an unset colour: black
		alpha = e.pdfAlphaOp("ca", col.A)
	}
	if e.UseCMYK {
		c, m, y, k := rgbaToCMYK(col)
		return alpha + fmt.Sprintf("%.4f %.4f %.4f %.4f k", c, m, y, k)
	}
	r := float64(col.R) / 255.0
	g := float64(col.G) / 255.0
	b := float64(col.B) / 255.0
	return alpha + fmt.Sprintf("%.4f %.4f %.4f rg", r, g, b)
}

// pdfStrokeColorOp returns a PDF stroke color operator string ("RG" or "K") for col.
func (e *Exporter) pdfStrokeColorOp(col color.RGBA) string {
	alpha := ""
	if col.A < 255 && col != (color.RGBA{}) { // the zero value is an unset colour: black
		alpha = e.pdfAlphaOp("CA", col.A)
	}
	if e.UseCMYK {
		c, m, y, k := rgbaToCMYK(col)
		return alpha + fmt.Sprintf("%.4f %.4f %.4f %.4f K", c, m, y, k)
	}
	r := float64(col.R) / 255.0
	g := float64(col.G) / 255.0
	b := float64(col.B) / 255.0
	return alpha + fmt.Sprintf("%.4f %.4f %.4f RG", r, g, b)
}

// pdfFillRect draws a filled rectangle using the given color.
func (e *Exporter) pdfFillRect(c *Contents, x, y, w, h float64, col color.RGBA) {
	c.WriteString(fmt.Sprintf("q %s %.2f %.2f %.2f %.2f re f Q\n",
		e.pdfFillColorOp(col), x, y, w, h))
}

// pdfDrawBorder draws the visible border lines of b around the given rectangle.
func (e *Exporter) pdfDrawBorder(c *Contents, x, y, w, h float64, b *style.Border) {
	if b == nil {
		return
	}

	// Drop shadow: a strip below and one on the right (C# Border.Draw).
	if b.Shadow && b.ShadowWidth > 0 {
		sw := float64(export.PixelsToPoints(b.ShadowWidth))
		e.pdfFillRect(c, x+sw, y-sw, w, sw, b.ShadowColor)
		e.pdfFillRect(c, x+w, y, sw, h-sw, b.ShadowColor)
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

		c.WriteString(fmt.Sprintf("q %s %.2f w%s %.2f %.2f m %.2f %.2f l S Q\n",
			e.pdfStrokeColorOp(lc), lw, pdfDashOp(dashPatterns[line.Style], lw), s.x1, s.y1, s.x2, s.y2))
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
		// External URI action. Like in HTML and SVG, a scheme that can run script
		// makes no link.
		uri := export.SafeURL(obj.HyperlinkValue)
		if uri == "" {
			return
		}
		actionDict := core.NewDictionary()
		actionDict.Add("Type", core.NewName("Action"))
		actionDict.Add("S", core.NewName("URI"))
		actionDict.Add("URI", core.NewString(uri))
		annotDict.Add("A", actionDict)

	case hyperlinkPageNumber:
		// Internal GoTo action — navigate to the Nth page of the report.
		pageNo := 0
		for _, c := range obj.HyperlinkValue {
			if c >= '0' && c <= '9' {
				pageNo = pageNo*10 + int(c-'0')
			}
		}
		// The target may not be written yet: see writePageLinks.
		e.pageLinks = append(e.pageLinks, pageLink{e.curPage, annotDict, pageNo - 1})
		return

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

// pageLink is a link annotation whose target page is not resolved yet.
type pageLink struct {
	page    *Page
	annot   *core.Dictionary
	pageIdx int // zero-based index in the report
}

// exportedPage returns the PDF page for a zero-based report page index, or nil
// if that page is not part of the export.
func (e *Exporter) exportedPage(reportIdx int) *Page {
	pages := e.pages.PageList()
	for i, idx := range e.Pages() {
		if idx == reportIdx && i < len(pages) {
			return pages[i]
		}
	}
	return nil
}

// writePageLinks adds the collected page-number links to their pages. Links to
// pages that are not exported are dropped.
func (e *Exporter) writePageLinks() {
	for _, l := range e.pageLinks {
		target := e.exportedPage(l.pageIdx)
		if target == nil {
			continue
		}
		actionDict := core.NewDictionary()
		actionDict.Add("Type", core.NewName("Action"))
		actionDict.Add("S", core.NewName("GoTo"))
		actionDict.Add("D", core.NewArray(
			core.NewRef(target.Obj()),
			core.NewName("XYZ"),
			core.NewInt(0),
			core.NewFloat(target.Height),
			core.NewInt(0),
		))
		l.annot.Add("A", actionDict)
		l.page.AddAnnotation(l.annot)
	}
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
	apStream.Dict.Add("Type", core.NewName("XObject"))
	apStream.Dict.Add("Subtype", core.NewName("Form"))
	apStream.Dict.Add("BBox", core.NewArray(
		core.NewInt(0), core.NewInt(0), core.NewFloat(wPt), core.NewFloat(hPt)))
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

// ExportPageEnd finalises the current PDF page.
func (e *Exporter) ExportPageEnd(pg *preview.PreparedPage) error {
	if e.curPage != nil {
		e.renderWatermark(e.curPage.Contents(), pg, true)
		e.curPage.Contents().Finalize()
		e.curPage = nil
	}
	return nil
}

// renderWatermark draws the watermark parts (image, then text) whose
// ShowImageOnTop / ShowTextOnTop equals onTop. It is called before the page
// content with false and after it with true.
func (e *Exporter) renderWatermark(c *Contents, pg *preview.PreparedPage, onTop bool) {
	if pg == nil || pg.Watermark == nil || !pg.Watermark.Enabled {
		return
	}
	wm := pg.Watermark
	if wm.ImageBlobIdx >= 0 && e.pp != nil && wm.ShowImageOnTop == onTop {
		e.renderWatermarkImage(c, pg, wm)
	}
	if wm.Text != "" && wm.ShowTextOnTop == onTop {
		e.renderWatermarkText(c, pg, wm)
	}
}

// renderWatermarkImage embeds a blob-stored image as a full-page (or sized) watermark.
func (e *Exporter) renderWatermarkImage(c *Contents, pg *preview.PreparedPage, wm *preview.PreparedWatermark) {
	img := e.embedImage(wm.ImageBlobIdx)
	if img == nil {
		return
	}

	widthPt := float64(export.PixelsToPoints(pg.Width))
	heightPt := float64(export.PixelsToPoints(pg.Height))

	imgW, imgH := float64(img.w), float64(img.h)
	imgName := fmt.Sprintf("WmIm%d", wm.ImageBlobIdx)
	e.curPage.AddXObject(imgName, img.obj)

	// Transparency.
	opacity := 1.0 - float64(wm.ImageTransparency)
	if opacity < 0 {
		opacity = 0
	}
	gsDict := core.NewDictionary()
	gsDict.Add("Type", core.NewName("ExtGState"))
	gsDict.Add("ca", core.NewFloat(opacity))
	gsDict.Add("CA", core.NewFloat(opacity))
	gsName := "WmGs"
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

// renderWatermarkText draws the watermark text centred on the page. Like C#
// Watermark.DrawText it is a rotated, centred text object the size of the page.
func (e *Exporter) renderWatermarkText(c *Contents, pg *preview.PreparedPage, wm *preview.PreparedWatermark) {
	if wm.Text == "" {
		return
	}

	// Clockwise angle; the diagonals follow the page's diagonal.
	diagonal := int(math.Atan(float64(pg.Height)/float64(pg.Width)) * 180 / math.Pi)
	var angle int
	switch wm.TextRotation {
	case preview.WatermarkTextRotationVertical:
		angle = 270
	case preview.WatermarkTextRotationForwardDiagonal:
		angle = 360 - diagonal
	case preview.WatermarkTextRotationBackwardDiagonal:
		angle = diagonal
	}

	font := wm.Font
	if font.Size <= 0 {
		font.Size = 60
	}

	opacity := float64(wm.TextColor.A) / 255
	gsDict := core.NewDictionary()
	gsDict.Add("Type", core.NewName("ExtGState"))
	gsDict.Add("ca", core.NewFloat(opacity)) // fill opacity
	gsDict.Add("CA", core.NewFloat(opacity)) // stroke opacity
	e.curPage.AddExtGState("WM1", gsDict)

	c.WriteString("q /WM1 gs\n")
	// The box is three pages wide and high around the page centre, so that text
	// longer than the page width stays centred.
	e.renderTextObject(c, &preview.PreparedBand{}, preview.PreparedObject{
		Kind: preview.ObjectTypeText,
		Left: -pg.Width, Top: -pg.Height, Width: 3 * pg.Width, Height: 3 * pg.Height,
		Angle: angle, Text: wm.Text, Font: font, TextColor: wm.TextColor,
		HorzAlign: 1, VertAlign: 1,
	})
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
		e.writePageLinks()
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
		if pg := e.exportedPage(item.PageIdx); pg != nil {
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

	// Build a flat /Names array: [(name1) dest1 (name2) dest2 ...]
	// A name tree must be sorted: readers search it.
	sorted := slices.Clone(bk.All())
	slices.SortStableFunc(sorted, func(a, b *preview.Bookmark) int {
		// Order of the UTF-16 strings that are written.
		return slices.Compare(utf16.Encode([]rune(a.Name)), utf16.Encode([]rune(b.Name)))
	})
	namesArr := core.NewArray()
	for _, bookmark := range sorted {
		pg := e.exportedPage(bookmark.PageIdx)
		if pg == nil {
			continue
		}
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

// pdfImage is an image XObject with its pixel size.
type pdfImage struct {
	obj  *core.IndirectObject
	w, h int
}

// embedImage returns the image XObject for a blob, writing it to the document
// on first use. It returns nil when the blob is missing or not decodable.
func (e *Exporter) embedImage(blobIdx int) *pdfImage {
	if img, ok := e.images[blobIdx]; ok {
		return img
	}
	img := e.newImage(e.pp.BlobStore.Get(blobIdx))
	if img == nil {
		return nil
	}
	if e.images == nil {
		e.images = make(map[int]*pdfImage)
	}
	e.images[blobIdx] = img
	return img
}

// newImage writes an image XObject, or returns nil when data is not decodable.
//
// JPEG data is embedded as-is with /DCTDecode. Any other format the Go standard
// library decodes becomes raw 8-bit RGB, with an /SMask if it has transparency.
func (e *Exporter) newImage(data []byte) *pdfImage {
	if len(data) == 0 {
		return nil
	}

	newStream := func(w, h int, colorSpace string) *core.Stream {
		s := core.NewStream() // FlateDecode via Stream.WriteTo
		s.Dict.Add("Type", core.NewName("XObject"))
		s.Dict.Add("Subtype", core.NewName("Image"))
		s.Dict.Add("Width", core.NewInt(w))
		s.Dict.Add("Height", core.NewInt(h))
		s.Dict.Add("ColorSpace", core.NewName(colorSpace))
		s.Dict.Add("BitsPerComponent", core.NewInt(8))
		return s
	}

	var stream *core.Stream
	var w, h int
	// Detect JPEG by magic bytes (0xFF 0xD8).
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xD8 {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil
		}
		w, h = cfg.Width, cfg.Height
		switch cfg.ColorModel {
		case color.GrayModel:
			stream = newStream(w, h, "DeviceGray")
		case color.CMYKModel:
			stream = newStream(w, h, "DeviceCMYK")
			// Adobe writes CMYK JPEGs inverted.
			decode := core.NewArray()
			for i := 0; i < 4; i++ {
				decode.Add(core.NewInt(1))
				decode.Add(core.NewInt(0))
			}
			stream.Dict.Add("Decode", decode)
		default:
			stream = newStream(w, h, "DeviceRGB")
		}
		stream.Compressed = false
		stream.Dict.Add("Filter", core.NewName("DCTDecode"))
		stream.Data = data
	} else {
		src, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil
		}
		bounds := src.Bounds()
		w, h = bounds.Dx(), bounds.Dy()
		rgb := make([]byte, 0, w*h*3)
		alpha := make([]byte, 0, w*h)
		opaque := true
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				px := color.NRGBAModel.Convert(src.At(x, y)).(color.NRGBA)
				rgb = append(rgb, px.R, px.G, px.B)
				alpha = append(alpha, px.A)
				opaque = opaque && px.A == 255
			}
		}
		stream = newStream(w, h, "DeviceRGB")
		stream.Data = rgb
		if !opaque {
			mask := newStream(w, h, "DeviceGray")
			mask.Data = alpha
			stream.Dict.Add("SMask", core.NewRef(e.writer.NewObject(mask)))
		}
	}

	return &pdfImage{obj: e.writer.NewObject(stream), w: w, h: h}
}

// renderPictureObject places an image from the blob store on the page, scaled and
// rotated as in C# PictureObjectBase.GetImageAngleTransform.
func (e *Exporter) renderPictureObject(c *Contents, b *preview.PreparedBand, obj preview.PreparedObject) {
	img := e.embedImage(obj.BlobIdx)
	x, y, w, h := e.objectRectPt(b, obj)
	if img == nil || w <= 0 || h <= 0 {
		return
	}
	imgName := fmt.Sprintf("Im%d", obj.BlobIdx)
	e.curPage.AddXObject(imgName, img.obj)

	// The corners of the image, relative to the top left corner of the object with
	// y downwards as in C#, but in points.
	type point struct{ x, y float64 }
	angle := ((obj.PictureAngle % 360) + 360) % 360
	sin, cos := math.Sincos(float64(angle) * math.Pi / 180)
	offset := func(p point, dx, dy float64) point { // p moved by the rotated vector dx, dy
		return point{p.x + dx*cos - dy*sin, p.y + dx*sin + dy*cos}
	}
	onEdge := func(angle int) point { // C# MovePointOnAngle
		a := float64(angle%90) / 90
		switch angle % 360 / 90 {
		case 0:
			return point{a * w, 0}
		case 1:
			return point{w, a * h}
		case 2:
			return point{w - a*w, h}
		}
		return point{0, h - a*h}
	}
	iw, ih := float64(img.w)*72/96, float64(img.h)*72/96
	var upperLeft, upperRight, lowerLeft point
	mode := object.SizeMode(obj.PictureSizeMode)
	if obj.IsBarcode {
		mode = object.SizeModeStretchImage // drawn for the size of the object
	}
	switch mode {
	case object.SizeModeStretchImage:
		upperLeft, upperRight, lowerLeft = onEdge(angle), onEdge(angle+90), onEdge(angle+270)
	case object.SizeModeNormal:
		upperLeft = onEdge(angle)
		upperRight, lowerLeft = offset(upperLeft, iw, 0), offset(upperLeft, 0, ih)
	default: // CenterImage, AutoSize, Zoom
		if mode != object.SizeModeCenterImage {
			scale := min(w/(math.Abs(iw*cos)+math.Abs(ih*sin)), h/(math.Abs(iw*sin)+math.Abs(ih*cos)))
			iw, ih = iw*scale, ih*scale
		}
		upperLeft = offset(point{w / 2, h / 2}, -iw/2, -ih/2)
		upperRight, lowerLeft = offset(upperLeft, iw, 0), offset(upperLeft, 0, ih)
	}

	// The image fills the unit square, whose origin is its lower left corner.
	c.WriteString(fmt.Sprintf(
		"q %.4f %.4f %.4f %.4f re W n %.4f %.4f %.4f %.4f %.4f %.4f cm /%s Do Q\n",
		x, y, w, h,
		upperRight.x-upperLeft.x, upperLeft.y-upperRight.y,
		upperLeft.x-lowerLeft.x, lowerLeft.y-upperLeft.y,
		x+lowerLeft.x, y+h-lowerLeft.y, imgName,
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
