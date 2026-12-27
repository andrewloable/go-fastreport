package engine

import (
	"testing"
	"time"

	"github.com/andrewloable/go-fastreport/format"
	"github.com/andrewloable/go-fastreport/reportpkg"
)

// C# ref: SystemVariables.cs — DateVariable.Value is a DateTime.
func TestDateVariableIsATime(t *testing.T) {
	r := reportpkg.NewReport()
	r.AddPage(reportpkg.NewReportPage())
	e := New(r)
	if err := e.Run(DefaultRunOptions()); err != nil {
		t.Fatal(err)
	}
	e.date = time.Date(2024, 3, 5, 14, 7, 9, 0, time.Local)
	e.syncSystemVariables()

	const text = "3/5/2024 2:07:09\u202fPM"
	for in, want := range map[string]string{
		"[Date]":                   text,
		"Printed on [Date]":        "Printed on " + text,
		`["Printed on " + [Date]]`: "Printed on " + text,
		`[[Date] + "."]`:           text + ".",
		"[ToString([Date])]":       text,
		"[Str([Date])]":            text,
		"[Year([Date])]":           "2024",
		`[Format([Date], "yyyy")]`: "2024",
		"[Time]":                   "14:07:09",
	} {
		if got := e.evalText(in); got != want {
			t.Errorf("%s = %q, want %q", in, got, want)
		}
	}
	if got := e.evalTextWithFormat("[Date]", &format.DateFormat{Format: "d"}); got != "3/5/2024" {
		t.Errorf("short date = %q", got)
	}
	if got := e.evalTextWithFormat("[Date]", format.NewGeneralFormat()); got != text {
		t.Errorf("general = %q", got)
	}
}
