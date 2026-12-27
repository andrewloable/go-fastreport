package engine_test

// Footers at a page or column break, and the bands that end a page.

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

// smallPage makes the first page of r 100px high.
func smallPage(r *reportpkg.Report) *reportpkg.ReportPage {
	pg := r.Pages()[0]
	pg.TopMargin, pg.BottomMargin, pg.LeftMargin, pg.RightMargin = 0, 0, 0, 0
	pg.PaperHeight = 100 / 3.78
	return pg
}

// numberRows returns rows 1..n of column V, in group g.
func numberRows(g string, n int) (rows [][]any) {
	for i := 1; i <= n; i++ {
		rows = append(rows, []any{g, i})
	}
	return
}

// layout runs r and returns "text@top" of every text, with "|" between pages. It
// fails when two bands of the same column overlap.
func layout(t *testing.T, r *reportpkg.Report) string {
	t.Helper()
	e := engine.New(r)
	if err := e.Run(engine.DefaultRunOptions()); err != nil {
		t.Fatal(err)
	}
	var pages []string
	for i := 0; i < e.PreparedPages().Count(); i++ {
		var out []string
		bottom := map[float32]float32{}
		for _, b := range e.PreparedPages().GetPage(i).Bands {
			if b.Top < bottom[b.Left]-0.1 {
				t.Errorf("page %d: band %s at %v overlaps the band that ends at %v", i+1, b.Name, b.Top, bottom[b.Left])
			}
			bottom[b.Left] = b.Top + b.Height
			for _, o := range b.Objects {
				at := fmt.Sprintf("%.0f", b.Top+o.Top)
				if o.Left != 0 {
					at = fmt.Sprintf("%.0f,", o.Left) + at
				}
				out = append(out, o.Text+"@"+at)
			}
		}
		pages = append(pages, strings.Join(out, " "))
	}
	return strings.Join(pages, "|")
}

func wantLayout(t *testing.T, r *reportpkg.Report, want string) {
	t.Helper()
	if got := layout(t, r); got != want {
		t.Errorf("\nprinted %s\nwant    %s", got, want)
	}
}

// setupBand gives b a name, a height of 10 and a text.
func setupBand(b *band.BandBase, name, text string) {
	b.SetName(name)
	b.SetHeight(10)
	b.Objects().Add(flowText(name+"Text", text))
}

func addColumnFooter(pg *reportpkg.ReportPage, text string) *band.ColumnFooterBand {
	cf := band.NewColumnFooterBand()
	setupBand(&cf.BandBase, "CF", text)
	pg.SetColumnFooter(cf)
	return cf
}

func addPageFooter(pg *reportpkg.ReportPage) *band.PageFooterBand {
	pf := band.NewPageFooterBand()
	setupBand(&pf.BandBase, "PF", "PF")
	pg.SetPageFooter(pf)
	return pf
}

func repeatedDataFooter(db *band.DataBand, text string) {
	f := band.NewDataFooterBand()
	setupBand(&f.BandBase, "DF", text)
	f.SetRepeatOnEveryPage(true)
	db.SetFooter(f)
}

func childBand(name string) *band.ChildBand {
	c := band.NewChildBand()
	setupBand(&c.BandBase, name, name)
	return c
}

// rowReport prints n rows of 30px on 100px pages.
func rowReport(t *testing.T, n int) (*reportpkg.Report, *reportpkg.ReportPage, *band.DataBand) {
	ds := flowDS(t, "A", "G,V", numberRows("g", n)...)
	db := flowDataBand("D", "[A.V]", ds)
	db.SetHeight(30)
	r := flowReport(db, ds)
	return r, smallPage(r), db
}

func TestPageBreak_ColumnFooter(t *testing.T) {
	r, pg, _ := rowReport(t, 3)
	addColumnFooter(pg, "CF")
	addPageFooter(pg)
	wantLayout(t, r, "1@0 2@30 CF@60 PF@90|3@0 CF@30 PF@90")
}

// Children of the footers print with them, although no free space is left.
func TestPageBreak_FooterChildren(t *testing.T) {
	r, pg, db := rowReport(t, 3)
	addColumnFooter(pg, "CF").SetChild(childBand("CC"))
	repeatedDataFooter(db, "DF")
	db.Footer().SetChild(childBand("DC"))
	wantLayout(t, r, "1@0 2@30 DF@60 DC@70 CF@80 CC@90|3@0 DF@30 DC@40 CF@50 CC@60")

	r, pg, _ = rowReport(t, 3)
	addPageFooter(pg).SetChild(childBand("PC"))
	wantLayout(t, r, "1@0 2@30 PF@80 PC@90|3@0 PF@80 PC@90")
}

func TestPageBreak_RepeatedDataFooter(t *testing.T) {
	r, pg, db := rowReport(t, 5)
	repeatedDataFooter(db, "DF")
	addColumnFooter(pg, "CF")
	wantLayout(t, r, "1@0 2@30 DF@60 CF@70|3@0 4@30 DF@60 CF@70|5@0 DF@30 CF@40")
}

func TestPageBreak_RepeatedGroupFooters(t *testing.T) {
	rows := append(numberRows("a", 3), []any{"b", 4})
	ds := flowDS(t, "A", "G,V", rows...)
	db := flowDataBand("D", "[A.V]", ds)
	db.SetHeight(30)
	gh := flowGroup("G", "[A.G]", nil, db)
	f := band.NewGroupFooterBand()
	setupBand(&f.BandBase, "GF", "/[A.G]")
	f.SetRepeatOnEveryPage(true)
	gh.SetGroupFooter(f)
	r := flowReport(gh, ds)
	smallPage(r)
	wantLayout(t, r, "G:a@0 1@10 2@40 /a@70|3@0 /a@30 G:b@40 4@50 /b@80")
}

// A total printed on a repeated footer restarts on every page only with
// ResetOnReprint.
func TestPageBreak_RepeatedFooterTotals(t *testing.T) {
	for _, reset := range []bool{false, true} {
		r, _, db := rowReport(t, 5)
		repeatedDataFooter(db, "n[T]")
		at := data.NewAggregateTotal("T")
		at.TotalType = data.TotalTypeCount
		at.Evaluator, at.PrintOn = "D", "DF"
		at.ResetAfterPrint, at.ResetOnReprint = true, reset
		r.Dictionary().AddAggregateTotal(at)
		want := "1@0 2@30 3@60 n3@90|4@0 5@30 n5@60"
		if reset {
			want = "1@0 2@30 3@60 n3@90|4@0 5@30 n2@60"
		}
		wantLayout(t, r, want)
	}
}

func TestPageBreak_KeptRowsAndRepeatedFooter(t *testing.T) {
	// Row 2 of the master moves to page 2 with its details: the footer on page 1
	// follows row 1 and does not count row 2.
	master := flowDS(t, "M", "ID", []any{1}, []any{2})
	detail := flowDS(t, "A", "V", []any{"x"}, []any{"y"})
	db := flowDataBand("D", "[M.ID]", master)
	db.SetHeight(20)
	db.SetKeepDetail(true)
	db.Objects().Add(flowDataBand("S", "[A.V]", detail))
	db.Objects().Get(1).(*band.DataBand).SetHeight(15)
	repeatedDataFooter(db, "n[T]")
	at := data.NewAggregateTotal("T")
	at.TotalType = data.TotalTypeCount
	at.Evaluator, at.PrintOn = "D", "DF"
	r := flowReport(db, master, detail)
	r.Dictionary().AddAggregateTotal(at)
	smallPage(r)
	wantLayout(t, r, "1@0 x@20 y@35 n1@50|2@0 x@20 y@35 n2@50")
}

func TestColumnBreak_FootersAndRepeatedBands(t *testing.T) {
	r, pg, db := rowReport(t, 7)
	pg.Columns.Count = 2
	pg.Columns.Positions = []float32{0, 100 / 3.78}
	addColumnFooter(pg, "CF")
	repeatedDataFooter(db, "DF")
	h := band.NewDataHeaderBand()
	setupBand(&h.BandBase, "DH", "DH")
	h.SetRepeatOnEveryPage(true)
	db.SetHeader(h)
	// The last column of the last page is the second one: all bands stay in it.
	wantLayout(t, r, "DH@0 1@10 2@40 DF@70 CF@80 DH@100,0 3@100,10 4@100,40 DF@100,70 CF@100,80|"+
		"DH@0 5@10 6@40 DF@70 CF@80 DH@100,0 7@100,10 DF@100,40 CF@100,50")
}

// Repeated bands of a subreport stay at the X position of the subreport.
func TestPageBreak_RepeatedBandsOfSubreport(t *testing.T) {
	r, _, db := rowReport(t, 3)
	r.Pages()[0].SetName("Page1")
	repeatedDataFooter(db, "DF")
	h := band.NewDataHeaderBand()
	setupBand(&h.BandBase, "DH", "DH")
	h.SetRepeatOnEveryPage(true)
	db.SetHeader(h)
	sub := reportpkg.NewReportPage()
	sub.SetName("Sub")
	sub.AddBand(db)
	r.AddPage(sub)
	host := flowDataBand("H", "", nil)
	so := object.NewSubreportObject()
	so.SetName("SR")
	so.SetReportPageName("Sub")
	so.SetLeft(50)
	so.SetHeight(10)
	host.Objects().RemoveAt(0)
	host.Objects().Add(so)
	main := reportpkg.NewReportPage()
	main.SetName("Main")
	main.AddBand(host)
	r.RemovePage(r.Pages()[0])
	r.AddPage(main)
	main.TopMargin, main.BottomMargin, main.LeftMargin, main.RightMargin = 0, 0, 0, 0
	main.PaperHeight = 100 / 3.78
	wantLayout(t, r, "DH@50,0 1@50,10 2@50,40 DF@50,70|DH@50,0 3@50,10 DF@50,40")
}

func addSummary(pg *reportpkg.ReportPage, height float32) *band.ReportSummaryBand {
	s := band.NewReportSummaryBand()
	setupBand(&s.BandBase, "RS", "RS")
	s.SetHeight(height)
	pg.SetReportSummary(s)
	return s
}

func TestReportSummary_ColumnFooterFirst(t *testing.T) {
	r, pg, _ := rowReport(t, 2)
	addColumnFooter(pg, "CF")
	addSummary(pg, 20)
	wantLayout(t, r, "1@0 2@30 CF@60 RS@70")
}

// C# ends the page first, which prints its column footer, and prints the column
// footer of the new page before the summary.
func TestReportSummary_MovesToNextPage(t *testing.T) {
	r, pg, _ := rowReport(t, 2)
	addColumnFooter(pg, "CF")
	addPageFooter(pg)
	addSummary(pg, 40)
	wantLayout(t, r, "1@0 2@30 CF@60 PF@90|CF@0 RS@10 PF@90")
}

func TestReportSummary_Breaks(t *testing.T) {
	r, pg, _ := rowReport(t, 1)
	addColumnFooter(pg, "CF")
	addPageFooter(pg)
	s := addSummary(pg, 80)
	s.SetCanBreak(true)
	s.Objects().Add(flowText("T2", "RS2"))
	s.Objects().Get(1).(*object.TextObject).SetTop(60)
	wantLayout(t, r, "1@0 CF@30 RS@40 CF@80 PF@90|CF@0 RS2@30 PF@90")
}

// The child that fills unused space stops at the page footer.
func TestPageBreak_FillUnusedSpace(t *testing.T) {
	r, pg, db := rowReport(t, 2)
	addPageFooter(pg)
	db.SetHeight(55)
	db.Objects().Get(0).(*object.TextObject).SetHeight(55)
	child := childBand("C")
	child.SetHeight(20)
	child.FillUnusedSpace = true
	db.SetChild(child)
	wantLayout(t, r, "C@0 1@20 PF@90|C@0 2@20 PF@90")
}
