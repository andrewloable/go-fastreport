package format

import (
	"testing"
	"time"
)

func TestNetDatePatterns(t *testing.T) {
	v := time.Date(2024, 3, 5, 14, 7, 9, 45_000_000, time.UTC)
	for p, want := range map[string]string{
		"dd/MM/yyyy":             "05/03/2024",
		"dd.MM.yyyy HH:mm":       "05.03.2024 14:07",
		"MMMM d, yyyy":           "March 5, 2024",
		"MMMM d":                 "March 5",
		"yyyy":                   "2024",
		"ddd, d MMM yy":          "Tue, 5 Mar 24",
		"hh:mm tt":               "02:07 PM",
		"h:m:s":                  "2:7:9",
		"HH:mm:ss.fff":           "14:07:09.045",
		"yyyy-MM-ddTHH:mm:sszzz": "2024-03-05T14:07:09+00:00",
		"'Month:' MM":            "Month: 03", // quoted text is never a Go layout token
		`d "de" MMMM`:            "5 de March",
		`HH\h`:                   "14h",
		"2006-01-02":             "2024-03-05", // Go layout, unchanged
		"Monday":                 "Tuesday",    // Go layout without a digit
		"d":                      "3/5/2024",   // standard specifier
	} {
		if got := (&DateFormat{Format: p}).FormatValue(v); got != want {
			t.Errorf("DateFormat %q = %q, want %q", p, got, want)
		}
		if got := (&TimeFormat{Format: p}).FormatValue(v); got != want {
			t.Errorf("TimeFormat %q = %q, want %q", p, got, want)
		}
	}
	morning := time.Date(2024, 3, 5, 9, 0, 0, 0, time.UTC)
	if got := (&TimeFormat{Format: "H:mm"}).FormatValue(morning); got != "9:00" {
		t.Errorf("H:mm = %q, want 9:00", got)
	}
}

func TestToTime_LocalZone(t *testing.T) {
	defer func(l *time.Location) { time.Local = l }(time.Local)
	time.Local = time.FixedZone("X", -5*3600)
	for in, want := range map[string]string{
		"2024-01-15":                "1/15/2024",
		"2024-01-15T03:00:00":       "1/15/2024",
		"2024-01-15T02:00:00+03:00": "1/14/2024", // an offset still converts to local
		"2024-01-15T23:00:00+03:00": "1/15/2024",
	} {
		if got := NewDateFormat().FormatValue(in); got != want {
			t.Errorf("%s = %s, want %s", in, got, want)
		}
	}
}
