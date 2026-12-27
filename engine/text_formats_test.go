package engine

import (
	"testing"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/format"
	"github.com/andrewloable/go-fastreport/object"
	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/reportpkg"
)

// Each expression in a text uses the format at its own index; extra
// expressions use the first one. C# ref: TextObjectBase.FormatValue.
func TestTextObject_FormatPerExpression(t *testing.T) {
	format.SetLocale("en-US")
	defer format.SetLocale("")
	pct := &format.PercentFormat{DecimalDigits: 2, DecimalSeparator: ".", PercentSymbol: "%", PositivePattern: 1}
	pair := func() *format.Collection {
		c := format.NewCollection()
		c.Add(format.NewCurrencyFormat())
		c.Add(pct)
		return c
	}
	for _, c := range []struct {
		name  string
		text  string
		setup func(*object.TextObject)
		want  string
	}{
		{"two formats", "[1.5] [0.25]", func(o *object.TextObject) { o.SetFormats(pair()) }, "$1.50 25.00%"},
		{"extra expression", "[1.5] [0.25] [2]", func(o *object.TextObject) { o.SetFormats(pair()) }, "$1.50 25.00% $2.00"},
		{"single format", "[1.5] [0.25]", func(o *object.TextObject) { o.SetFormat(format.NewCurrencyFormat()) }, "$1.50 $0.25"},
		{"SetFormat replaces the first", "[0.5] [0.25]", func(o *object.TextObject) { o.SetFormats(pair()); o.SetFormat(pct) }, "50.00% 25.00%"},
	} {
		for _, processAt := range []object.ProcessAt{object.ProcessAtDefault, object.ProcessAtReportFinished} {
			r := reportpkg.NewReport()
			pg := reportpkg.NewReportPage()
			title := band.NewReportTitleBand()
			title.SetHeight(20)
			title.SetVisible(true)
			txt := object.NewTextObject()
			txt.SetVisible(true)
			txt.SetWidth(300)
			txt.SetHeight(20)
			txt.SetText(c.text)
			txt.SetProcessAt(processAt)
			c.setup(txt)
			title.Objects().Add(txt)
			pg.SetReportTitle(title)
			r.AddPage(pg)
			e := New(r)
			if err := e.Run(DefaultRunOptions()); err != nil {
				t.Fatal(err)
			}
			if got := firstText(e.PreparedPages()); got != c.want {
				t.Errorf("%s (ProcessAt %v): got %q, want %q", c.name, processAt, got, c.want)
			}
		}
	}
}

// firstText returns the text of the first text object on the first page.
func firstText(pp *preview.PreparedPages) string {
	for _, b := range pp.GetPage(0).Bands {
		for _, o := range b.Objects {
			if o.Kind == preview.ObjectTypeText {
				return o.Text
			}
		}
	}
	return "<no text object>"
}
