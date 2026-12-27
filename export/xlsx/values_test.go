package xlsx_test

import (
	"math"
	"testing"
	"time"

	"github.com/andrewloable/go-fastreport/preview"
	"github.com/xuri/excelize/v2"
)

// A cell with a Value holds a number that Excel can calculate with, and shows
// the same text as the report.
func TestXLSXValues(t *testing.T) {
	date := time.Date(2024, 3, 5, 14, 7, 9, 0, time.FixedZone("X", 3*3600))
	const text = "" // raw cell value of a cell that must stay text
	for _, tc := range []struct {
		value any
		text  string // in the report
		raw   string // stored number
		shown string // when not the same as text
	}{
		{1234.5, "1,234.50", "1234.5", ""},
		{int64(12), "12", "12", ""},
		{1234.567, "1234.567", "1234.567", ""},
		{-1234.5, "-1,234.50", "-1234.5", ""},
		{-1234.5, "($1,234.50)", "-1234.5", ""},
		{-5.0, "$-5.00", "-5", ""},
		{1234.5, "$1,234.50", "1234.5", ""},
		{14.0, "$14,00", "14", "$14.00"}, // Excel applies the separators of its locale
		{1234567.5, "1.234.567,50 €", "1234567.5", "1,234,567.50 €"},
		{0.256, "25.60%", "0.256", ""},
		{0.256, "25.6 %", "0.256", "25.6% "}, // excelize moves the sign, Excel does not
		{25.0, "25%", "25", ""}, // a percent sign that is only text
		{int64(7), "007", "7", ""},
		{0.0, "0.00", "0", ""},
		{date, "3/5/2024", "45356.588298611", ""},
		{date, "3/5/2024 2:07:09\u202fPM", "45356.588298611", "3/5/2024 2:07:09 PM"},
		{date, "Tuesday, March 5, 2024", "45356.588298611", ""},
		{date, "2024-03-05 14:07", "45356.588298611", ""},
		{date, "14:07:09", "45356.588298611", ""},

		{nil, "00123", text, ""},
		{nil, "1234.5", text, ""},
		{12.0, "", text, ""},
		{12.0, "twelve", text, ""},
		{12.0, "13", text, ""},
		{1.0, "Page 1 of 2", text, ""},
		{12345678.0, "1,23,45,678", text, ""},
		{int64(1234567890123456789), "1234567890123456789", text, ""},
		{math.Inf(1), "+Inf", text, ""},
		{date, "week 10", text, ""},
		{time.Date(1850, 1, 1, 0, 0, 0, 0, time.UTC), "1/1/1850", text, ""},
	} {
		f := exportAndRead(t, buildPageWithObjects([]preview.PreparedObject{{Text: tc.text, Value: tc.value, Width: 100, Height: 20}}))
		sheet := f.GetSheetName(0)
		typ, _ := f.GetCellType(sheet, "A1")
		raw, _ := f.GetCellValue(sheet, "A1", excelize.Options{RawCellValue: true})
		if tc.raw == text {
			if typ == excelize.CellTypeUnset && tc.text != "" || raw != tc.text {
				t.Errorf("%v %q: stored as type %v, %q, want text", tc.value, tc.text, typ, raw)
			}
			continue
		}
		if typ != excelize.CellTypeUnset && typ != excelize.CellTypeNumber || len(raw) < len(tc.raw) || raw[:len(tc.raw)] != tc.raw {
			t.Errorf("%v %q: stored as type %v, %q, want number %s", tc.value, tc.text, typ, raw, tc.raw)
		}
		want := tc.shown
		if want == "" {
			want = tc.text
		}
		if shown, err := f.GetCellValue(sheet, "A1"); shown != want {
			t.Errorf("%v %q: shown as %q (%v)", tc.value, tc.text, shown, err)
		}
	}
}

func TestXLSXWordWrapNotShared(t *testing.T) {
	f := exportAndRead(t, buildPageWithObjects([]preview.PreparedObject{
		{Text: "a", WordWrap: true}, {Text: "b", Left: 50},
	}))
	for cell, want := range map[string]bool{"A1": true, "B1": false} {
		id, _ := f.GetCellStyle(f.GetSheetName(0), cell)
		st, err := f.GetStyle(id)
		if err != nil || st.Alignment == nil || st.Alignment.WrapText != want {
			t.Errorf("%s: style %+v (%v), want WrapText %v", cell, st, err, want)
		}
	}
}
