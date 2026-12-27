package engine_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/data"
	"github.com/andrewloable/go-fastreport/engine"
	"github.com/andrewloable/go-fastreport/object"
	"github.com/andrewloable/go-fastreport/reportpkg"
)

// totalsFixture is a one-page report with a data band over rows 1..n (column
// Numbers.Value) and a Count total T of its rows.
type totalsFixture struct {
	r    *reportpkg.Report
	dict *data.Dictionary
	pg   *reportpkg.ReportPage
	db   *band.DataBand
	at   *data.AggregateTotal
}

func newTotalsFixture(rows int, rowHeight float32, printOn string) *totalsFixture {
	f := &totalsFixture{r: reportpkg.NewReport(), dict: data.NewDictionary(), pg: reportpkg.NewReportPage(), db: band.NewDataBand()}
	vals := make([]float64, rows)
	for i := range vals {
		vals[i] = float64(i + 1)
	}
	ds := newNumericDS(vals...)
	f.dict.AddDataSource(ds)
	f.at = data.NewAggregateTotal("T")
	f.at.TotalType = data.TotalTypeCount
	f.at.Evaluator = "Data1"
	f.at.PrintOn = printOn
	f.at.ResetAfterPrint = true
	f.dict.AddAggregateTotal(f.at)
	f.r.SetDictionary(f.dict)
	f.db.SetName("Data1")
	f.db.SetHeight(rowHeight)
	f.db.SetDataSource(ds)
	f.pg.AddBand(f.db)
	f.r.AddPage(f.pg)
	return f
}

// totalText returns a text object that prints [T].
func totalText(name string) *object.TextObject {
	txt := object.NewTextObject()
	txt.SetName(name)
	txt.SetText("[T]")
	txt.SetWidth(100)
	txt.SetHeight(20)
	return txt
}

func (f *totalsFixture) addPageFooter() *band.PageFooterBand {
	pf := band.NewPageFooterBand()
	pf.SetName("PF")
	pf.SetHeight(20)
	pf.AddChild(totalText("PFText"))
	f.pg.SetPageFooter(pf)
	return pf
}

// run renders the report and returns "page:text" for every object named name.
func (f *totalsFixture) run(t *testing.T, name string) string {
	t.Helper()
	e := engine.New(f.r)
	if err := e.Run(engine.DefaultRunOptions()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	var out []string
	pp := e.PreparedPages()
	for i := 0; i < pp.Count(); i++ {
		for _, b := range pp.GetPage(i).Bands {
			for _, o := range b.Objects {
				if o.Name == name {
					out = append(out, fmt.Sprintf("%d:%s", i+1, o.Text))
				}
			}
		}
	}
	return strings.Join(out, " ")
}

func (f *totalsFixture) expect(t *testing.T, name, want string) {
	t.Helper()
	if got := f.run(t, name); got != want {
		t.Errorf("%s = %q, want %q", name, got, want)
	}
}

func TestTotals_PageFooterResets(t *testing.T) {
	f := newTotalsFixture(3, 450, "PF")
	f.addPageFooter()
	f.expect(t, "PFText", "1:2 2:1")
	f.expect(t, "PFText", "1:2 2:1") // a second run starts from zero
}

func TestTotals_PageFooterResets_DoublePass(t *testing.T) {
	f := newTotalsFixture(3, 450, "PF")
	f.addPageFooter()
	f.r.DoublePass = true
	f.expect(t, "PFText", "1:2 2:1")
}

// A total starts every run, and the second pass, at zero.
func TestTotals_StartFromZero(t *testing.T) {
	for _, doublePass := range []bool{false, true} {
		f := newTotalsFixture(3, 20, "")
		f.r.DoublePass = doublePass
		title := band.NewReportTitleBand()
		title.SetName("Title")
		title.SetHeight(20)
		title.AddChild(totalText("TitleText"))
		f.pg.SetReportTitle(title)
		f.expect(t, "TitleText", "1:0")
		f.expect(t, "TitleText", "1:0")
	}
}

// A row that breaks over two pages is counted once, on the page it ends on.
func TestTotals_PageFooter_BrokenRow(t *testing.T) {
	f := newTotalsFixture(2, 700, "PF")
	f.addPageFooter()
	f.db.SetCanBreak(true)
	f.expect(t, "PFText", "1:1 2:1")
}

// Rows moved to the next page by KeepTogether count on that page.
func TestTotals_PageFooter_KeptRows(t *testing.T) {
	f := newTotalsFixture(3, 300, "PF")
	f.addPageFooter()
	detail := band.NewDataBand()
	detail.SetName("Detail")
	detail.SetHeight(100)
	detail.SetDataSource(newSliceDS("a", "b"))
	f.db.AddChild(detail)
	f.db.SetKeepDetail(true)
	f.at.Evaluator = "Detail"
	// 500px per master row: two fit on page 1, the third moves as a whole.
	f.expect(t, "PFText", "1:4 2:2")
}

func TestTotals_KeptRowsMoveWithTheirTotal(t *testing.T) {
	f := newTotalsFixture(3, 300, "PF")
	f.addPageFooter()
	detail := band.NewDataBand()
	detail.SetName("Detail")
	detail.SetHeight(150)
	detail.SetDataSource(newSliceDS("a", "b"))
	f.db.AddChild(detail)
	f.db.SetKeepDetail(true)
	f.at.Evaluator = "Detail"
	// 600px per master row: "a" of row 2 fits on page 1 but moves with "b".
	f.expect(t, "PFText", "1:2 2:2 3:2")
}

func TestTotals_ColumnFooter_MultiColumnPage(t *testing.T) {
	f := newTotalsFixture(5, 450, "CF")
	f.pg.SetColumnsCount(2)
	cf := band.NewColumnFooterBand()
	cf.SetName("CF")
	cf.SetHeight(20)
	cf.AddChild(totalText("CFText"))
	f.pg.SetColumnFooter(cf)
	f.expect(t, "CFText", "1:2 1:2 2:1")
}

func TestTotals_PageFooter_MultiColumnPage(t *testing.T) {
	f := newTotalsFixture(5, 450, "PF")
	f.pg.SetColumnsCount(2)
	f.addPageFooter()
	f.expect(t, "PFText", "1:4 2:1")
}

func TestTotals_ReportSummaryAndDataBandColumns(t *testing.T) {
	for _, layout := range []band.ColumnLayout{band.ColumnLayoutAcrossThenDown, band.ColumnLayoutDownThenAcross} {
		f := newTotalsFixture(5, 20, "Sum")
		f.db.SetWidth(200)
		_ = f.db.Columns().SetCount(2)
		f.db.Columns().Layout = layout
		sum := band.NewReportSummaryBand()
		sum.SetName("Sum")
		sum.SetHeight(20)
		sum.AddChild(totalText("SumText"))
		f.pg.SetReportSummary(sum)
		f.expect(t, "SumText", "1:5")
		if got := f.at.Value(); got != 0 {
			t.Errorf("layout %v: total after the summary = %v, want 0", layout, got)
		}
	}
}

// ResetOnReprint decides whether a repeated footer resets the total.
func TestTotals_RepeatedDataFooter(t *testing.T) {
	for reset, want := range map[bool]string{true: "1:2 1:1", false: "1:2 1:3"} {
		f := newTotalsFixture(3, 450, "DF")
		f.at.ResetOnReprint = reset
		f.pg.SetColumnsCount(2)
		df := band.NewDataFooterBand()
		df.SetName("DF")
		df.SetHeight(20)
		df.SetRepeatOnEveryPage(true)
		df.AddChild(totalText("DFText"))
		f.db.SetFooter(df)
		f.expect(t, "DFText", want)
	}
}

// As in C# ShowBand, a row joins the total after its band was printed: the
// band itself prints the total of the rows before it.
func TestTotals_RowPrintsTotalOfPreviousRows(t *testing.T) {
	f := newTotalsFixture(3, 20, "")
	f.db.AddChild(totalText("RowText"))
	f.expect(t, "RowText", "1:0 1:1 1:2")
}

// Hidden rows only count with IncludeInvisibleRows.
func TestTotals_InvisibleRows(t *testing.T) {
	hideRow2 := func(db *band.DataBand) { db.SetVisibleExpression("[Numbers.Value] != 2") }
	hideBand := func(db *band.DataBand) { db.SetVisible(false) }
	for _, tc := range []struct {
		name    string
		hide    func(*band.DataBand)
		include bool
		want    string
	}{
		{"row excluded", hideRow2, false, "1:4"},
		{"row included", hideRow2, true, "1:6"},
		{"band excluded", hideBand, false, "1:0"},
		{"band included", hideBand, true, "1:6"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTotalsFixture(3, 20, "PF")
			f.addPageFooter()
			f.at.TotalType = data.TotalTypeSum
			f.at.Expression = "[Numbers.Value]"
			f.at.IncludeInvisibleRows = tc.include
			tc.hide(f.db)
			f.expect(t, "PFText", tc.want)
		})
	}
}
