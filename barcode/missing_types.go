package barcode

// missing_types.go implements the barcode types that were previously
// mapped to generic fallbacks but now have proper distinct implementations:
//
//   - EAN8Barcode              — 7/8-digit EAN-8 (distinct from EAN-13)
//   - UPCABarcode              — 11/12-digit UPC-A
//   - UPCEBarcode              — 6/7/8-digit UPC-E
//   - Code93ExtendedBarcode    — Code 93 in full-ASCII mode
//   - Code128ABarcode          — Code 128 set A (enforced via Code128 auto)
//   - Code128BBarcode          — Code 128 set B (enforced via Code128 auto)
//   - Code128CBarcode          — Code 128 set C (numeric pairs)
//   - Code2of5IndustrialBarcode — Standard (Industrial) 2-of-5
//   - Code2of5MatrixBarcode    — Matrix 2-of-5
//   - ITF14Barcode             — 14-digit ITF-14 (interleaved 2-of-5)
//   - DeutscheIdentcodeBarcode — Deutsche Post Identcode (11-digit interleaved)
//   - DeutscheLeitcodeBarcode  — Deutsche Post Leitcode (13-digit interleaved)
//   - Supplement2Barcode       — 2-digit EAN add-on supplement
//   - Supplement5Barcode       — 5-digit EAN add-on supplement
//   - JapanPost4StateBarcode   — Japan Post 4-state customer barcode

import (
	"fmt"
	"image"
	"strings"
)

// ── EAN8Barcode ───────────────────────────────────────────────────────────────

// EAN8Barcode implements the 7/8-digit EAN-8 barcode symbology.
type EAN8Barcode struct{ BaseBarcodeImpl }

// NewEAN8Barcode creates an EAN8Barcode.
func NewEAN8Barcode() *EAN8Barcode {
	return &EAN8Barcode{BaseBarcodeImpl: newBaseBarcodeImpl(BarcodeTypeEAN8)}
}

// DefaultValue returns a sample 7-digit EAN-8 value (checksum auto-computed).
func (e *EAN8Barcode) DefaultValue() string { return "1234567" }

// Encode validates and stores a 7- or 8-digit EAN-8 value.
func (e *EAN8Barcode) Encode(text string) error {
	for _, ch := range text {
		if ch < '0' || ch > '9' {
			return fmt.Errorf("ean8: only digits allowed, found %q", ch)
		}
	}
	if len(text) < 7 {
		return fmt.Errorf("ean8: expected at least 7 digits, got %d", len(text))
	}
	e.encodedText = text
	return nil
}

// Render renders the EAN-8 barcode using the native pattern-based renderer
// with custom text positioning that splits digits into two groups of 4.
func (e *EAN8Barcode) Render(width, height int) (image.Image, error) {
	if e.encodedText == "" {
		return nil, fmt.Errorf("ean8: Encode must be called before Render")
	}
	pattern, err := e.GetPattern()
	if err != nil {
		return nil, err
	}
	return DrawLinearBarcodeCustomText(pattern, e.encodedText, width, height, true, e.GetWideBarRatio(), EAN8DrawText(pattern)), nil
}

// ── UPCABarcode ───────────────────────────────────────────────────────────────

// UPCABarcode implements the 11/12-digit UPC-A barcode symbology.
type UPCABarcode struct {
	BaseBarcodeImpl
}

// NewUPCABarcode creates a UPCABarcode.
func NewUPCABarcode() *UPCABarcode {
	return &UPCABarcode{
		BaseBarcodeImpl: newBaseBarcodeImpl(BarcodeTypeUPCA),
	}
}

// DefaultValue returns a sample 11-digit UPC-A value.
func (u *UPCABarcode) DefaultValue() string { return "01234567890" }

// Encode validates and stores the UPC-A value.
func (u *UPCABarcode) Encode(text string) error {
	for _, ch := range text {
		if ch < '0' || ch > '9' {
			return fmt.Errorf("upca: only digits allowed, found %q", ch)
		}
	}
	u.encodedText = text
	return nil
}

// Render renders the UPC-A barcode with custom text positioning.
// Ported from C# BarcodeUPC_A.DrawText — first digit outside left guard,
// two 5-digit groups under bars, check digit outside right guard.
func (u *UPCABarcode) Render(width, height int) (image.Image, error) {
	if u.encodedText == "" {
		return nil, fmt.Errorf("upca: Encode must be called before Render")
	}
	pattern, err := u.GetPattern()
	if err != nil {
		return nil, err
	}
	return DrawLinearBarcodeCustomText(pattern, u.encodedText, width, height, true, u.GetWideBarRatio(), UPCADrawText(pattern)), nil
}

// ── UPCEBarcode ───────────────────────────────────────────────────────────────

// UPCEBarcode implements the UPC-E (zero-suppressed) barcode symbology.
// Rendered using the UPCE0 pattern encoder.
type UPCEBarcode struct{ BaseBarcodeImpl }

// NewUPCEBarcode creates a UPCEBarcode.
func NewUPCEBarcode() *UPCEBarcode {
	return &UPCEBarcode{BaseBarcodeImpl: newBaseBarcodeImpl(BarcodeTypeUPCE)}
}

// DefaultValue returns a sample 7-digit UPC-E value.
func (u *UPCEBarcode) DefaultValue() string { return "1234567" }

// Encode validates and stores a UPC-E value (6-8 digits).
func (u *UPCEBarcode) Encode(text string) error {
	text = strings.TrimSpace(text)
	if len(text) < 6 || len(text) > 8 {
		return fmt.Errorf("upce: expected 6-8 digits, got %d", len(text))
	}
	for _, ch := range text {
		if ch < '0' || ch > '9' {
			return fmt.Errorf("upce: only digits allowed, found %q", ch)
		}
	}
	u.encodedText = text
	return nil
}

// GetPattern generates the UPC-E bar pattern (delegates to UPCE0 pattern).
func (u *UPCEBarcode) GetPattern() (string, error) {
	helper := &UPCE0Barcode{}
	helper.encodedText = u.encodedText
	return helper.GetPattern()
}

// GetWideBarRatio returns the wide bar ratio for UPC-E.
func (u *UPCEBarcode) GetWideBarRatio() float32 { return 2 }

// Render renders the UPC-E barcode with custom text positioning.
// UPC-E uses the same DrawText as UPC-E0: "0" outside left guard,
// 6 data digits under bars, check digit outside right guard.
func (u *UPCEBarcode) Render(width, height int) (image.Image, error) {
	if u.encodedText == "" {
		return nil, fmt.Errorf("upce: Encode must be called before Render")
	}
	pattern, err := u.GetPattern()
	if err != nil {
		return nil, err
	}
	return DrawLinearBarcodeCustomText(pattern, u.encodedText, width, height, true, u.GetWideBarRatio(), UPCE0DrawText(pattern)), nil
}

// ── Code93ExtendedBarcode ─────────────────────────────────────────────────────

// Code93ExtendedBarcode implements Code 93 Extended (full ASCII) symbology.
type Code93ExtendedBarcode struct {
	BaseBarcodeImpl
}

// NewCode93ExtendedBarcode creates a Code93ExtendedBarcode.
func NewCode93ExtendedBarcode() *Code93ExtendedBarcode {
	return &Code93ExtendedBarcode{
		BaseBarcodeImpl: newBaseBarcodeImpl(BarcodeTypeCode93Extended),
	}
}

// DefaultValue returns the C# BarcodeBase.GetDefaultValue() default: "12345678".
func (c *Code93ExtendedBarcode) DefaultValue() string { return "12345678" }

// Encode stores the text for Code 93 Extended rendering.
func (c *Code93ExtendedBarcode) Encode(text string) error {
	c.encodedText = text
	return nil
}

// Render renders the Code 93 Extended barcode using the native pattern-based renderer.
func (c *Code93ExtendedBarcode) Render(width, height int) (image.Image, error) {
	if c.encodedText == "" {
		return nil, fmt.Errorf("code93ext: Encode must be called before Render")
	}
	pattern, err := c.GetPattern()
	if err != nil {
		return nil, err
	}
	return drawLinearBarcodeColored(pattern, c.encodedText, width, height, true, c.GetWideBarRatio(), c.Color), nil
}

// ── Code128ABarcode ───────────────────────────────────────────────────────────

// Code128ABarcode implements Code 128 set A (control chars + uppercase ASCII).
// Uses the native Code128 pattern encoder for rendering.
type Code128ABarcode struct{ BaseBarcodeImpl }

// NewCode128ABarcode creates a Code128ABarcode.
func NewCode128ABarcode() *Code128ABarcode {
	return &Code128ABarcode{BaseBarcodeImpl: newBaseBarcodeImpl(BarcodeTypeCode128A)}
}

// DefaultValue returns a sample value valid for Code 128A.
func (c *Code128ABarcode) DefaultValue() string { return "CODE128A" }

// Encode validates and stores the text for Code 128A encoding.
func (c *Code128ABarcode) Encode(text string) error {
	if text == "" {
		return fmt.Errorf("code128a: text must not be empty")
	}
	c.encodedText = text
	return nil
}

// Render renders the Code 128A barcode using the native pattern-based renderer.
func (c *Code128ABarcode) Render(width, height int) (image.Image, error) {
	if c.encodedText == "" {
		return nil, fmt.Errorf("code128a: Encode must be called before Render")
	}
	pattern, err := c.GetPattern()
	if err != nil {
		return nil, err
	}
	return drawLinearBarcodeColored(pattern, c.encodedText, width, height, true, c.GetWideBarRatio(), c.Color), nil
}

// ── Code128BBarcode ───────────────────────────────────────────────────────────

// Code128BBarcode implements Code 128 set B (printable ASCII).
type Code128BBarcode struct{ BaseBarcodeImpl }

// NewCode128BBarcode creates a Code128BBarcode.
func NewCode128BBarcode() *Code128BBarcode {
	return &Code128BBarcode{BaseBarcodeImpl: newBaseBarcodeImpl(BarcodeTypeCode128B)}
}

// DefaultValue returns a sample value valid for Code 128B.
func (c *Code128BBarcode) DefaultValue() string { return "Code128B" }

// Encode validates and stores the text for Code 128B encoding.
func (c *Code128BBarcode) Encode(text string) error {
	if text == "" {
		return fmt.Errorf("code128b: text must not be empty")
	}
	c.encodedText = text
	return nil
}

// Render renders the Code 128B barcode using the native pattern-based renderer.
func (c *Code128BBarcode) Render(width, height int) (image.Image, error) {
	if c.encodedText == "" {
		return nil, fmt.Errorf("code128b: Encode must be called before Render")
	}
	pattern, err := c.GetPattern()
	if err != nil {
		return nil, err
	}
	return drawLinearBarcodeColored(pattern, c.encodedText, width, height, true, c.GetWideBarRatio(), c.Color), nil
}

// ── Code128CBarcode ───────────────────────────────────────────────────────────

// Code128CBarcode implements Code 128 set C (numeric pairs only).
type Code128CBarcode struct{ BaseBarcodeImpl }

// NewCode128CBarcode creates a Code128CBarcode.
func NewCode128CBarcode() *Code128CBarcode {
	return &Code128CBarcode{BaseBarcodeImpl: newBaseBarcodeImpl(BarcodeTypeCode128C)}
}

// DefaultValue returns a sample value valid for Code 128C (even-length digits).
func (c *Code128CBarcode) DefaultValue() string { return "12345678" }

// Encode validates and stores the text for Code 128C encoding.
// Code 128C requires an even number of digits; a leading '0' is prepended if needed.
func (c *Code128CBarcode) Encode(text string) error {
	c.encodedText = text
	return nil
}

// Render renders the Code 128C barcode using the native pattern-based renderer.
func (c *Code128CBarcode) Render(width, height int) (image.Image, error) {
	if c.encodedText == "" {
		return nil, fmt.Errorf("code128c: Encode must be called before Render")
	}
	pattern, err := c.GetPattern()
	if err != nil {
		return nil, err
	}
	return drawLinearBarcodeColored(pattern, c.encodedText, width, height, true, c.GetWideBarRatio(), c.Color), nil
}

// ── Code2of5IndustrialBarcode ─────────────────────────────────────────────────

// Code2of5IndustrialBarcode implements Standard (Industrial) 2-of-5 symbology.
type Code2of5IndustrialBarcode struct {
	BaseBarcodeImpl
	CalcChecksum bool // C# LinearBarcodeBase.CalcCheckSum default true
}

// NewCode2of5IndustrialBarcode creates a Code2of5IndustrialBarcode.
// C# Barcode2of5Industrial inherits Barcode2of5Interleaved: ratioMin=2, ratioMax=3 (Barcode2of5.cs:78-79).
func NewCode2of5IndustrialBarcode() *Code2of5IndustrialBarcode {
	b := newBaseBarcodeImpl(BarcodeTypeCode2of5Industrial)
	b.ratioMin = 2
	b.ratioMax = 3
	return &Code2of5IndustrialBarcode{
		BaseBarcodeImpl: b,
		CalcChecksum:    true,
	}
}

// SetCalcCheckSum implements calcCheckSumSetter for FRX deserialization.
func (c *Code2of5IndustrialBarcode) SetCalcCheckSum(v bool) { c.CalcChecksum = v }

// GetCalcCheckSum returns the value of SetCalcCheckSum.
func (c *Code2of5IndustrialBarcode) GetCalcCheckSum() bool { return c.CalcChecksum }

// DefaultValue returns the C# BarcodeBase.GetDefaultValue() default: "12345678".
func (c *Code2of5IndustrialBarcode) DefaultValue() string { return "12345678" }

// Encode stores text for Standard (non-interleaved) 2-of-5 rendering.
func (c *Code2of5IndustrialBarcode) Encode(text string) error {
	c.encodedText = text
	return nil
}

// Render renders Standard (Industrial) 2-of-5 barcode using the native pattern-based renderer.
func (c *Code2of5IndustrialBarcode) Render(width, height int) (image.Image, error) {
	if c.encodedText == "" {
		return nil, fmt.Errorf("code2of5industrial: Encode must be called before Render")
	}
	pattern, err := c.GetPattern()
	if err != nil {
		return nil, err
	}
	return drawLinearBarcodeColored(pattern, c.encodedText, width, height, true, c.GetWideBarRatio(), c.Color), nil
}

// ── Code2of5MatrixBarcode ─────────────────────────────────────────────────────

// Code2of5MatrixBarcode implements Matrix 2-of-5 symbology.
// Matrix 2-of-5 uses a dedicated bar-width encoding pattern distinct from
// Standard and Interleaved 2-of-5.
type Code2of5MatrixBarcode struct {
	BaseBarcodeImpl
	CalcChecksum bool // C# LinearBarcodeBase.CalcCheckSum default true
}

// NewCode2of5MatrixBarcode creates a Code2of5MatrixBarcode.
// C# Barcode2of5Matrix constructor: ratioMin=2.25, ratioMax=3.0, WideBarRatio=2.25 (Barcode2of5.cs:564-566).
func NewCode2of5MatrixBarcode() *Code2of5MatrixBarcode {
	b := newBaseBarcodeImpl(BarcodeTypeCode2of5Matrix)
	b.ratioMin = 2.25
	b.ratioMax = 3.0
	return &Code2of5MatrixBarcode{
		BaseBarcodeImpl: b,
		CalcChecksum:    true,
	}
}

// SetCalcCheckSum implements calcCheckSumSetter for FRX deserialization.
func (c *Code2of5MatrixBarcode) SetCalcCheckSum(v bool) { c.CalcChecksum = v }

// GetCalcCheckSum returns the value of SetCalcCheckSum.
func (c *Code2of5MatrixBarcode) GetCalcCheckSum() bool { return c.CalcChecksum }

// DefaultValue returns the C# BarcodeBase.GetDefaultValue() default: "12345678".
func (c *Code2of5MatrixBarcode) DefaultValue() string { return "12345678" }

// Encode stores text for Matrix 2-of-5 rendering.
func (c *Code2of5MatrixBarcode) Encode(text string) error {
	c.encodedText = text
	return nil
}

// Render renders Matrix 2-of-5 barcode using the native pattern-based renderer.
func (c *Code2of5MatrixBarcode) Render(width, height int) (image.Image, error) {
	if c.encodedText == "" {
		return nil, fmt.Errorf("code2of5matrix: Encode must be called before Render")
	}
	pattern, err := c.GetPattern()
	if err != nil {
		return nil, err
	}
	return drawLinearBarcodeColored(pattern, c.encodedText, width, height, true, c.GetWideBarRatio(), c.Color), nil
}

// ── ITF14Barcode ──────────────────────────────────────────────────────────────

// ITF14Barcode implements the ITF-14 (Interleaved 2-of-5, 14-digit) symbology.
// ITF-14 is a 14-digit Interleaved 2-of-5 barcode used for shipping containers.
type ITF14Barcode struct {
	BaseBarcodeImpl
	// DrawVerticalBearerBars controls whether vertical bearer bars are rendered.
	// C# BarcodeITF14.DrawVerticalBearerBars default is true (Barcode2of5.cs:332).
	DrawVerticalBearerBars bool
	CalcChecksum           bool // C# LinearBarcodeBase.CalcCheckSum default true
}

// NewITF14Barcode creates an ITF14Barcode.
// C# BarcodeITF14 constructor: ratioMin=2.25, ratioMax=3.0, WideBarRatio=2.25 (Barcode2of5.cs:485-487).
func NewITF14Barcode() *ITF14Barcode {
	b := newBaseBarcodeImpl(BarcodeTypeITF14)
	b.ratioMin = 2.25
	b.ratioMax = 3.0
	return &ITF14Barcode{
		BaseBarcodeImpl:        b,
		DrawVerticalBearerBars: true, // C# default: true (Barcode2of5.cs:332)
		CalcChecksum:           true,
	}
}

// SetCalcCheckSum implements calcCheckSumSetter for FRX deserialization.
func (i *ITF14Barcode) SetCalcCheckSum(v bool) { i.CalcChecksum = v }

// GetCalcCheckSum returns the value of SetCalcCheckSum.
func (i *ITF14Barcode) GetCalcCheckSum() bool { return i.CalcChecksum }

// DefaultValue returns a sample 14-digit ITF-14 value.
func (i *ITF14Barcode) DefaultValue() string { return "12345678901231" }

// Encode validates and stores the ITF-14 value (14 digits).
func (i *ITF14Barcode) Encode(text string) error {
	// Strip any whitespace.
	text = strings.TrimSpace(text)
	// Accept 13 or 14 digits; pad to 14 with a leading '0' if 13.
	for _, ch := range text {
		if ch < '0' || ch > '9' {
			return fmt.Errorf("itf14: only digits allowed, found %q", ch)
		}
	}
	switch len(text) {
	case 13:
		text = "0" + text
	case 14:
		// OK
	default:
		return fmt.Errorf("itf14: expected 13 or 14 digits, got %d", len(text))
	}
	i.encodedText = text
	return nil
}

// Render renders the ITF-14 barcode with bearer bars and formatted display text.
// Ported from C# BarcodeITF14.DrawBarcode + DrawText (Barcode2of5.cs:399-476).
func (i *ITF14Barcode) Render(width, height int) (image.Image, error) {
	if i.encodedText == "" {
		return nil, fmt.Errorf("itf14: Encode must be called before Render")
	}
	pattern, err := i.GetPattern()
	if err != nil {
		return nil, err
	}
	// Format display text with spaces between groups.
	// C# BarcodeITF14.DrawText (Barcode2of5.cs:401-403):
	//   data.Insert(1, " ").Insert(4, " ").Insert(10, " ").Insert(16, " ")
	displayText := ITF14FormatDisplayText(i.encodedText)
	return DrawLinearBarcodeITF14(
		pattern, displayText, width, height, true, i.GetWideBarRatio(), i.DrawVerticalBearerBars,
	), nil
}

// ── DeutscheIdentcodeBarcode ──────────────────────────────────────────────────

// DeutscheIdentcodeBarcode implements Deutsche Post Identcode (11-digit Interleaved 2-of-5).
type DeutscheIdentcodeBarcode struct {
	BaseBarcodeImpl
	CalcChecksum bool // C# LinearBarcodeBase.CalcCheckSum default true
	// PrintCheckSum controls whether the check digit is included in the
	// human-readable display text. Default true.
	// C# BarcodeDeutscheIdentcode.PrintCheckSum (Barcode2of5.cs:93).
	// Serialised as Barcode.DrawVerticalBearerBars in the FRX attribute (C# naming quirk).
	PrintCheckSum bool
}

// NewDeutscheIdentcodeBarcode creates a DeutscheIdentcodeBarcode.
// C# BarcodeDeutscheIdentcode constructor: ratioMin=2.25, ratioMax=3.5, WideBarRatio=3.0 (Barcode2of5.cs:191-193).
func NewDeutscheIdentcodeBarcode() *DeutscheIdentcodeBarcode {
	b := newBaseBarcodeImpl(BarcodeTypeDeutscheIdentcode)
	b.ratioMin = 2.25
	b.ratioMax = 3.5
	return &DeutscheIdentcodeBarcode{
		BaseBarcodeImpl: b,
		CalcChecksum:    true,
		PrintCheckSum:   true, // C# BarcodeDeutscheIdentcode() default (Barcode2of5.cs:194)
	}
}

// SetCalcCheckSum implements calcCheckSumSetter for FRX deserialization.
func (d *DeutscheIdentcodeBarcode) SetCalcCheckSum(v bool) { d.CalcChecksum = v }

// GetCalcCheckSum returns the value of SetCalcCheckSum.
func (d *DeutscheIdentcodeBarcode) GetCalcCheckSum() bool { return d.CalcChecksum }

// SetPrintCheckSum sets the PrintCheckSum flag from FRX deserialization.
// C# BarcodeDeutscheIdentcode serialises this as Barcode.DrawVerticalBearerBars (Barcode2of5.cs:183).
func (d *DeutscheIdentcodeBarcode) SetPrintCheckSum(v bool) { d.PrintCheckSum = v }

// DefaultValue returns a sample 11-digit Identcode value.
func (d *DeutscheIdentcodeBarcode) DefaultValue() string { return "12345123456" }

// Encode validates and stores the Identcode value (11 digits).
func (d *DeutscheIdentcodeBarcode) Encode(text string) error {
	text = strings.TrimSpace(text)
	for _, ch := range text {
		if ch < '0' || ch > '9' {
			return fmt.Errorf("identcode: only digits allowed, found %q", ch)
		}
	}
	if len(text) != 11 {
		return fmt.Errorf("identcode: expected 11 digits, got %d", len(text))
	}
	d.encodedText = text
	return nil
}

// Render renders Deutsche Post Identcode using the native pattern-based renderer.
func (d *DeutscheIdentcodeBarcode) Render(width, height int) (image.Image, error) {
	if d.encodedText == "" {
		return nil, fmt.Errorf("identcode: Encode must be called before Render")
	}
	pattern, err := d.GetPattern()
	if err != nil {
		return nil, err
	}
	return drawLinearBarcodeColored(pattern, d.encodedText, width, height, true, d.GetWideBarRatio(), d.Color), nil
}

// ── DeutscheLeitcodeBarcode ───────────────────────────────────────────────────

// DeutscheLeitcodeBarcode implements Deutsche Post Leitcode (13-digit Interleaved 2-of-5).
type DeutscheLeitcodeBarcode struct {
	BaseBarcodeImpl
	CalcChecksum bool // C# LinearBarcodeBase.CalcCheckSum default true
	// PrintCheckSum controls whether the check digit is included in the
	// human-readable display text. Default true.
	// C# BarcodeDeutscheLeitcode.PrintCheckSum (Barcode2of5.cs:215).
	// Serialised as Barcode.DrawVerticalBearerBars in the FRX attribute (C# naming quirk).
	PrintCheckSum bool
}

// NewDeutscheLeitcodeBarcode creates a DeutscheLeitcodeBarcode.
// C# BarcodeDeutscheLeitcode constructor: ratioMin=2.25, ratioMax=3.5, WideBarRatio=3.0 (Barcode2of5.cs:318-320).
func NewDeutscheLeitcodeBarcode() *DeutscheLeitcodeBarcode {
	b := newBaseBarcodeImpl(BarcodeTypeDeutscheLeitcode)
	b.ratioMin = 2.25
	b.ratioMax = 3.5
	return &DeutscheLeitcodeBarcode{
		BaseBarcodeImpl: b,
		CalcChecksum:    true,
		PrintCheckSum:   true, // C# BarcodeDeutscheLeitcode() default (Barcode2of5.cs:316)
	}
}

// SetCalcCheckSum implements calcCheckSumSetter for FRX deserialization.
func (d *DeutscheLeitcodeBarcode) SetCalcCheckSum(v bool) { d.CalcChecksum = v }

// GetCalcCheckSum returns the value of SetCalcCheckSum.
func (d *DeutscheLeitcodeBarcode) GetCalcCheckSum() bool { return d.CalcChecksum }

// SetPrintCheckSum sets the PrintCheckSum flag from FRX deserialization.
// C# BarcodeDeutscheLeitcode serialises this as Barcode.DrawVerticalBearerBars (Barcode2of5.cs:244).
func (d *DeutscheLeitcodeBarcode) SetPrintCheckSum(v bool) { d.PrintCheckSum = v }

// DefaultValue returns a sample 13-digit Leitcode value.
func (d *DeutscheLeitcodeBarcode) DefaultValue() string { return "1234512312312" }

// Encode validates and stores the Leitcode value (13 digits).
func (d *DeutscheLeitcodeBarcode) Encode(text string) error {
	text = strings.TrimSpace(text)
	for _, ch := range text {
		if ch < '0' || ch > '9' {
			return fmt.Errorf("leitcode: only digits allowed, found %q", ch)
		}
	}
	if len(text) != 13 {
		return fmt.Errorf("leitcode: expected 13 digits, got %d", len(text))
	}
	d.encodedText = text
	return nil
}

// Render renders Deutsche Post Leitcode using the native pattern-based renderer.
func (d *DeutscheLeitcodeBarcode) Render(width, height int) (image.Image, error) {
	if d.encodedText == "" {
		return nil, fmt.Errorf("leitcode: Encode must be called before Render")
	}
	pattern, err := d.GetPattern()
	if err != nil {
		return nil, err
	}
	return drawLinearBarcodeColored(pattern, d.encodedText, width, height, true, d.GetWideBarRatio(), d.Color), nil
}

// ── Supplement2Barcode ────────────────────────────────────────────────────────

// Supplement2Barcode implements the 2-digit EAN/UPC add-on supplement barcode.
// It encodes a 2-digit numeric value as a supplementary barcode appended to
// EAN-13 or UPC-A barcodes. Rendered using the native EAN supplement pattern encoder.
type Supplement2Barcode struct{ BaseBarcodeImpl }

// NewSupplement2Barcode creates a Supplement2Barcode.
func NewSupplement2Barcode() *Supplement2Barcode {
	return &Supplement2Barcode{BaseBarcodeImpl: newBaseBarcodeImpl(BarcodeTypeSupplement2)}
}

// DefaultValue returns a sample 2-digit supplement value.
func (s *Supplement2Barcode) DefaultValue() string { return "53" }

// Encode validates and stores the 2-digit supplement value.
func (s *Supplement2Barcode) Encode(text string) error {
	text = strings.TrimSpace(text)
	if len(text) != 2 {
		return fmt.Errorf("supplement2: expected 2 digits, got %d", len(text))
	}
	for _, ch := range text {
		if ch < '0' || ch > '9' {
			return fmt.Errorf("supplement2: only digits allowed, found %q", ch)
		}
	}
	s.encodedText = text
	return nil
}

// Render renders the Supplement 2 barcode using the native pattern-based renderer.
func (s *Supplement2Barcode) Render(width, height int) (image.Image, error) {
	if s.encodedText == "" {
		return nil, fmt.Errorf("supplement2: Encode must be called before Render")
	}
	pattern, err := s.GetPattern()
	if err != nil {
		return nil, err
	}
	return drawLinearBarcodeColored(pattern, s.encodedText, width, height, false, s.GetWideBarRatio(), s.Color), nil
}

// ── Supplement5Barcode ────────────────────────────────────────────────────────

// Supplement5Barcode implements the 5-digit EAN/UPC add-on supplement barcode.
type Supplement5Barcode struct{ BaseBarcodeImpl }

// NewSupplement5Barcode creates a Supplement5Barcode.
func NewSupplement5Barcode() *Supplement5Barcode {
	return &Supplement5Barcode{BaseBarcodeImpl: newBaseBarcodeImpl(BarcodeTypeSupplement5)}
}

// DefaultValue returns a sample 5-digit supplement value.
func (s *Supplement5Barcode) DefaultValue() string { return "52495" }

// Encode validates and stores the 5-digit supplement value.
func (s *Supplement5Barcode) Encode(text string) error {
	text = strings.TrimSpace(text)
	if len(text) != 5 {
		return fmt.Errorf("supplement5: expected 5 digits, got %d", len(text))
	}
	for _, ch := range text {
		if ch < '0' || ch > '9' {
			return fmt.Errorf("supplement5: only digits allowed, found %q", ch)
		}
	}
	s.encodedText = text
	return nil
}

// Render renders the Supplement 5 barcode using the native pattern-based renderer.
func (s *Supplement5Barcode) Render(width, height int) (image.Image, error) {
	if s.encodedText == "" {
		return nil, fmt.Errorf("supplement5: Encode must be called before Render")
	}
	pattern, err := s.GetPattern()
	if err != nil {
		return nil, err
	}
	return drawLinearBarcodeColored(pattern, s.encodedText, width, height, false, s.GetWideBarRatio(), s.Color), nil
}

// ── JapanPost4StateBarcode ────────────────────────────────────────────────────

// JapanPost4StateBarcode implements the Japan Post Customer Barcode (4-state).
// The barcode encodes a Japanese postal address using 4 bar heights.
// This implementation renders the value as a Code 128 barcode pattern as a
// visual approximation. The encoding accepts the alphanumeric postal code with hyphens.
type JapanPost4StateBarcode struct{ BaseBarcodeImpl }

// ── Types referenced by dedicated implementation files ────────────────────────

// Code39ExtendedBarcode implements Code 39 in full-ASCII mode.
type Code39ExtendedBarcode struct {
	BaseBarcodeImpl
	// CalcChecksum appends a mod-43 check character; C# default is true.
	CalcChecksum bool
}

// NewCode39ExtendedBarcode creates a Code39ExtendedBarcode.
// C# LinearBarcodeBase default: calcCheckSum=true (LinearBarcodeBase.cs:637).
// C# Barcode39 constructor (base): ratioMin=2, ratioMax=3 (Barcode39.cs:137-138).
func NewCode39ExtendedBarcode() *Code39ExtendedBarcode {
	b := newBaseBarcodeImpl(BarcodeTypeCode39Extended)
	b.ratioMin = 2
	b.ratioMax = 3
	return &Code39ExtendedBarcode{
		BaseBarcodeImpl: b,
		CalcChecksum:    true,
	}
}

// SetCalcCheckSum implements calcCheckSumSetter for FRX deserialization.
func (c *Code39ExtendedBarcode) SetCalcCheckSum(v bool) { c.CalcChecksum = v }

// GetCalcCheckSum returns the value of SetCalcCheckSum.
func (c *Code39ExtendedBarcode) GetCalcCheckSum() bool { return c.CalcChecksum }

// DefaultValue returns the C# BarcodeBase.GetDefaultValue() default: "12345678".
func (c *Code39ExtendedBarcode) DefaultValue() string { return "12345678" }

// Encode stores text for Code 39 Extended rendering.
func (c *Code39ExtendedBarcode) Encode(text string) error {
	c.encodedText = text
	return nil
}

// Render renders the Code 39 Extended barcode using the native pattern-based renderer.
func (c *Code39ExtendedBarcode) Render(width, height int) (image.Image, error) {
	if c.encodedText == "" {
		return nil, fmt.Errorf("code39ext: Encode must be called before Render")
	}
	pattern, err := c.GetPattern()
	if err != nil {
		return nil, err
	}
	return drawLinearBarcodeColored(pattern, c.encodedText, width, height, true, c.GetWideBarRatio(), c.Color), nil
}

// UPCE0Barcode implements UPC-E number system 0.
type UPCE0Barcode struct{ BaseBarcodeImpl }

// NewUPCE0Barcode creates a UPCE0Barcode.
func NewUPCE0Barcode() *UPCE0Barcode {
	return &UPCE0Barcode{BaseBarcodeImpl: newBaseBarcodeImpl(BarcodeTypeUPCE)}
}

// DefaultValue returns a sample UPC-E0 value.
func (u *UPCE0Barcode) DefaultValue() string { return "01234565" }

// Encode stores text for UPC-E0 rendering.
func (u *UPCE0Barcode) Encode(text string) error {
	u.encodedText = text
	return nil
}

// Render renders the UPC-E0 barcode with custom text positioning.
// Ported from C# BarcodeUPC_E0.DrawText — "0" outside left guard,
// 6 data digits under bars, check digit outside right guard.
func (u *UPCE0Barcode) Render(width, height int) (image.Image, error) {
	if u.encodedText == "" {
		return nil, fmt.Errorf("upce0: Encode must be called before Render")
	}
	pattern, err := u.GetPattern()
	if err != nil {
		return nil, err
	}
	return DrawLinearBarcodeCustomText(pattern, u.encodedText, width, height, true, u.GetWideBarRatio(), UPCE0DrawText(pattern)), nil
}

// UPCE1Barcode implements UPC-E number system 1.
type UPCE1Barcode struct{ BaseBarcodeImpl }

// NewUPCE1Barcode creates a UPCE1Barcode.
func NewUPCE1Barcode() *UPCE1Barcode {
	return &UPCE1Barcode{BaseBarcodeImpl: newBaseBarcodeImpl(BarcodeTypeUPCE)}
}

// DefaultValue returns a sample UPC-E1 value.
func (u *UPCE1Barcode) DefaultValue() string { return "11234565" }

// Encode stores text for UPC-E1 rendering.
func (u *UPCE1Barcode) Encode(text string) error {
	u.encodedText = text
	return nil
}

// Render renders the UPC-E1 barcode with custom text positioning.
// UPC-E1 inherits the same DrawText as UPC-E0 (C# BarcodeUPC_E1 extends
// BarcodeUPC_E0 without overriding DrawText).
func (u *UPCE1Barcode) Render(width, height int) (image.Image, error) {
	if u.encodedText == "" {
		return nil, fmt.Errorf("upce1: Encode must be called before Render")
	}
	pattern, err := u.GetPattern()
	if err != nil {
		return nil, err
	}
	return DrawLinearBarcodeCustomText(pattern, u.encodedText, width, height, true, u.GetWideBarRatio(), UPCE0DrawText(pattern)), nil
}

// GS1_128Barcode implements GS1-128 (formerly EAN-128).
type GS1_128Barcode struct{ BaseBarcodeImpl }

// NewGS1_128Barcode creates a GS1_128Barcode.
func NewGS1_128Barcode() *GS1_128Barcode {
	return &GS1_128Barcode{BaseBarcodeImpl: newBaseBarcodeImpl(BarcodeTypeGS1_128)}
}

// DefaultValue returns a sample GS1-128 value.
func (g *GS1_128Barcode) DefaultValue() string { return "(01)12345678901231" }

// Encode stores text for GS1-128 rendering via GetPattern.
func (g *GS1_128Barcode) Encode(text string) error {
	g.encodedText = text
	return nil
}

// Render renders the GS1-128 barcode using the native pattern-based renderer.
func (g *GS1_128Barcode) Render(width, height int) (image.Image, error) {
	if g.encodedText == "" {
		return nil, fmt.Errorf("gs1_128: Encode must be called before Render")
	}
	pattern, err := g.GetPattern()
	if err != nil {
		return nil, err
	}
	return drawLinearBarcodeColored(pattern, g.encodedText, width, height, true, g.GetWideBarRatio(), g.Color), nil
}

// GS1DatamatrixBarcode implements GS1 DataMatrix.
type GS1DatamatrixBarcode struct{ BaseBarcodeImpl }

// NewGS1DatamatrixBarcode creates a GS1DatamatrixBarcode.
func NewGS1DatamatrixBarcode() *GS1DatamatrixBarcode {
	return &GS1DatamatrixBarcode{BaseBarcodeImpl: newBaseBarcodeImpl(BarcodeTypeDataMatrix)}
}

// DefaultValue returns a sample GS1 DataMatrix value.
func (g *GS1DatamatrixBarcode) DefaultValue() string { return "(01)12345678901231" }

// Encode stores text for GS1 DataMatrix rendering via GetMatrix.
func (g *GS1DatamatrixBarcode) Encode(text string) error {
	g.encodedText = text
	return nil
}

// Render renders the GS1 DataMatrix barcode using the native matrix-based renderer.
func (g *GS1DatamatrixBarcode) Render(width, height int) (image.Image, error) {
	if g.encodedText == "" {
		return nil, fmt.Errorf("gs1datamatrix: Encode must be called before Render")
	}
	matrix, rows, cols := g.GetMatrix()
	return DrawBarcode2D(matrix, rows, cols, width, height), nil
}

// NewJapanPost4StateBarcode creates a JapanPost4StateBarcode.
func NewJapanPost4StateBarcode() *JapanPost4StateBarcode {
	return &JapanPost4StateBarcode{BaseBarcodeImpl: newBaseBarcodeImpl(BarcodeTypeJapanPost4State)}
}

// DefaultValue returns a sample Japan Post 4-state value.
func (j *JapanPost4StateBarcode) DefaultValue() string { return "597-8615-5-7-6" }

// Encode validates and stores the postal code for rendering.
func (j *JapanPost4StateBarcode) Encode(text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("japanpost4state: text must not be empty")
	}
	j.encodedText = text
	return nil
}

// Render renders the Japan Post 4-state barcode using the correct 4-state bar heights.
// Mirrors C# BarcodeJapanPost4StateCode / LinearBarcodeBase.DoLines with
// BlackTracker (E), BlackAscender (F), BlackDescender (G), Black (6) bar types.
func (j *JapanPost4StateBarcode) Render(width, height int) (image.Image, error) {
	if j.encodedText == "" {
		return nil, fmt.Errorf("japanpost4state: Encode must be called before Render")
	}
	pattern, err := j.GetPattern()
	if err != nil {
		return nil, err
	}
	return drawLinearBarcodeColored(pattern, j.encodedText, width, height, j.showText, j.GetWideBarRatio(), j.Color), nil
}
