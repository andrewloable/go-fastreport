package format

import (
	"math"
	"testing"
	"time"
)

func TestNetFormat(t *testing.T) {
	SetLocale("en-US")
	defer SetLocale("")
	day := time.Date(2024, 3, 5, 14, 7, 0, 0, time.UTC)
	for _, c := range []struct {
		v       any
		pattern string
		want    string
	}{
		{1234.5, "#,##0.00", "1,234.50"},
		{1234567, "#,##0", "1,234,567"},
		{-1234.5, "$#,##0.00", "-$1,234.50"},
		{0.256, "0.0%", "25.6%"},
		{7, "000", "007"},
		{12, "0,000", "0,012"},
		{-3, "0;(0)", "(3)"},
		{3, "0;(0)", "3"},
		{0, "0;(0);'zero'", "zero"},
		{-0.001, "0.00;(0.00);-", "-"},
		{-0.001, "0.00", "0.00"},
		{0.5, "#.##", ".5"},
		{5, "#.##", "5"},
		{5.25, "0.0##", "5.25"},
		{0, "#", ""},
		{5551234, "000-0000", "555-1234"},
		{1234567, "#,##0,K", "1,235K"},
		{2.5, `0.0 \#'0;'`, "2.5 #0;"},
		{1.5, "0.00 €", "1.50 €"},
		{1.5, "N2", "1.50"},
		{1234.5, "N", "1,234.50"},
		{-1234.6, "n0", "-1,235"},
		{1234.5, "F1", "1234.5"},
		{1.5, "C", "$1.50"},
		{0.25, "P0", "25%"},
		{-42, "D5", "-00042"},
		{1.5, "%.2f", "1.50"},
		{"00123", "0.00", "00123"}, // strings ignore the pattern, as in C#
		{day, "dd/MM/yyyy", "05/03/2024"},
		{14*time.Hour + 7*time.Minute, "HH:mm", "14:07"},
		{math.Inf(1), "0.00", "+Inf"},
		{1.5, "", "1.5"},
		{nil, "0.00", ""},
	} {
		if got := NetFormat(c.v, c.pattern); got != c.want {
			t.Errorf("NetFormat(%v, %q) = %q, want %q", c.v, c.pattern, got, c.want)
		}
	}
	if got := (&CustomFormat{Format: "#,##0.00"}).FormatValue(1234.5); got != "1,234.50" {
		t.Errorf("CustomFormat = %q", got)
	}
}
