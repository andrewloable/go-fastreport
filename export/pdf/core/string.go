package core

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf16"
)

// String is a PDF string object.  It can be rendered either as a
// parenthesised literal string or as an angle-bracket hex string.
//
// Literal representation:  (Hello\nWorld)
// Hex representation:      <FEFF00480065006C006C006F>
//
// The value is first converted to a big-endian UTF-16 sequence with a BOM
// (0xFEFF), as in C# PdfString.  The exception is a literal string that is
// entirely printable ASCII: it is written as-is, which PDF readers decode the
// same way and which entries such as /Registry require.
type String struct {
	// Value is the Go string to be encoded.
	Value string
	// IsHex selects the hex representation when true; parenthesised otherwise.
	IsHex bool
}

// NewString returns a literal (parenthesised) PDF string.
func NewString(v string) *String { return &String{Value: v} }

// NewHexString returns a hex PDF string.
func NewHexString(v string) *String { return &String{Value: v, IsHex: true} }

// Type implements Object.
func (s *String) Type() ObjectType { return TypeString }

// WriteTo writes the PDF string representation to w.
func (s *String) WriteTo(w io.Writer) (int64, error) {
	cw := &countWriter{w: w}
	var err error
	if s.IsHex {
		err = writeHexString(cw, s.Value)
	} else {
		err = writeLiteralString(cw, s.Value)
	}
	return cw.n, err
}

// stringToUTF16BE converts a Go string to a big-endian UTF-16 byte sequence
// prefixed with the BOM (0xFE, 0xFF).  Characters above U+FFFF become
// surrogate pairs.
func stringToUTF16BE(s string) []byte {
	result := make([]byte, 0, 2+len(s)*2)
	// BOM
	result = append(result, 0xFE, 0xFF)
	for _, u := range utf16.Encode([]rune(s)) {
		result = append(result, byte(u>>8), byte(u))
	}
	return result
}

// isPrintableASCII reports whether every byte of s is in 0x20-0x7E.
func isPrintableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7E {
			return false
		}
	}
	return true
}

// writeHexString writes the hex representation of s: <FEFF…>
func writeHexString(w io.Writer, s string) error {
	if _, err := fmt.Fprint(w, "<"); err != nil {
		return err
	}
	for _, b := range stringToUTF16BE(s) {
		if _, err := fmt.Fprintf(w, "%02X", b); err != nil {
			return err
		}
	}
	_, err := fmt.Fprint(w, ">")
	return err
}

// writeLiteralString writes the parenthesised representation of s.
// Bytes below 0x7F are written with special-character escaping; bytes ≥ 0x7F
// are written as octal escape sequences (\ddd).  C# PdfString.WriteText writes
// the escape in decimal, which readers misinterpret; this deviates on purpose.
func writeLiteralString(w io.Writer, s string) error {
	if _, err := fmt.Fprint(w, "("); err != nil {
		return err
	}
	data := []byte(s)
	if !isPrintableASCII(s) {
		data = stringToUTF16BE(s)
	}
	var sb strings.Builder
	for _, b := range data {
		if b < 0x7F {
			switch b {
			case '\n':
				sb.WriteString(`\n`)
			case '\r':
				sb.WriteString(`\r`)
			case '\t':
				sb.WriteString(`\t`)
			case '\b':
				sb.WriteString(`\b`)
			case '\f':
				sb.WriteString(`\f`)
			case '(':
				sb.WriteString(`\(`)
			case ')':
				sb.WriteString(`\)`)
			case '\\':
				sb.WriteString(`\\`)
			default:
				sb.WriteByte(b)
			}
		} else {
			// Octal escape for bytes ≥ 0x7F
			fmt.Fprintf(&sb, "\\%03o", b)
		}
	}
	if _, err := fmt.Fprint(w, sb.String()); err != nil {
		return err
	}
	_, err := fmt.Fprint(w, ")")
	return err
}
