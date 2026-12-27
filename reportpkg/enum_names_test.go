package reportpkg

import (
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/object"
)

// Files saved by older versions hold enums as numbers; C# writes names.
func TestLoad_EnumsAsNumberOrName(t *testing.T) {
	for _, attrs := range []string{
		`HorzAlign="1" VertAlign="2" ShiftMode="2" Anchor="3" Dock="1" Duplicates="1"`,
		`HorzAlign="Center" VertAlign="Bottom" ShiftMode="WhenOverlapped" Anchor="Top, Left" Dock="Left" Duplicates="Hide"`,
	} {
		r := NewReport()
		err := r.LoadFromString(`<Report><ReportPage Name="P"><DataBand Name="D"><TextObject Name="T" ` + attrs + `/></DataBand></ReportPage></Report>`)
		if err != nil {
			t.Fatal(err)
		}
		if a := r.FindObject("T").(*object.TextObject).HorzAlign(); a != object.HorzAlignCenter {
			t.Errorf("%s: HorzAlign = %v", attrs, a)
		}
		s, err := r.SaveToString()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`HorzAlign="Center"`, `VertAlign="Bottom"`, `ShiftMode="WhenOverlapped"`, `Duplicates="Hide"`} {
			if !strings.Contains(s, want) {
				t.Errorf("%s: saved report lacks %s:\n%s", attrs, want, s)
			}
		}
	}
}
