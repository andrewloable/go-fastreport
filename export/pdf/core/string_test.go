package core

import (
	"bytes"
	"strings"
	"testing"
)

func TestString_Type(t *testing.T) {
	s := NewString("hello")
	if s.Type() != TypeString {
		t.Fatalf("expected TypeString, got %q", s.Type())
	}
}

func TestNewString(t *testing.T) {
	s := NewString("test")
	if s.Value != "test" {
		t.Fatalf("expected 'test', got %q", s.Value)
	}
	if s.IsHex {
		t.Fatal("NewString should not be hex")
	}
}

func TestNewHexString(t *testing.T) {
	s := NewHexString("test")
	if !s.IsHex {
		t.Fatal("NewHexString should be hex")
	}
}

func TestString_WriteTo_Literal_Empty(t *testing.T) {
	s := NewString("")
	var buf bytes.Buffer
	_, err := s.WriteTo(&buf)
	if err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	if !strings.HasPrefix(got, "(") || !strings.HasSuffix(got, ")") {
		t.Fatalf("expected parenthesised output, got %q", got)
	}
}

func TestString_WriteTo_Literal_Simple(t *testing.T) {
	// Printable ASCII is written as-is, without BOM.
	s := NewString("A")
	var buf bytes.Buffer
	_, err := s.WriteTo(&buf)
	if err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	if !strings.HasPrefix(got, "(") || !strings.HasSuffix(got, ")") {
		t.Fatalf("expected parenthesised output, got %q", got)
	}
}

func TestString_WriteTo_Literal_EscapedChars(t *testing.T) {
	// Verify that special characters are escaped correctly.
	// We test the escape by creating a string that contains only special chars
	// and verifying the resulting literal contains the escape sequences.

	cases := []struct {
		input   string
		wantEsc string // escape sequence expected in low-byte position
	}{
		{"\n", `\n`},
		{"\r", `\r`},
		{"\t", `\t`},
		{"\b", `\b`},
		{"\f", `\f`},
		{"(", `\(`},
		{")", `\)`},
		{"\\", `\\`},
	}
	for _, tc := range cases {
		t.Run(tc.wantEsc, func(t *testing.T) {
			s := NewString(tc.input)
			var buf bytes.Buffer
			if _, err := s.WriteTo(&buf); err != nil {
				t.Fatal(err)
			}
			got := buf.String()
			if !strings.Contains(got, tc.wantEsc) {
				t.Fatalf("expected %q in output, got %q", tc.wantEsc, got)
			}
		})
	}
}

func TestString_WriteTo_Hex_Empty(t *testing.T) {
	s := NewHexString("")
	var buf bytes.Buffer
	_, err := s.WriteTo(&buf)
	if err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	// Empty string: only BOM → <FEFF>
	want := "<FEFF>"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestString_WriteTo_Hex_Simple(t *testing.T) {
	// "A" → UTF-16BE: BOM(FEFF) + 0x0041
	s := NewHexString("A")
	var buf bytes.Buffer
	_, err := s.WriteTo(&buf)
	if err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	want := "<FEFF0041>"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestString_WriteTo_Hex_MultiChar(t *testing.T) {
	// "AB" → BOM + 0x0041 + 0x0042
	s := NewHexString("AB")
	var buf bytes.Buffer
	_, err := s.WriteTo(&buf)
	if err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	want := "<FEFF00410042>"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestString_WriteTo_ByteCountMatches(t *testing.T) {
	s := NewHexString("Hello")
	var buf bytes.Buffer
	n, _ := s.WriteTo(&buf)
	if n != int64(buf.Len()) {
		t.Fatalf("byte count mismatch: WriteTo=%d buf.Len=%d", n, buf.Len())
	}
}

func TestStringToUTF16BE(t *testing.T) {
	// Empty string should give just the BOM
	got := stringToUTF16BE("")
	if len(got) != 2 || got[0] != 0xFE || got[1] != 0xFF {
		t.Fatalf("expected BOM only, got %v", got)
	}

	// "A" (U+0041) → BOM + 0x00 + 0x41
	got = stringToUTF16BE("A")
	want := []byte{0xFE, 0xFF, 0x00, 0x41}
	if !bytes.Equal(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestString_WriteTo_Literal_Exact(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", `()`},
		{"Adobe", `(Adobe)`},
		{`a(b)\c`, `(a\(b\)\\c)`},
		// 'é' (U+00E9) → BOM + 00 E9; bytes ≥ 0x7F as three-digit octal.
		{"é", `(\376\377` + "\x00" + `\351)`},
		{"é1", `(\376\377` + "\x00" + `\351` + "\x00" + `1)`},
		// U+1F600 → surrogate pair D83D DE00.
		{"😀", `(\376\377\330=\336` + "\x00" + `)`},
	}
	for _, tc := range cases {
		var buf bytes.Buffer
		if _, err := NewString(tc.in).WriteTo(&buf); err != nil {
			t.Fatal(err)
		}
		if got := buf.String(); got != tc.want {
			t.Errorf("NewString(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestString_WriteTo_Hex_SurrogatePair(t *testing.T) {
	var buf bytes.Buffer
	if _, err := NewHexString("😀").WriteTo(&buf); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "<FEFFD83DDE00>"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
