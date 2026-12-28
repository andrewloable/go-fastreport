package engine_test

import (
	"testing"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/data"
	"github.com/andrewloable/go-fastreport/engine"
	"github.com/andrewloable/go-fastreport/object"
	"github.com/andrewloable/go-fastreport/reportpkg"
)

// breakText returns a text at top that starts a new page.
func breakText(name string, top float32) *object.TextObject {
	o := flowText(name, name)
	o.SetTop(top)
	o.SetPageBreak(true)
	return o
}

func TestPageBreakObject_SplitsBand(t *testing.T) {
	r, _, db := rowReport(t, 2)
	db.SetHeight(50)
	db.Objects().Add(breakText("B", 20))
	db.SetChild(childBand("C"))
	wantLayout(t, r, "1@0|B@0 C@30 2@40|B@0 C@30")
}

func TestPageBreakObject_SeveralAndFirst(t *testing.T) {
	r, _, db := rowReport(t, 1)
	db.SetHeight(50)
	db.Objects().Add(breakText("B", 20))
	db.Objects().Add(breakText("E", 35))
	wantLayout(t, r, "1@0|B@0|E@0")

	// As in C#, a break on the first object leaves the page before it.
	r, _, db = rowReport(t, 1)
	db.Objects().Get(0).(*object.TextObject).SetPageBreak(true)
	wantLayout(t, r, "|1@0")
}

// Only the first part has to fit on the page.
func TestPageBreakObject_FreeSpace(t *testing.T) {
	r, pg, db := rowReport(t, 1)
	db.SetHeight(80)
	db.Objects().Add(breakText("B", 20))
	addPageHeader(pg, 0).SetHeight(40)
	wantLayout(t, r, "PH@0 1@40|PH@0 B@40")
}

func TestPageBreakObject_TotalsOnce(t *testing.T) {
	r, _, db := rowReport(t, 2)
	db.Objects().Add(breakText("B", 20))
	db.SetChild(childBand("C"))
	repeatedDataFooter(db, "n[T]")
	at := data.NewAggregateTotal("T")
	at.TotalType = data.TotalTypeCount
	at.Evaluator, at.PrintOn = "D", "DF"
	r.Dictionary().AddAggregateTotal(at)
	wantLayout(t, r, "1@0 n0@20|B@0 C@10 2@20 n1@40|B@0 C@10 n2@20")
}

func TestPageBreakObject_ReportTitle(t *testing.T) {
	r, pg, _ := rowReport(t, 1)
	addTitle(pg)
	wantLayout(t, r, "T@0|B@0 1@20")
}

func addTitle(pg *reportpkg.ReportPage) {
	rt := band.NewReportTitleBand()
	setupBand(&rt.BandBase, "RT", "T")
	rt.SetHeight(40)
	rt.Objects().Add(breakText("B", 20))
	pg.SetReportTitle(rt)
}

// An object that is not printed must not move the growth of the one below it.
func TestLayout_HiddenObjectBeforeGrowingOne(t *testing.T) {
	for _, hide := range []func(*object.TextObject){
		func(o *object.TextObject) { o.SetPrintOn(16) },
		func(o *object.TextObject) { o.SetPrintable(false) },
	} {
		r, _, db := rowReport(t, 1)
		db.SetCanGrow(true)
		hidden := flowText("H", "hidden")
		hide(hidden)
		grow := flowText("Grow", "a\nb\nc\nd")
		grow.SetTop(10)
		grow.SetWidth(100)
		grow.SetCanGrow(true)
		below := flowText("Below", "below")
		below.SetTop(30)
		for _, o := range []*object.TextObject{hidden, grow, below} {
			o.SetHeight(10)
			db.Objects().Add(o)
		}
		e := engine.New(r)
		if err := e.Run(engine.DefaultRunOptions()); err != nil {
			t.Fatal(err)
		}
		objs := e.PreparedPages().GetPage(0).Bands[0].Objects
		if len(objs) != 3 || objs[1].Height <= 30 || objs[2].Top <= 40 {
			t.Errorf("objects %+v", objs)
		}
	}
}
