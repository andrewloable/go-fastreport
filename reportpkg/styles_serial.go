package reportpkg

import (
	"image/color"

	"github.com/andrewloable/go-fastreport/report"
	"github.com/andrewloable/go-fastreport/style"
)

// zeroRGBA is the zero value for color.RGBA (fully transparent black).
var zeroRGBA = color.RGBA{}

// stylesSerializer wraps a StyleSheet so it can be written as a <Styles>
// child element via report.Writer.WriteObject.
type stylesSerializer struct {
	ss *style.StyleSheet
}

// TypeName implements serial.TypeNamer; returns "Styles" as the XML element name.
func (s *stylesSerializer) TypeName() string { return "Styles" }

// Serialize writes each StyleEntry as a <Style> child element.
func (s *stylesSerializer) Serialize(w report.Writer) error {
	if s.ss.Name != "" {
		w.WriteStr("Name", s.ss.Name)
	}
	for _, e := range s.ss.All() {
		if err := w.WriteObject(&styleEntrySerializer{e}); err != nil {
			return err
		}
	}
	return nil
}

// Deserialize is a no-op (loading handled separately in loadsave.go).
func (s *stylesSerializer) Deserialize(_ report.Reader) error { return nil }

// styleEntrySerializer wraps a single StyleEntry for serialization.
type styleEntrySerializer struct {
	e *style.StyleEntry
}

// TypeName returns "Style" as the XML element name.
func (s *styleEntrySerializer) TypeName() string { return "Style" }

// Serialize writes StyleEntry attributes that differ from defaults.
func (s *styleEntrySerializer) Serialize(w report.Writer) error {
	e := s.e
	if e.Name != "" {
		w.WriteStr("Name", e.Name)
	}
	// Apply flags — only write when false (default is true).
	if !e.ApplyBorder {
		w.WriteBool("ApplyBorder", false)
	}
	if !e.ApplyFill {
		w.WriteBool("ApplyFill", false)
	}
	if !e.ApplyTextFill {
		w.WriteBool("ApplyTextFill", false)
	}
	if !e.ApplyFont {
		w.WriteBool("ApplyFont", false)
	}
	// Fill: use SerializeFill so gradient/hatch fills in StyleEntry are
	// emitted correctly, matching C# StyleBase.Serialize (StyleBase.cs line 158).
	// C# always writes the fill regardless of the ApplyFill flag; the flag
	// controls application, not serialization. Prefer the rich Fill interface
	// field when set; fall back to the legacy FillColor scalar.
	var fillToWrite style.Fill
	if e.Fill != nil {
		fillToWrite = e.Fill
	} else if e.FillColor != (zeroRGBA) {
		fillToWrite = &style.SolidFill{Color: e.FillColor}
	}
	report.SerializeFill(w, "Fill", fillToWrite)
	// TextFill: same pattern for text colour.
	var textFillToWrite style.Fill
	if e.TextFill != nil {
		textFillToWrite = e.TextFill
	} else if e.TextColor != (zeroRGBA) {
		textFillToWrite = &style.SolidFill{Color: e.TextColor}
	}
	report.SerializeFillDefault(w, "TextFill", textFillToWrite, style.ColorBlack)
	// C# always writes the font. A style built in code may have none.
	if e.Font.Name != "" {
		w.WriteStr("Font", style.FontToStr(e.Font))
	}
	border := e.Border
	if border.Lines[0] == nil && e.BorderColor != zeroRGBA {
		border = *style.NewBorder()
		border.SetColor(e.BorderColor)
	}
	report.SerializeBorderFrom(w, &border)
	return nil
}

// Deserialize is a no-op.
func (s *styleEntrySerializer) Deserialize(_ report.Reader) error { return nil }
