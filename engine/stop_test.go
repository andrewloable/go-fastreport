package engine

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/data"
	"github.com/andrewloable/go-fastreport/object"
	"github.com/andrewloable/go-fastreport/report"
	"github.com/andrewloable/go-fastreport/reportpkg"
)

// hookDS is a data source of n rows that calls onNext with the number of rows
// read so far.
type hookDS struct {
	*data.BaseDataSource
	reads  int
	onNext func(reads int)
}

func newHookDS(n int) *hookDS {
	ds := &hookDS{BaseDataSource: data.NewBaseDataSource("T")}
	ds.SetAlias("T")
	ds.AddColumn(data.Column{Name: "ID"})
	ds.AddColumn(data.Column{Name: "Parent"})
	ds.AddColumn(data.Column{Name: "Group"})
	for i := 1; i <= n; i++ {
		ds.AddRow(map[string]any{"ID": i, "Parent": 0, "Group": i / 10})
	}
	if err := ds.Init(); err != nil {
		panic(err)
	}
	return ds
}

func (d *hookDS) Next() error {
	d.reads++
	if d.onNext != nil {
		d.onNext(d.reads)
	}
	return d.BaseDataSource.Next()
}

// stopReport returns a report with a page footer and one data
// band of the given row height bound to ds, optionally inside a group.
func stopReport(ds *hookDS, rowHeight float32, grouped bool) (*reportpkg.Report, *band.DataBand) {
	r := reportpkg.NewReport()
	pg := reportpkg.NewReportPage()
	pg.SetName("Page1")
	r.AddPage(pg)

	ftr := band.NewPageFooterBand()
	ftr.SetName("PageFooter1")
	ftr.SetHeight(20)
	ftr.SetVisible(true)
	txt := object.NewTextObject()
	txt.SetName("FooterText")
	txt.SetWidth(200)
	txt.SetHeight(20)
	txt.SetText("[Page] of [TotalPages]")
	ftr.Objects().Add(txt)
	pg.SetPageFooter(ftr)

	db := band.NewDataBand()
	db.SetName("Data1")
	db.SetHeight(rowHeight)
	db.SetVisible(true)
	db.SetDataSource(ds)
	if grouped {
		gh := band.NewGroupHeaderBand()
		gh.SetName("Group1")
		gh.SetHeight(10)
		gh.SetVisible(true)
		gh.SetCondition("[T.Group]")
		gh.SetData(db)
		pg.AddBand(gh)
	} else {
		pg.AddBand(db)
	}
	return r, db
}

// layoutOf lists the bands and texts of every prepared page.
func layoutOf(e *ReportEngine) string {
	var sb strings.Builder
	for i := 0; i < e.preparedPages.Count(); i++ {
		fmt.Fprintf(&sb, "page %d\n", i+1)
		for _, b := range e.preparedPages.GetPage(i).Bands {
			fmt.Fprintf(&sb, "%s top=%v", b.Name, b.Top)
			for _, o := range b.Objects {
				fmt.Fprintf(&sb, " %q", o.Text)
			}
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

func TestRun_ContextCancelStopsRows(t *testing.T) {
	columns := func(layout band.ColumnLayout) func(*band.DataBand) {
		return func(db *band.DataBand) {
			_ = db.Columns().SetCount(2)
			db.Columns().Layout = layout
		}
	}
	for name, setup := range map[string]func(*band.DataBand){
		"plain":          func(*band.DataBand) {},
		"across columns": columns(band.ColumnLayoutAcrossThenDown),
		"down columns":   columns(band.ColumnLayoutDownThenAcross),
		"hierarchy": func(db *band.DataBand) {
			db.SetIDColumn("ID")
			db.SetParentIDColumn("Parent")
		},
		"group": func(*band.DataBand) {},
	} {
		t.Run(name, func(t *testing.T) {
			ds := newHookDS(200)
			r, db := stopReport(ds, 20, name == "group")
			setup(db)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			// Cancel from the third printed row.
			printed := 0
			txt := object.NewTextObject()
			txt.SetName("RowText")
			txt.SetWidth(50)
			txt.SetHeight(20)
			txt.SetText("[Tick()]")
			db.Objects().Add(txt)
			seen := map[int]bool{}
			r.RegisterFunction("Tick", func([]any) (any, error) {
				seen[db.AbsRowNo()] = true
				if printed = len(seen); printed == 3 {
					cancel()
				}
				return "x", nil
			})

			e := New(r)
			opts := DefaultRunOptions()
			opts.Context = ctx
			err := e.Run(opts)
			if !errors.Is(err, context.Canceled) {
				t.Errorf("Run error = %v, want context.Canceled", err)
			}
			if printed != 3 {
				t.Errorf("%d rows printed, want 3", printed)
			}
		})
	}
}

func TestRun_ContextCancelInNext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ds := newHookDS(100)
	ds.onNext = func(reads int) {
		if reads == 5 {
			cancel()
		}
	}
	r, _ := stopReport(ds, 20, false)
	r.DoublePass = true
	e := New(r)
	opts := DefaultRunOptions()
	opts.Context = ctx
	if err := e.Run(opts); !errors.Is(err, context.Canceled) {
		t.Errorf("Run error = %v, want context.Canceled", err)
	}
	if ds.reads > 6 { // the footer code steps back and forth once
		t.Errorf("%d rows read after a cancel at row 5", ds.reads)
	}
}

// An expression error is not hidden by a cancelled context.
func TestRun_ExpressionErrorWinsOverCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ds := newHookDS(10)
	ds.onNext = func(int) { cancel() }
	r, db := stopReport(ds, 20, false)
	db.SetVisibleExpression("[NoSuchThing] > 1")
	e := New(r)
	opts := DefaultRunOptions()
	opts.Context = ctx
	if err := e.Run(opts); err == nil || !strings.Contains(err.Error(), "visible expression") {
		t.Errorf("Run error = %v, want the expression error", err)
	}
}

// A stopped run ends its page and leaves nothing behind that changes the next.
func TestRun_AfterCancelIsClean(t *testing.T) {
	run := func(e *ReportEngine, ctx context.Context) error {
		opts := DefaultRunOptions()
		opts.Context = ctx
		return e.Run(opts)
	}
	fresh := func() (*hookDS, *ReportEngine) {
		ds := newHookDS(100)
		r, db := stopReport(ds, 20, false)
		db.SetKeepTogether(true)
		return ds, New(r)
	}
	_, want := fresh()
	if err := run(want, context.Background()); err != nil {
		t.Fatal(err)
	}

	ds, e := fresh()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ds.onNext = func(reads int) {
		if reads == 3 {
			cancel()
		}
	}
	if err := run(e, ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error = %v, want context.Canceled", err)
	}
	if got := layoutOf(e); !strings.Contains(got, "PageFooter1") {
		t.Errorf("the stopped page has no footer:\n%s", got)
	}
	ds.onNext = nil
	if err := run(e, context.Background()); err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if got := layoutOf(e); got != layoutOf(want) {
		t.Errorf("second Run differs from a fresh one:\n%s\nwant\n%s", got, layoutOf(want))
	}
}

// Abort comes from another goroutine, through the report or the engine.
func TestAbort_FromAnotherGoroutine(t *testing.T) {
	for _, via := range []string{"report", "engine"} {
		t.Run(via, func(t *testing.T) {
			ds := newHookDS(100)
			r, _ := stopReport(ds, 20, false)
			e := New(r)
			abort, aborted := r.Abort, r.Aborted
			if via == "engine" {
				abort, aborted = e.Abort, e.Aborted
			}
			ds.onNext = func(reads int) {
				if reads == 3 {
					go abort()
					for !aborted() { // no other synchronization, for -race
						runtime.Gosched()
					}
				}
			}
			if err := e.Run(DefaultRunOptions()); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if !e.Aborted() {
				t.Error("engine.Aborted() = false")
			}
			got := layoutOf(e)
			if n := strings.Count(got, "Data1"); n != 3 {
				t.Errorf("%d rows printed, want 3", n)
			}
			if !strings.Contains(got, "PageFooter1") {
				t.Error("the stopped page has no footer")
			}

			// The next run starts afresh.
			ds.onNext = nil
			if err := e.Run(DefaultRunOptions()); err != nil {
				t.Fatalf("second Run: %v", err)
			}
			if n := strings.Count(layoutOf(e), "Data1"); n != 100 || e.Aborted() {
				t.Errorf("second Run: %d rows, Aborted() = %v", n, e.Aborted())
			}
		})
	}
}

// Report.Abort stops Prepare, which returns the pages made so far.
func TestAbort_Prepare(t *testing.T) {
	ds := newHookDS(100)
	r, _ := stopReport(ds, 20, false)
	ds.onNext = func(reads int) {
		if reads == 3 {
			r.Abort()
		}
	}
	if err := r.Prepare(); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if n := r.PreparedPages().Count(); n != 1 || !r.Aborted() {
		t.Errorf("%d pages, Aborted() = %v, want 1 page and true", n, r.Aborted())
	}
}

// MaxPages ends the run early, with the pages an unlimited run would start with.
func TestRun_MaxPagesStopsReading(t *testing.T) {
	for _, tc := range []struct {
		name                string
		double, grouped     bool
		runLimit, reportMax int
		wantTotal           string // [TotalPages] in the page footer
	}{
		{name: "run option", runLimit: 2, wantTotal: "0"},
		{name: "report property", reportMax: 2, wantTotal: "0"},
		{name: "smallest limit", runLimit: 5, reportMax: 2, wantTotal: "0"},
		{name: "group", grouped: true, runLimit: 2, wantTotal: "0"},
		{name: "double pass", double: true, runLimit: 2, wantTotal: "2"},
		{name: "double pass group", double: true, grouped: true, reportMax: 2, wantTotal: "2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := func(limited bool) (*hookDS, *ReportEngine) {
				ds := newHookDS(1000)
				r, _ := stopReport(ds, 450, tc.grouped)
				r.DoublePass = tc.double
				opts := DefaultRunOptions()
				if limited {
					opts.MaxPages, r.MaxPages = tc.runLimit, tc.reportMax
				}
				e := New(r)
				if err := e.Run(opts); err != nil {
					t.Fatalf("Run: %v", err)
				}
				return ds, e
			}
			ds, e := run(true)
			if n := e.PreparedPages().Count(); n != 2 {
				t.Fatalf("%d pages, want 2", n)
			}
			if e.TotalPages() != 2 || e.PageNo() != 2 {
				t.Errorf("after the run: page %d of %d, want 2 of 2", e.PageNo(), e.TotalPages())
			}
			if e.Aborted() {
				t.Error("a page limit is not an abort")
			}
			// Grouping reads the whole source once to build the group tree.
			max := 20
			if tc.grouped {
				max += 1000 // sorting and the tree
				if tc.double {
					max += 1000
				}
			}
			if ds.reads > max {
				t.Errorf("%d rows read, want at most %d", ds.reads, max)
			}
			_, full := run(false)
			full.PreparedPages().TrimTo(2)
			want := layoutOf(full)
			for _, p := range []string{"1", "2"} {
				fullTotal := fmt.Sprint(full.TotalPages())
				if !tc.double {
					fullTotal = "0"
				}
				want = strings.Replace(want, p+" of "+fullTotal, p+" of "+tc.wantTotal, 1)
			}
			if got := layoutOf(e); got != want {
				t.Errorf("got\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// A page printed on the previous one needs no new page, so the limit does not
// skip it.
func TestRun_MaxPagesPrintOnPreviousPage(t *testing.T) {
	r, _ := stopReport(newHookDS(1), 20, false)
	pg := reportpkg.NewReportPage()
	pg.SetName("Page2")
	pg.PrintOnPreviousPage = true
	db := band.NewDataBand()
	db.SetName("Data2")
	db.SetHeight(20)
	db.SetVisible(true)
	db.SetDataSource(newHookDS(1))
	pg.AddBand(db)
	r.AddPage(pg)

	e := New(r)
	opts := DefaultRunOptions()
	opts.MaxPages = 1
	if err := e.Run(opts); err != nil {
		t.Fatal(err)
	}
	if got := layoutOf(e); !strings.Contains(got, "Data2") {
		t.Errorf("Data2 is missing:\n%s", got)
	}
}

// A footer for the last page only makes no room for itself on an extra page
// when the limit ends the report.
func TestRun_MaxPagesLastPageFooter(t *testing.T) {
	r, _ := stopReport(newHookDS(10), 450, false)
	r.DoublePass = true
	r.Pages()[0].PageFooter().SetPrintOn(report.PrintOnLastPage)
	e := New(r)
	opts := DefaultRunOptions()
	opts.MaxPages = 2
	if err := e.Run(opts); err != nil {
		t.Fatal(err)
	}
	if got := layoutOf(e); !strings.Contains(got, `"2 of 2"`) || e.TotalPages() != 2 {
		t.Errorf("TotalPages() = %d, want 2; pages:\n%s", e.TotalPages(), got)
	}
}
