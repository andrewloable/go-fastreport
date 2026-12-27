package object

import (
	"github.com/andrewloable/go-fastreport/format"
	"github.com/andrewloable/go-fastreport/report"
)

// serializeTextFormat writes Format and Format.* attributes for the given
// format value. If f is nil or a GeneralFormat, nothing is written.
func serializeTextFormat(w report.Writer, f format.Format) {
	if name := formatName(f); name != "" && name != "General" {
		w.WriteStr("Format", name)
		serializeFormatProps(w, f, "Format.")
	}
}

// formatName returns the C# name of the format, or "" for a format that has no
// C# counterpart.
func formatName(f format.Format) string {
	switch f.(type) {
	case *format.GeneralFormat:
		return "General"
	case *format.NumberFormat:
		return "Number"
	case *format.CurrencyFormat:
		return "Currency"
	case *format.DateFormat:
		return "Date"
	case *format.TimeFormat:
		return "Time"
	case *format.PercentFormat:
		return "Percent"
	case *format.BooleanFormat:
		return "Boolean"
	case *format.CustomFormat:
		return "Custom"
	}
	return ""
}

// serializeFormatProps writes all properties of f, as C# does for a format
// that is not General (e.g. NumberFormat.Serialize). The defaults come from the
// culture, so they are written too.
func serializeFormatProps(w report.Writer, f format.Format, pfx string) {
	switch v := f.(type) {
	case *format.NumberFormat:
		w.WriteBool(pfx+"UseLocale", v.UseLocaleSettings)
		w.WriteInt(pfx+"DecimalDigits", v.DecimalDigits)
		if !v.UseLocaleSettings {
			w.WriteStr(pfx+"DecimalSeparator", v.DecimalSeparator)
			w.WriteStr(pfx+"GroupSeparator", v.GroupSeparator)
			w.WriteInt(pfx+"NegativePattern", v.NegativePattern)
		}
	case *format.CurrencyFormat:
		w.WriteBool(pfx+"UseLocale", v.UseLocaleSettings)
		w.WriteInt(pfx+"DecimalDigits", v.DecimalDigits)
		if !v.UseLocaleSettings {
			w.WriteStr(pfx+"DecimalSeparator", v.DecimalSeparator)
			w.WriteStr(pfx+"GroupSeparator", v.GroupSeparator)
			w.WriteStr(pfx+"CurrencySymbol", v.CurrencySymbol)
			w.WriteInt(pfx+"PositivePattern", v.PositivePattern)
			w.WriteInt(pfx+"NegativePattern", v.NegativePattern)
		}
	case *format.PercentFormat:
		w.WriteBool(pfx+"UseLocale", v.UseLocaleSettings)
		w.WriteInt(pfx+"DecimalDigits", v.DecimalDigits)
		if !v.UseLocaleSettings {
			w.WriteStr(pfx+"DecimalSeparator", v.DecimalSeparator)
			w.WriteStr(pfx+"GroupSeparator", v.GroupSeparator)
			w.WriteStr(pfx+"PercentSymbol", v.PercentSymbol)
			w.WriteInt(pfx+"PositivePattern", v.PositivePattern)
			w.WriteInt(pfx+"NegativePattern", v.NegativePattern)
		}
	case *format.BooleanFormat:
		w.WriteStr(pfx+"TrueText", v.TrueText)
		w.WriteStr(pfx+"FalseText", v.FalseText)
	// C# DateFormat and TimeFormat inherit CustomFormat.Serialize, which only
	// writes "Format".
	case *format.DateFormat:
		w.WriteStr(pfx+"Format", v.Format)
	case *format.TimeFormat:
		w.WriteStr(pfx+"Format", v.Format)
	case *format.CustomFormat:
		// The Go default "%v" is no C# format string.
		if v.Format != format.NewCustomFormat().Format {
			w.WriteStr(pfx+"Format", v.Format)
		}
	}
}

// formatCollectionSerializer writes the <Formats> element of a text object
// with several formats. C# ref: FormatCollection.Serialize.
type formatCollectionSerializer format.Collection

func (c *formatCollectionSerializer) Serialize(w report.Writer) error {
	for _, f := range (*format.Collection)(c).All() {
		if name := formatName(f); name != "" {
			if err := w.WriteObjectNamed(name+"Format", formatSerializer{f}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *formatCollectionSerializer) Deserialize(report.Reader) error { return nil }

type formatSerializer struct{ f format.Format }

func (s formatSerializer) Serialize(w report.Writer) error {
	serializeFormatProps(w, s.f, "")
	return nil
}

func (s formatSerializer) Deserialize(report.Reader) error { return nil }

// readUseLocale reads the UseLocale/UseLocaleSettings attribute from a format
// element. C# FastReport FRX files use "UseLocale"; older Go-generated files may
// use "UseLocaleSettings". Both are checked so that either source round-trips.
func readUseLocale(r report.Reader, pfx string, def bool) bool {
	// Prefer the C# FRX attribute name "UseLocale".
	v := r.ReadBool(pfx+"UseLocale", def)
	if v != def {
		return v
	}
	// Fall back to the old Go-generated attribute name for backward compatibility.
	return r.ReadBool(pfx+"UseLocaleSettings", def)
}

// deserializeTextFormat reads Format.* attributes from r and returns the
// corresponding Format implementation. typeName is the value of the "Format"
// attribute (e.g. "Number", "Date"). Returns nil for unknown/General.
func deserializeTextFormat(typeName string, r report.Reader) format.Format {
	const pfx = "Format."
	switch typeName {
	case "Number":
		f := format.NewNumberFormat()
		f.DecimalDigits = r.ReadInt(pfx+"DecimalDigits", f.DecimalDigits)
		f.UseLocaleSettings = readUseLocale(r, pfx, f.UseLocaleSettings)
		if !f.UseLocaleSettings {
			f.DecimalSeparator = r.ReadStr(pfx+"DecimalSeparator", f.DecimalSeparator)
			f.GroupSeparator = r.ReadStr(pfx+"GroupSeparator", f.GroupSeparator)
			f.NegativePattern = r.ReadInt(pfx+"NegativePattern", f.NegativePattern)
		}
		return f

	case "Currency":
		f := format.NewCurrencyFormat()
		f.DecimalDigits = r.ReadInt(pfx+"DecimalDigits", f.DecimalDigits)
		f.UseLocaleSettings = readUseLocale(r, pfx, f.UseLocaleSettings)
		if !f.UseLocaleSettings {
			f.DecimalSeparator = r.ReadStr(pfx+"DecimalSeparator", f.DecimalSeparator)
			f.GroupSeparator = r.ReadStr(pfx+"GroupSeparator", f.GroupSeparator)
			f.CurrencySymbol = r.ReadStr(pfx+"CurrencySymbol", f.CurrencySymbol)
			f.PositivePattern = r.ReadInt(pfx+"PositivePattern", f.PositivePattern)
			f.NegativePattern = r.ReadInt(pfx+"NegativePattern", f.NegativePattern)
		}
		return f

	case "Date":
		f := format.NewDateFormat()
		f.Format = r.ReadStr(pfx+"Format", f.Format)
		f.UseLocaleSettings = readUseLocale(r, pfx, f.UseLocaleSettings)
		return f

	case "Time":
		f := format.NewTimeFormat()
		f.Format = r.ReadStr(pfx+"Format", f.Format)
		f.UseLocaleSettings = readUseLocale(r, pfx, f.UseLocaleSettings)
		return f

	case "Percent":
		f := format.NewPercentFormat()
		f.DecimalDigits = r.ReadInt(pfx+"DecimalDigits", f.DecimalDigits)
		f.UseLocaleSettings = readUseLocale(r, pfx, f.UseLocaleSettings)
		if !f.UseLocaleSettings {
			f.DecimalSeparator = r.ReadStr(pfx+"DecimalSeparator", f.DecimalSeparator)
			f.GroupSeparator = r.ReadStr(pfx+"GroupSeparator", f.GroupSeparator)
			f.PercentSymbol = r.ReadStr(pfx+"PercentSymbol", f.PercentSymbol)
			f.PositivePattern = r.ReadInt(pfx+"PositivePattern", f.PositivePattern)
			f.NegativePattern = r.ReadInt(pfx+"NegativePattern", f.NegativePattern)
		}
		return f

	case "Boolean":
		f := format.NewBooleanFormat()
		f.TrueText = r.ReadStr(pfx+"TrueText", f.TrueText)
		f.FalseText = r.ReadStr(pfx+"FalseText", f.FalseText)
		return f

	case "Custom":
		f := format.NewCustomFormat()
		f.Format = r.ReadStr(pfx+"Format", f.Format)
		return f

	default:
		return nil
	}
}

// deserializeFormatFromChild reads format properties from a child element named
// after the format type (e.g. "NumberFormat", "DateFormat"). Called from
// TextObject.DeserializeChild when handling the <Formats> multi-format case.
func deserializeFormatFromChild(childType string, r report.Reader) format.Format {
	switch childType {
	case "NumberFormat":
		f := format.NewNumberFormat()
		f.DecimalDigits = r.ReadInt("DecimalDigits", f.DecimalDigits)
		f.UseLocaleSettings = readUseLocale(r, "", f.UseLocaleSettings)
		f.DecimalSeparator = r.ReadStr("DecimalSeparator", f.DecimalSeparator)
		f.GroupSeparator = r.ReadStr("GroupSeparator", f.GroupSeparator)
		f.NegativePattern = r.ReadInt("NegativePattern", f.NegativePattern)
		return f

	case "CurrencyFormat":
		f := format.NewCurrencyFormat()
		f.DecimalDigits = r.ReadInt("DecimalDigits", f.DecimalDigits)
		f.UseLocaleSettings = readUseLocale(r, "", f.UseLocaleSettings)
		f.DecimalSeparator = r.ReadStr("DecimalSeparator", f.DecimalSeparator)
		f.GroupSeparator = r.ReadStr("GroupSeparator", f.GroupSeparator)
		f.CurrencySymbol = r.ReadStr("CurrencySymbol", f.CurrencySymbol)
		f.PositivePattern = r.ReadInt("PositivePattern", f.PositivePattern)
		f.NegativePattern = r.ReadInt("NegativePattern", f.NegativePattern)
		return f

	case "DateFormat":
		f := format.NewDateFormat()
		f.Format = r.ReadStr("Format", f.Format)
		f.UseLocaleSettings = readUseLocale(r, "", f.UseLocaleSettings)
		return f

	case "TimeFormat":
		f := format.NewTimeFormat()
		f.Format = r.ReadStr("Format", f.Format)
		f.UseLocaleSettings = readUseLocale(r, "", f.UseLocaleSettings)
		return f

	case "PercentFormat":
		f := format.NewPercentFormat()
		f.DecimalDigits = r.ReadInt("DecimalDigits", f.DecimalDigits)
		f.UseLocaleSettings = readUseLocale(r, "", f.UseLocaleSettings)
		f.DecimalSeparator = r.ReadStr("DecimalSeparator", f.DecimalSeparator)
		f.GroupSeparator = r.ReadStr("GroupSeparator", f.GroupSeparator)
		f.PercentSymbol = r.ReadStr("PercentSymbol", f.PercentSymbol)
		f.PositivePattern = r.ReadInt("PositivePattern", f.PositivePattern)
		f.NegativePattern = r.ReadInt("NegativePattern", f.NegativePattern)
		return f

	case "BooleanFormat":
		f := format.NewBooleanFormat()
		f.TrueText = r.ReadStr("TrueText", f.TrueText)
		f.FalseText = r.ReadStr("FalseText", f.FalseText)
		return f

	case "CustomFormat":
		f := format.NewCustomFormat()
		f.Format = r.ReadStr("Format", f.Format)
		return f

	case "GeneralFormat":
		return format.NewGeneralFormat()

	default:
		return nil
	}
}
