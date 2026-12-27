package format

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// CustomFormat applies a .NET format string ("#,##0.00", "N2", "dd/MM/yyyy") or
// a Go fmt verb ("%.2f") to the value; see NetFormat.
// Default Format is "%v" (equivalent to C#'s "G" general format).
type CustomFormat struct {
	// Format is a .NET format string, or a Go fmt verb when it starts with "%".
	Format string
}

// NewCustomFormat returns a CustomFormat with default settings.
func NewCustomFormat() *CustomFormat {
	return &CustomFormat{Format: "%v"}
}

// FormatType implements Format.
func (f *CustomFormat) FormatType() string { return "Custom" }

// FormatValue implements Format. nil v returns "".
func (f *CustomFormat) FormatValue(v any) string {
	return NetFormat(v, f.Format)
}

// NetFormat formats v like C# String.Format("{0:pattern}", v). A pattern that
// starts with "%" is passed to fmt.Sprintf instead. Dates take date patterns;
// numbers take the standard forms C, D, F, N and P and custom patterns built
// from 0 # . , % and literal text, with ";" sections. For any other pattern or
// value type the value is printed as is; that includes strings, as in C#.
func NetFormat(v any, pattern string) string {
	if isNilPointer(v) {
		return ""
	}
	if strings.HasPrefix(pattern, "%") {
		return fmt.Sprintf(pattern, v)
	}
	if pattern == "" {
		return ToText(v)
	}
	switch t := v.(type) {
	case string:
		return t
	case time.Time:
		return formatTime(t, pattern)
	case *time.Time:
		return formatTime(*t, pattern)
	case time.Duration: // C# converts a TimeSpan to a DateTime
		return formatTime(time.Time{}.Add(t), pattern)
	}
	f, ok := toFloat64(v)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return fmt.Sprint(v)
	}
	if s, ok := formatStandardNumber(f, pattern); ok {
		return s
	}
	if strings.ContainsAny(pattern, "0#") {
		return formatCustomNumber(f, pattern)
	}
	return ToText(v)
}

// CompositeFormat replaces the items "{index[,alignment][:pattern]}" of layout by
// the args, like C# String.Format; "{{" and "}}" are literal braces. The patterns
// are those of NetFormat.
func CompositeFormat(layout string, args ...any) (string, error) {
	var sb strings.Builder
	for i := 0; i < len(layout); i++ {
		c := layout[i]
		if c != '{' && c != '}' {
			sb.WriteByte(c)
			continue
		}
		if i+1 < len(layout) && layout[i+1] == c {
			sb.WriteByte(c)
			i++
			continue
		}
		end := strings.IndexByte(layout[i:], '}')
		if c == '}' || end < 0 {
			return "", fmt.Errorf("format %q: unmatched brace", layout)
		}
		item, pattern, _ := strings.Cut(layout[i+1:i+end], ":")
		indexText, alignText, aligned := strings.Cut(item, ",")
		index, err := strconv.ParseUint(strings.TrimSpace(indexText), 10, 31)
		width := 0
		if err == nil && aligned {
			width, err = strconv.Atoi(strings.TrimSpace(alignText))
		}
		if err != nil {
			return "", fmt.Errorf("format %q: invalid item {%s}", layout, item)
		}
		if int(index) >= len(args) {
			return "", fmt.Errorf("format %q: no value for {%d}", layout, index)
		}
		fmt.Fprintf(&sb, "%*s", width, NetFormat(args[index], pattern))
		i += end
	}
	return sb.String(), nil
}

// formatStandardNumber handles "N2", "C", "P0" and so on. ok is false when
// pattern is not one of the supported standard forms.
func formatStandardNumber(v float64, pattern string) (s string, ok bool) {
	digits := -1
	if len(pattern) > 1 {
		d, err := strconv.ParseUint(pattern[1:], 10, 8)
		if err != nil {
			return "", false
		}
		digits = int(d)
	}
	pick := func(def int) int {
		if digits >= 0 {
			return digits
		}
		return def
	}
	loc := currentLocale()
	switch pattern[0] {
	case 'N', 'n', 'F', 'f':
		group := loc.NumberGroupSeparator
		if pattern[0] == 'F' || pattern[0] == 'f' {
			group = ""
		}
		return (&NumberFormat{
			DecimalDigits:    pick(loc.NumberDecimalDigits),
			DecimalSeparator: loc.NumberDecimalSeparator,
			GroupSeparator:   group,
			NegativePattern:  loc.NumberNegativePattern,
		}).FormatValue(v), true
	case 'C', 'c':
		return (&CurrencyFormat{
			UseLocaleSettings: true,
			DecimalDigits:     pick(loc.CurrencyDecimalDigits),
		}).FormatValue(v), true
	case 'P', 'p':
		return (&PercentFormat{
			DecimalDigits:    pick(loc.PercentDecimalDigits),
			DecimalSeparator: loc.PercentDecimalSeparator,
			GroupSeparator:   loc.PercentGroupSeparator,
			PercentSymbol:    loc.PercentSymbol,
			PositivePattern:  loc.PercentPositivePattern,
			NegativePattern:  loc.PercentNegativePattern,
		}).FormatValue(v), true
	case 'D', 'd':
		if v != math.Trunc(v) {
			return "", false // integers only, as in C#
		}
		n := formatNumber(math.Abs(v), 0, "", "")
		if pad := digits - len(n); pad > 0 {
			n = strings.Repeat("0", pad) + n
		}
		if v < 0 {
			n = "-" + n
		}
		return n, true
	}
	return "", false
}

// patternToken is one element of a custom numeric pattern. kind is '0', '#',
// '.', ',' or '%' for the special characters and 0 for literal text.
type patternToken struct {
	kind byte
	text string
}

// splitNumberPattern tokenizes a custom numeric pattern into its ";" sections,
// honouring quotes and backslash escapes.
func splitNumberPattern(pattern string) [][]patternToken {
	sections := [][]patternToken{nil}
	add := func(kind byte, text string) {
		last := len(sections) - 1
		sections[last] = append(sections[last], patternToken{kind, text})
	}
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; c {
		case ';':
			sections = append(sections, nil)
		case '\'', '"':
			text, _, _ := strings.Cut(pattern[i+1:], string(c))
			add(0, text)
			i += len(text) + 1
		case '\\':
			if i++; i < len(pattern) {
				add(0, pattern[i:i+1])
			}
		case '0', '#', '.', ',', '%':
			add(c, "")
		default:
			add(0, pattern[i:i+1])
		}
	}
	return sections
}

// formatCustomNumber formats v with a custom numeric pattern such as
// "#,##0.00;(#,##0.00)".
func formatCustomNumber(v float64, pattern string) string {
	sections := splitNumberPattern(pattern)
	section := 0
	switch {
	case v < 0 && len(sections) > 1 && len(sections[1]) > 0:
		section = 1
	case v == 0 && len(sections) > 2 && len(sections[2]) > 0:
		section = 2
	}
	tokens := sections[section]

	// Scan the section: digit placeholders on each side of the point, the
	// minimum digits required by '0', grouping, and scaling by ',' and '%'.
	var intSlots, minInt, fracSlots, minFrac, commas int
	var point, group bool
	abs := math.Abs(v)
	for _, tok := range tokens {
		switch tok.kind {
		case '0', '#':
			if point {
				fracSlots++
				if tok.kind == '0' {
					minFrac = fracSlots
				}
				continue
			}
			group = group || commas > 0 // a comma between digits means grouping
			commas = 0
			intSlots++
			if tok.kind == '0' || minInt > 0 {
				minInt++
			}
		case '.':
			point = true
		case ',':
			if intSlots > 0 && !point {
				commas++
			}
		case '%':
			abs *= 100
		}
	}
	abs /= math.Pow(1000, float64(commas)) // trailing commas divide by 1000 each

	intPart, frac, _ := strings.Cut(formatNumber(abs, fracSlots, ".", ""), ".")
	intPart = strings.TrimLeft(intPart, "0")
	isZero := intPart == "" && strings.Trim(frac, "0") == ""
	if isZero && v != 0 {
		return formatCustomNumber(0, pattern) // rounded to zero: use the zero section
	}
	for len(frac) > minFrac && frac[len(frac)-1] == '0' {
		frac = frac[:len(frac)-1]
	}
	if pad := minInt - len(intPart); pad > 0 {
		intPart = strings.Repeat("0", pad) + intPart
	}

	loc := currentLocale()
	var sb strings.Builder
	if v < 0 && section == 0 {
		sb.WriteString("-")
	}
	// writeInt writes integer digits until only keep of them are left.
	writeInt := func(keep int) {
		for len(intPart) > keep {
			sb.WriteByte(intPart[0])
			intPart = intPart[1:]
			if group && len(intPart) > 0 && len(intPart)%3 == 0 {
				sb.WriteString(loc.NumberGroupSeparator)
			}
		}
	}
	point = false
	for _, tok := range tokens {
		switch tok.kind {
		case '0', '#':
			if !point {
				intSlots--
				writeInt(intSlots)
			} else if frac != "" {
				sb.WriteByte(frac[0])
				frac = frac[1:]
			}
		case '.':
			if !point {
				writeInt(0) // pattern without integer placeholders, such as ".00"
				if frac != "" {
					sb.WriteString(loc.NumberDecimalSeparator)
				}
				point = true
			}
		case '%':
			sb.WriteString(loc.PercentSymbol)
		case 0:
			sb.WriteString(tok.text)
		}
	}
	return sb.String()
}

// Clone returns a deep copy of this CustomFormat.
// Mirrors C# CustomFormat.Clone().
func (f *CustomFormat) Clone() Format {
	return &CustomFormat{Format: f.Format}
}

// Equals reports whether f and other represent the same format configuration.
// Mirrors C# CustomFormat.Equals().
func (f *CustomFormat) Equals(other Format) bool {
	o, ok := other.(*CustomFormat)
	return ok && f.Format == o.Format
}

// GetSampleValue returns a representative formatted string for UI preview.
// Mirrors C# CustomFormat.GetSampleValue() which returns "".
func (f *CustomFormat) GetSampleValue() string {
	return ""
}
