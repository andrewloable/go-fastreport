package engine

import (
	"testing"
	"time"

	"github.com/andrewloable/go-fastreport/data"
	"github.com/andrewloable/go-fastreport/format"
	"github.com/andrewloable/go-fastreport/object"
	"github.com/andrewloable/go-fastreport/reportpkg"
)

func TestPreparedObjectValue(t *testing.T) {
	r := reportpkg.NewReport()
	r.AddPage(reportpkg.NewReportPage())
	date := time.Date(2024, 3, 5, 0, 0, 0, 0, time.UTC)
	r.Dictionary().AddParameter(&data.Parameter{Name: "Num", Value: 1234.5})
	r.Dictionary().AddParameter(&data.Parameter{Name: "Int", Value: 7})
	r.Dictionary().AddParameter(&data.Parameter{Name: "Code", Value: "00123"})
	r.Dictionary().AddParameter(&data.Parameter{Name: "Day", Value: date})
	e := New(r)
	if err := e.Run(DefaultRunOptions()); err != nil {
		t.Fatal(err)
	}
	number, day := format.NewNumberFormat(), &format.DateFormat{Format: "d"}
	for _, tc := range []struct {
		in      string
		formats []format.Format
		text    string
		value   any
	}{
		{"[Num]", nil, "1234.5", 1234.5},
		{"[Num]", []format.Format{number}, "1,234.50", 1234.5},
		{"[Num]", []format.Format{number, day}, "1,234.50", 1234.5},
		{"[[Num] * 2]", nil, "2469", 2469.0},
		{"[Int]", nil, "7", int64(7)},
		{"[Day]", []format.Format{day}, "3/5/2024", date},
		{"[Code]", nil, "00123", nil},
		{"[Code]", []format.Format{format.NewGeneralFormat()}, "00123", nil},
		{"[Int > 5]", nil, "true", nil},
		{"[Num] [Day]", []format.Format{number, day}, "1,234.50 3/5/2024", nil},
		{"Sum: [Num]", []format.Format{number}, "Sum: 1,234.50", nil},
		{"12", nil, "12", nil},
	} {
		obj := object.NewTextObject()
		obj.SetText(tc.in)
		if len(tc.formats) == 1 {
			obj.SetFormat(tc.formats[0])
		} else if len(tc.formats) > 1 {
			fc := format.NewCollection()
			for _, f := range tc.formats {
				fc.Add(f)
			}
			obj.SetFormats(fc)
		}
		po := e.buildPreparedObject(obj)
		if po.Text != tc.text || po.Value != tc.value {
			t.Errorf("%s: got %q, %#v, want %q, %#v", tc.in, po.Text, po.Value, tc.text, tc.value)
		}
	}
}
