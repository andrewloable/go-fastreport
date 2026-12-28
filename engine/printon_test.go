package engine_test

import (
	"testing"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/engine"
	"github.com/andrewloable/go-fastreport/report"
	"github.com/andrewloable/go-fastreport/reportpkg"
)

// csharpCanPrint is the page part of CanPrint in ReportEngine.Bands.cs, line by line.
func csharpCanPrint(p report.PrintOn, curPage int, isFirstPage, isLastPage bool) bool {
	const first, last, single = report.PrintOnFirstPage, report.PrintOnLastPage, report.PrintOnSinglePage
	canPrint := false
	if p&report.PrintOnOddPages > 0 && curPage%2 == 1 {
		canPrint = true
	}
	if p&report.PrintOnEvenPages > 0 && curPage%2 == 0 {
		canPrint = true
	}
	if isLastPage {
		if p&last == 0 {
			canPrint = false
		}
		if p == last || p == last|single || p == first|last {
			canPrint = true
		}
	}
	if isFirstPage {
		if p&first == 0 {
			canPrint = false
		}
		if p == first || p == first|single || p == first|last {
			canPrint = true
		}
	}
	if isFirstPage && isLastPage {
		canPrint = p&single > 0
	}
	return canPrint
}

func TestPrintOn_Rules(t *testing.T) {
	e := engine.New(reportpkg.NewReport())
	rc := report.NewReportComponentBase()
	for mask := report.PrintOn(1); mask < 64; mask++ {
		rc.SetPrintOn(mask)
		for total := 0; total <= 5; total++ { // 0: not known
			for page := 0; page < 5; page++ {
				want := csharpCanPrint(mask, page, page == 0, page == total-1)
				if got := e.CanPrint(rc, page, total); got != want {
					t.Errorf("mask %06b, page index %d of %d: %v, want %v", mask, page, total, got, want)
				}
			}
		}
	}
}

func addPageHeader(pg *reportpkg.ReportPage, on report.PrintOn) *band.PageHeaderBand {
	ph := band.NewPageHeaderBand()
	setupBand(&ph.BandBase, "PH", "PH")
	ph.SetPrintOn(on)
	pg.SetPageHeader(ph)
	return ph
}

func TestPrintOn_Bands(t *testing.T) {
	const first, last, odd, even = report.PrintOnFirstPage, report.PrintOnLastPage, report.PrintOnOddPages, report.PrintOnEvenPages
	for _, c := range []struct {
		on   report.PrintOn
		dbl  bool
		want string
	}{
		{first, false, "PH@0 1@10 2@40 3@70|4@0 5@30 6@60|7@0"},
		{first | even, false, "PH@0 1@10 2@40 3@70|4@0 5@30 6@60|PH@0 7@10"},
		{odd | even, false, "1@0 2@30 3@60|PH@0 4@10 5@40 6@70|PH@0 7@10"},
		{last, false, "1@0 2@30 3@60|4@0 5@30 6@60|7@0"}, // the last page is not known
	} {
		r, pg, _ := rowReport(t, 7)
		r.DoublePass = c.dbl
		addPageHeader(pg, c.on)
		wantLayout(t, r, c.want)
	}
	r, pg, _ := rowReport(t, 5)
	r.DoublePass = true
	addPageHeader(pg, last)
	wantLayout(t, r, "1@0 2@30 3@60|PH@0 4@10 5@40")
}

func TestPrintOn_ChildOfHiddenBand(t *testing.T) {
	r, pg, _ := rowReport(t, 4)
	addPageHeader(pg, report.PrintOnFirstPage).SetChild(childBand("PC"))
	wantLayout(t, r, "PH@0 PC@10 1@20 2@50|PC@0 3@10 4@40")
}

func TestPrintOn_FooterFreesItsSpace(t *testing.T) {
	r, pg, _ := rowReport(t, 5)
	addPageFooter(pg).SetPrintOn(report.PrintOnFirstPage)
	wantLayout(t, r, "1@0 2@30 3@60 PF@90|4@0 5@30")
	r, pg, db := rowReport(t, 5)
	db.SetHeight(45)
	addPageFooter(pg).SetPrintOn(report.PrintOnFirstPage)
	addPageFooter(pg).SetHeight(20)
	pg.PageFooter().SetPrintOn(report.PrintOnFirstPage)
	wantLayout(t, r, "1@0 PF@80|2@0 3@45|4@0 5@45")
}

func TestPrintOn_RepeatedObject(t *testing.T) {
	r, _, db := rowReport(t, 4)
	h := band.NewDataHeaderBand()
	setupBand(&h.BandBase, "DH", "head")
	again := flowText("Again", "again")
	again.SetPrintOn(report.PrintOnRepeatedBand)
	h.Objects().Add(again)
	h.SetRepeatOnEveryPage(true)
	db.SetHeader(h)
	wantLayout(t, r, "head@0 1@10 2@40 3@70|head@0 again@0 4@10")
}
