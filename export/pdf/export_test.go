package pdf_test

import (
	"bytes"
	stdimage "image"
	stdcolor "image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/export"
	"github.com/andrewloable/go-fastreport/export/pdf"
	"github.com/andrewloable/go-fastreport/preview"
)

// buildTestPages creates a PreparedPages with nPages pages, each containing
// the given band names. Each band has a single text PreparedObject whose
// Text is the band name, so it appears in the PDF content stream.
func buildTestPages(nPages int, bandNames []string) *preview.PreparedPages {
	pp := preview.New()
	for i := 0; i < nPages; i++ {
		pp.AddPage(595, 842, i+1)
		for j, name := range bandNames {
			b := &preview.PreparedBand{
				Name:   name,
				Top:    float32(j * 30),
				Height: 30,
			}
			b.Objects = []preview.PreparedObject{
				{
					Name:   name + "Obj",
					Kind:   preview.ObjectTypeText,
					Left:   0,
					Top:    0,
					Width:  200,
					Height: 20,
					Text:   name,
				},
			}
			_ = pp.AddBand(b)
		}
	}
	return pp
}

func TestExporter_BasicPDF(t *testing.T) {
	pp := buildTestPages(1, []string{"PageHeader", "DataBand"})
	exp := pdf.NewExporter()
	var buf bytes.Buffer

	if err := exp.Export(pp, &buf); err != nil {
		t.Fatalf("Export: %v", err)
	}

	out := buf.String()
	if !strings.HasPrefix(out, "%PDF-") {
		prefix := out
		if len(prefix) > 20 {
			prefix = prefix[:20]
		}
		t.Errorf("output does not start with %%PDF-: %q", prefix)
	}
	if !strings.Contains(out, "%EOF") {
		t.Error("output does not contain EOF marker")
	}
}

func TestExporter_EmptyPages(t *testing.T) {
	pp := preview.New()
	exp := pdf.NewExporter()
	var buf bytes.Buffer

	if err := exp.Export(pp, &buf); err != nil {
		t.Fatalf("Export on empty pages: %v", err)
	}
	// No pages → empty or minimal PDF output (just header+EOF).
}

func TestExporter_MultiPage(t *testing.T) {
	pp := buildTestPages(3, []string{"Band1", "Band2"})
	exp := pdf.NewExporter()
	var buf bytes.Buffer

	if err := exp.Export(pp, &buf); err != nil {
		t.Fatalf("Export: %v", err)
	}

	out := buf.String()
	// With embedded TrueType fonts, text is stored as hex glyph IDs rather than
	// literal strings, so we verify structural correctness instead of literal content.
	if !strings.HasPrefix(out, "%PDF-") {
		t.Error("PDF should start with %PDF-")
	}
	if !strings.Contains(out, "%EOF") {
		t.Error("PDF should contain EOF marker")
	}
	// Verify that embedded font objects (Type0 with Identity-H) are present.
	// The Name type encodes '-' as '#2D', so "Identity-H" appears as "Identity#2DH".
	if !strings.Contains(out, "Identity#2DH") {
		t.Error("PDF should contain embedded TrueType font with Identity-H encoding")
	}
	// Verify the font program is embedded, without a /Type (it is not a file
	// attachment).
	if !strings.Contains(out, "/FontFile2 ") || strings.Contains(out, "EmbeddedFile") {
		t.Error("PDF should contain a FontFile2 stream that is not an EmbeddedFile")
	}
}

func TestExporter_PageRangeCustom(t *testing.T) {
	pp := buildTestPages(5, []string{"Band"})
	exp := pdf.NewExporter()
	exp.PageRange = export.PageRangeCustom
	exp.PageNumbers = "2-3"
	var buf bytes.Buffer

	if err := exp.Export(pp, &buf); err != nil {
		t.Fatalf("Export: %v", err)
	}

	out := buf.String()
	// With only 2 pages exported, the PDF should be smaller.
	if len(out) == 0 {
		t.Error("PDF output should not be empty")
	}
}

func TestExporter_NilPages(t *testing.T) {
	exp := pdf.NewExporter()
	var buf bytes.Buffer
	err := exp.Export(nil, &buf)
	if err == nil {
		t.Error("expected error for nil PreparedPages")
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// TestExporter_PictureObject verifies that an ObjectTypePicture with a
// PNG blob in the BlobStore is embedded in the PDF without error.
func TestExporter_PictureObject(t *testing.T) {
	// Build a minimal 4x4 white PNG using Go's image/png encoder.
	pngData := buildPNG(4, 4)

	pp := preview.New()
	pp.AddPage(595, 842, 1)

	blobIdx := pp.BlobStore.Add("img1", pngData)

	b := &preview.PreparedBand{
		Name:   "DataBand",
		Top:    10,
		Height: 100,
	}
	b.Objects = []preview.PreparedObject{
		{
			Name:    "Pic1",
			Kind:    preview.ObjectTypePicture,
			Left:    10,
			Top:     0,
			Width:   100,
			Height:  100,
			BlobIdx: blobIdx,
		},
	}
	_ = pp.AddBand(b)

	exp := pdf.NewExporter()
	var buf bytes.Buffer
	if err := exp.Export(pp, &buf); err != nil {
		t.Fatalf("Export with picture: %v", err)
	}

	out := buf.String()
	if !strings.HasPrefix(out, "%PDF-") {
		t.Error("output does not start with %PDF-")
	}
	// The content stream should contain an image placement operator.
	if !strings.Contains(out, " Do ") && !strings.Contains(out, " Do\n") {
		t.Error("expected 'Do' operator in PDF content stream for image")
	}
}

// buildJPEG creates a w×h solid white JPEG using Go's standard encoder.
func buildJPEG(w, h int) []byte {
	img := stdimage.NewRGBA(stdimage.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, stdcolor.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, nil)
	return buf.Bytes()
}

// buildPNG creates a w×h solid white RGB PNG using Go's standard encoder.
func buildPNG(w, h int) []byte {
	img := stdimage.NewRGBA(stdimage.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, stdcolor.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// ── Watermark ──────────────────────────────────────────────────────────────────

func TestExporter_WatermarkText(t *testing.T) {
	pp := buildTestPages(1, []string{"DataBand"})
	pg := pp.GetPage(0)
	pg.Watermark = &preview.PreparedWatermark{
		Enabled:      true,
		Text:         "CONFIDENTIAL",
		TextRotation: preview.WatermarkTextRotationForwardDiagonal,
		ImageBlobIdx: -1,
	}
	exp := pdf.NewExporter()
	var buf bytes.Buffer
	if err := exp.Export(pp, &buf); err != nil {
		t.Fatalf("Export with text watermark: %v", err)
	}
	if buf.Len() == 0 {
		t.Error("PDF should not be empty")
	}
	// The watermark text should be somewhere in the PDF content stream.
	if !strings.Contains(buf.String(), sansHex("CONFIDENTIAL")) {
		t.Error("PDF should contain watermark text 'CONFIDENTIAL'")
	}
}

func TestExporter_WatermarkImage(t *testing.T) {
	pngBytes := buildPNG(50, 50)
	pp := preview.New()
	pp.AddPage(794, 1123, 1)
	_ = pp.AddBand(&preview.PreparedBand{Name: "DataBand", Top: 0, Height: 40})
	blobIdx := pp.BlobStore.Add("wm", pngBytes)

	pg := pp.GetPage(0)
	pg.Watermark = &preview.PreparedWatermark{
		Enabled:           true,
		ImageBlobIdx:      blobIdx,
		ImageSize:         preview.WatermarkImageSizeCenter,
		ImageTransparency: 0.3,
		ShowImageOnTop:    false,
	}

	exp := pdf.NewExporter()
	var buf bytes.Buffer
	if err := exp.Export(pp, &buf); err != nil {
		t.Fatalf("Export with image watermark: %v", err)
	}
	if buf.Len() == 0 {
		t.Error("PDF should not be empty")
	}
	// XObject reference should appear in the content stream.
	if !strings.Contains(buf.String(), "WmIm") {
		t.Error("PDF should reference the watermark image XObject")
	}
}

func TestExporter_WatermarkImage_Stretch(t *testing.T) {
	pngBytes := buildPNG(100, 100)
	pp := preview.New()
	pp.AddPage(794, 1123, 1)
	_ = pp.AddBand(&preview.PreparedBand{Name: "Band", Top: 0, Height: 40})
	blobIdx := pp.BlobStore.Add("wm", pngBytes)
	pg := pp.GetPage(0)
	pg.Watermark = &preview.PreparedWatermark{
		Enabled:      true,
		ImageBlobIdx: blobIdx,
		ImageSize:    preview.WatermarkImageSizeStretch,
	}
	exp := pdf.NewExporter()
	var buf bytes.Buffer
	if err := exp.Export(pp, &buf); err != nil {
		t.Fatalf("Export: %v", err)
	}
	if buf.Len() == 0 {
		t.Error("PDF should not be empty")
	}
}

// ── Config: ImageDpi / JpegQuality validation (PDFSimpleExport.Config.cs) ─────

// TestExporter_DefaultConfig verifies that NewExporter sets C# default values.
func TestExporter_DefaultConfig(t *testing.T) {
	exp := pdf.NewExporter()
	if exp.ImageDpi != 300 {
		t.Errorf("ImageDpi default = %d, want 300", exp.ImageDpi)
	}
	if exp.JpegQuality != 90 {
		t.Errorf("JpegQuality default = %d, want 90", exp.JpegQuality)
	}
}

// TestExporter_SetImageDpi_Clamp verifies that SetImageDpi clamps to 96–1200.
// Matches C# PDFSimpleExport.ImageDpi setter (PDFSimpleExport.Config.cs lines 39-44).
func TestExporter_SetImageDpi_Clamp(t *testing.T) {
	exp := pdf.NewExporter()

	exp.SetImageDpi(50) // below min → 96
	if exp.ImageDpi != 96 {
		t.Errorf("SetImageDpi(50) = %d, want 96", exp.ImageDpi)
	}

	exp.SetImageDpi(2000) // above max → 1200
	if exp.ImageDpi != 1200 {
		t.Errorf("SetImageDpi(2000) = %d, want 1200", exp.ImageDpi)
	}

	exp.SetImageDpi(150) // valid
	if exp.ImageDpi != 150 {
		t.Errorf("SetImageDpi(150) = %d, want 150", exp.ImageDpi)
	}
}

// TestExporter_SetJpegQuality_Clamp verifies that SetJpegQuality clamps to 10–100.
// Matches C# PDFSimpleExport.JpegQuality setter (PDFSimpleExport.Config.cs lines 54-59).
func TestExporter_SetJpegQuality_Clamp(t *testing.T) {
	exp := pdf.NewExporter()

	exp.SetJpegQuality(5) // below min → 10
	if exp.JpegQuality != 10 {
		t.Errorf("SetJpegQuality(5) = %d, want 10", exp.JpegQuality)
	}

	exp.SetJpegQuality(200) // above max → 100
	if exp.JpegQuality != 100 {
		t.Errorf("SetJpegQuality(200) = %d, want 100", exp.JpegQuality)
	}

	exp.SetJpegQuality(75) // valid
	if exp.JpegQuality != 75 {
		t.Errorf("SetJpegQuality(75) = %d, want 75", exp.JpegQuality)
	}
}

// TestExporter_MetadataInPDF verifies that Author, Title, Subject, Keywords
// values are written into the PDF /Info dictionary.
// Matches C# PDFSimpleExport.Finish() behaviour (PDFSimpleExport.cs).
func TestExporter_MetadataInPDF(t *testing.T) {
	pp := buildTestPages(1, []string{"DataBand"})
	exp := pdf.NewExporter()
	exp.Author = "Test Author"
	exp.Title = "Test Report"
	exp.Subject = "Financial Summary"
	exp.Keywords = "finance sales 2024"

	var buf bytes.Buffer
	if err := exp.Export(pp, &buf); err != nil {
		t.Fatalf("Export: %v", err)
	}
	out := buf.String()
	// The /Info dictionary should reference the metadata.
	// Values are stored as PDF hex strings ("<FEFF...>").
	if !strings.Contains(out, "/Author") {
		t.Error("PDF output missing /Author metadata entry")
	}
	if !strings.Contains(out, "/Title") {
		t.Error("PDF output missing /Title metadata entry")
	}
	if !strings.Contains(out, "/Subject") {
		t.Error("PDF output missing /Subject metadata entry")
	}
	if !strings.Contains(out, "/Keywords") {
		t.Error("PDF output missing /Keywords metadata entry")
	}
	// /Info entry should appear in the PDF trailer section.
	if !strings.Contains(out, "/Info") {
		t.Error("PDF output missing /Info reference in trailer")
	}
}
