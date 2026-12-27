package engine_test

// Behaviour tests for data band flow: filters, groups, master-detail, page
// and column breaks. Each test runs a whole report and compares the printed text.

import (
	"fmt"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/data"
	"github.com/andrewloable/go-fastreport/engine"
	"github.com/andrewloable/go-fastreport/matrix"
	"github.com/andrewloable/go-fastreport/object"
	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/report"
	"github.com/andrewloable/go-fastreport/reportpkg"
	"github.com/andrewloable/go-fastreport/utils"
	"github.com/andrewloable/go-fastreport/table"
)

// flowDS builds a data source from a header ("I,P") and rows of values.
func flowDS(t *testing.T, name, cols string, rows ...[]any) *data.BaseDataSource {
	t.Helper()
	ds := data.NewBaseDataSource(name)
	names := strings.Split(cols, ",")
	for _, c := range names {
		ds.AddColumn(data.Column{Name: c})
	}
	for _, r := range rows {
		row := map[string]any{}
		for i, c := range names {
			row[c] = r[i]
		}
		ds.AddRow(row)
	}
	if err := ds.Init(); err != nil {
		t.Fatal(err)
	}
	return ds
}

func flowText(name, text string) *object.TextObject {
	txt := object.NewTextObject()
	txt.SetName(name)
	txt.SetWidth(90)
	txt.SetHeight(10)
	txt.SetText(text)
	return txt
}

func flowDataBand(name, text string, ds band.DataSource) *band.DataBand {
	db := band.NewDataBand()
	db.SetName(name)
	db.SetHeight(10)
	db.SetDataSource(ds)
	db.Objects().Add(flowText(name+"Text", text))
	return db
}

// flowGroup builds a group header; exactly one of nested and db must be set.
func flowGroup(name, cond string, nested *band.GroupHeaderBand, db *band.DataBand) *band.GroupHeaderBand {
	gh := band.NewGroupHeaderBand()
	gh.SetName(name)
	gh.SetHeight(10)
	gh.SetCondition(cond)
	gh.Objects().Add(flowText(name+"Text", name+":"+cond))
	if nested != nil {
		gh.SetNestedGroup(nested)
	}
	gh.SetData(db)
	return gh
}

func flowReport(root report.Base, sources ...*data.BaseDataSource) *reportpkg.Report {
	r := reportpkg.NewReport()
	for _, ds := range sources {
		r.Dictionary().AddDataSource(ds)
	}
	pg := reportpkg.NewReportPage()
	pg.AddBand(root)
	r.AddPage(pg)
	return r
}

// flowOutput runs r and returns all printed texts, joined by spaces; pages are
// separated by "|".
func flowOutput(t *testing.T, r *reportpkg.Report) string {
	t.Helper()
	e := engine.New(r)
	if err := e.Run(engine.DefaultRunOptions()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	return flowPages(e)
}

func flowPages(e *engine.ReportEngine) string {
	var pages []string
	pp := e.PreparedPages()
	for i := 0; i < pp.Count(); i++ {
		var out []string
		for _, b := range pp.GetPage(i).Bands {
			for _, o := range b.Objects {
				if o.Text != "" {
					out = append(out, o.Text)
				}
			}
		}
		pages = append(pages, strings.Join(out, " "))
	}
	return strings.Join(pages, "|")
}

func wantFlow(t *testing.T, r *reportpkg.Report, want string) {
	t.Helper()
	if got := flowOutput(t, r); got != want {
		t.Errorf("printed %q, want %q", got, want)
	}
}

// ── Filter (ivs.1) ────────────────────────────────────────────────────────────

func TestFlow_FilterParameter(t *testing.T) {
	ds := flowDS(t, "A", "V", []any{1}, []any{5}, []any{3}, []any{9})
	db := flowDataBand("D", "[A.V]", ds)
	db.SetFilter("[A.V] > [Min]")
	r := flowReport(db, ds)
	r.Dictionary().AddParameter(&data.Parameter{Name: "Min", Value: 3})
	wantFlow(t, r, "5 9")

	// Nested parameter.
	limits := &data.Parameter{Name: "My Limits"}
	limits.AddParameter(&data.Parameter{Name: "Min", Value: 5})
	r.Dictionary().AddParameter(limits)
	db.SetFilter("[A.V] > [My Limits.Min]")
	wantFlow(t, r, "9")
}

func TestFlow_FilterRelatedColumn(t *testing.T) {
	parent := flowDS(t, "Parent", "ID,Name", []any{1, "x"}, []any{2, "y"})
	child := flowDS(t, "Child", "C,PID", []any{"c1", 1}, []any{"c2", 2}, []any{"c3", 2})
	db := flowDataBand("D", "[Child.C]", child)
	db.SetFilter(`[Child.Parent.Name] == "y"`)
	r := flowReport(db, parent, child)
	r.Dictionary().AddRelation(&data.Relation{Enabled: true, ParentDataSource: parent, ChildDataSource: child,
		ParentColumns: []string{"ID"}, ChildColumns: []string{"PID"}})
	wantFlow(t, r, "c2 c3")
}

func TestFlow_FilterInvalidExpressionIsAnError(t *testing.T) {
	for _, filter := range []string{"[A.Missing] > 3", "[A.V] >", "[A.V] > 3 +++"} {
		for _, grouped := range []bool{false, true} {
			ds := flowDS(t, "A", "V", []any{1}, []any{5})
			db := flowDataBand("D", "[A.V]", ds)
			db.SetFilter(filter)
			var root report.Base = db
			if grouped {
				root = flowGroup("G", "[A.V]", nil, db)
			}
			e := engine.New(flowReport(root, ds))
			if err := e.Run(engine.DefaultRunOptions()); err == nil {
				t.Errorf("filter %q grouped=%v: no error, printed %q", filter, grouped, flowPages(e))
			}
		}
	}
}

// Rows with nulls, and text that looks like a number, must not abort the report.
func TestFlow_FilterMixedValues(t *testing.T) {
	for _, c := range []struct{ typ, filter, want string }{
		{"", "[A.V] > 3", "5"},
		{"System.Int32", "[A.V] < 3", "a"}, // C#: null converts to 0
		{"System.String", `[A.V] == "AB"`, "AB"},
		{"System.String", `[A.V] != ""`, "12 AB"},
	} {
		ds := data.NewBaseDataSource("A")
		ds.AddColumn(data.Column{Name: "V", DataType: c.typ})
		ds.AddColumn(data.Column{Name: "T"})
		if c.typ == "System.String" {
			ds.AddRow(map[string]any{"V": "12", "T": "12"})
			ds.AddRow(map[string]any{"V": "AB", "T": "AB"})
			ds.AddRow(map[string]any{"V": nil, "T": "null"})
		} else {
			ds.AddRow(map[string]any{"V": nil, "T": "a"})
			ds.AddRow(map[string]any{"V": 5, "T": "5"})
		}
		_ = ds.Init()
		db := flowDataBand("D", "[A.T]", ds)
		db.SetFilter(c.filter)
		t.Run(c.filter, func(t *testing.T) { wantFlow(t, flowReport(db, ds), c.want) })
	}
}

// ── Filter inside a group (ivs.2) ─────────────────────────────────────────────

func TestFlow_FilterInGroup(t *testing.T) {
	build := func(filter string) *reportpkg.Report {
		// Group a has rows on both sides of the filter, b only filtered-out rows.
		ds := flowDS(t, "A", "G,V", []any{"a", 1}, []any{"a", 5}, []any{"b", 2}, []any{"c", 9}, []any{"c", 3})
		db := flowDataBand("D", "[A.V]", ds)
		db.SetFilter(filter)
		gh := flowGroup("G", "[A.G]", nil, db)
		ftr := band.NewGroupFooterBand()
		ftr.SetName("F")
		ftr.SetHeight(10)
		ftr.Objects().Add(flowText("FText", "/[A.G]"))
		gh.SetGroupFooter(ftr)
		return flowReport(gh, ds)
	}
	wantFlow(t, build("[A.V] > 4"), "G:a 5 /a G:c 9 /c")
	wantFlow(t, build("[A.V] > 100"), "")
}

// An invalid filter must also be reported from a detail band inside a group.
func TestFlow_FilterErrorInGroupedDetail(t *testing.T) {
	ds := flowDS(t, "A", "V", []any{1})
	detailDS := flowDS(t, "B", "V", []any{1})
	db := flowDataBand("D", "[A.V]", ds)
	detail := flowDataBand("Detail", "[B.V]", detailDS)
	detail.SetFilter("[Missing]")
	db.Objects().Add(detail)
	r := flowReport(flowGroup("G", "[A.V]", nil, db), ds, detailDS)
	if err := engine.New(r).Run(engine.DefaultRunOptions()); err == nil {
		t.Error("no error for an invalid filter in a grouped detail band")
	}
}

// ── Group nested under a master band (ivs.3) ──────────────────────────────────

// flowMasterDetail returns masters p1, p2, p3 and their children; p3 has none.
func flowMasterDetail(t *testing.T) (master, child *data.BaseDataSource, rel *data.Relation) {
	t.Helper()
	master = flowDS(t, "P", "ID", []any{"p1"}, []any{"p2"}, []any{"p3"})
	child = flowDS(t, "C", "PID,Name,K", []any{"p1", "c1", "x"}, []any{"p2", "c2", "x"}, []any{"p2", "c3", "y"})
	rel = &data.Relation{Enabled: true, ParentDataSource: master, ChildDataSource: child,
		ParentColumns: []string{"ID"}, ChildColumns: []string{"PID"}}
	return
}

func TestFlow_GroupUnderMaster(t *testing.T) {
	master, child, rel := flowMasterDetail(t)
	db := flowDataBand("M", "[P.ID]", master)
	db.SetPrintIfDetailEmpty(true)
	db.Objects().Add(flowGroup("G", "[C.PID]", nil, flowDataBand("D", "[C.Name]", child)))
	r := flowReport(db, master, child)
	r.Dictionary().AddRelation(rel)
	wantFlow(t, r, "p1 G:p1 c1 p2 G:p2 c2 c3 p3")
}

func TestFlow_NestedGroupsUnderMaster(t *testing.T) {
	master, child, rel := flowMasterDetail(t)
	db := flowDataBand("M", "[P.ID]", master)
	db.SetPrintIfDetailEmpty(true)
	db.Objects().Add(flowGroup("G", "[C.PID]", flowGroup("N", "[C.K]", nil, flowDataBand("D", "[C.Name]", child)), nil))
	r := flowReport(db, master, child)
	r.Dictionary().AddRelation(rel)
	wantFlow(t, r, "p1 G:p1 N:x c1 p2 G:p2 N:x c2 N:y c3 p3")
}

// ── PrintIfDetailEmpty (ivs.4) ────────────────────────────────────────────────

func TestFlow_PrintIfDetailEmpty(t *testing.T) {
	const all, onlyC1 = "", `[C.Name] == "c1"`
	for _, c := range []struct {
		name           string
		print, grouped bool
		filter, want   string
	}{
		{"default", false, false, all, "p1 c1 p2 c2 c3"},
		{"print", true, false, all, "p1 c1 p2 c2 c3 p3"},
		{"grouped detail", false, true, all, "p1 G:p1 c1 p2 G:p2 c2 c3"},
		{"filtered detail", false, false, onlyC1, "p1 c1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			master, child, rel := flowMasterDetail(t)
			db := flowDataBand("M", "[P.ID]", master)
			db.SetPrintIfDetailEmpty(c.print)
			detail := flowDataBand("D", "[C.Name]", child)
			detail.SetFilter(c.filter)
			if c.grouped {
				db.Objects().Add(flowGroup("G", "[C.PID]", nil, detail))
			} else {
				db.Objects().Add(detail)
			}
			r := flowReport(db, master, child)
			r.Dictionary().AddRelation(rel)
			wantFlow(t, r, c.want)
		})
	}
}

// A detail band whose own details are all empty is empty as well.
func TestFlow_PrintIfDetailEmpty_ThreeLevels(t *testing.T) {
	master, child, rel := flowMasterDetail(t)
	sub := flowDS(t, "S", "CName,V", []any{"c3", "s3"})
	db := flowDataBand("M", "[P.ID]", master)
	detail := flowDataBand("D", "[C.Name]", child)
	detail.Objects().Add(flowDataBand("S", "[S.V]", sub))
	db.Objects().Add(detail)
	r := flowReport(db, master, child, sub)
	r.Dictionary().AddRelation(rel)
	r.Dictionary().AddRelation(&data.Relation{Enabled: true, ParentDataSource: child, ChildDataSource: sub,
		ParentColumns: []string{"Name"}, ChildColumns: []string{"CName"}})
	wantFlow(t, r, "p2 c3 s3")
}

// ── Row numbers (ivs.5) ───────────────────────────────────────────────────────

func TestFlow_AbsRowNumber(t *testing.T) {
	const text = "[Row#]/[AbsRow#]"
	rows := [][]any{{"a"}, {"a"}, {"b"}}

	ds := flowDS(t, "A", "G", rows...)
	r := flowReport(flowDataBand("D", text, ds), ds)
	r.DoublePass = true // the counters restart in the second pass
	wantFlow(t, r, "1/1 2/2 3/3")

	ds = flowDS(t, "A", "G", rows...)
	wantFlow(t, flowReport(flowGroup("G", "[A.G]", nil, flowDataBand("D", text, ds)), ds), "G:a 1/1 2/2 G:b 1/3")

	// AbsRow# counts the rows of its own band (C# curBand.AbsRowNo).
	master, child, rel := flowMasterDetail(t)
	db := flowDataBand("M", "[P.ID]:"+text, master)
	db.Objects().Add(flowDataBand("D", text, child))
	r = flowReport(db, master, child)
	r.Dictionary().AddRelation(rel)
	wantFlow(t, r, "p1:1/1 1/1 p2:2/2 1/2 2/3")

	// Down-then-across columns print all rows from one call.
	ds = flowDS(t, "A", "G", rows...)
	db = flowDataBand("D", text, ds)
	_ = db.Columns().SetCount(2)
	db.Columns().Layout = band.ColumnLayoutDownThenAcross
	wantFlow(t, flowReport(db, ds), "1/1 2/2 3/3")
}

// ── Page columns (ivs.6) ──────────────────────────────────────────────────────

func flowColumnPage(r *reportpkg.Report) *reportpkg.ReportPage {
	pg := r.Pages()[0]
	pg.Columns.Count = 2
	pg.Columns.Width = 95
	pg.Columns.Positions = []float32{0, 95}
	ch := band.NewColumnHeaderBand()
	ch.SetName("CH")
	ch.SetHeight(10)
	ch.Objects().Add(flowText("CHText", "CH"))
	pg.SetColumnHeader(ch)
	return pg
}

func TestFlow_ColumnHeaderOncePerColumn(t *testing.T) {
	ds := flowDS(t, "A", "V", []any{1}, []any{2}, []any{3}, []any{4}, []any{5})
	db := flowDataBand("D", "[A.V]", ds)
	db.SetHeight(450)
	r := flowReport(db, ds)
	flowColumnPage(r)
	wantFlow(t, r, "CH 1 2 CH 3 4|CH 5")
}

// A kept group that does not fit moves to the next column, or to the first
// column of the next page, as a whole.
func TestFlow_KeepTogetherInColumns(t *testing.T) {
	ds := flowDS(t, "A", "G,V", []any{"a", 1}, []any{"b", 2}, []any{"b", 3}, []any{"c", 4}, []any{"c", 5})
	db := flowDataBand("D", "[A.V]", ds)
	db.SetHeight(400)
	gh := flowGroup("G", "[A.G]", nil, db)
	gh.SetKeepTogether(true)
	r := flowReport(gh, ds)
	flowColumnPage(r)

	e := engine.New(r)
	if err := e.Run(engine.DefaultRunOptions()); err != nil {
		t.Fatal(err)
	}
	if got, want := flowPages(e), "CH G:a 1 CH G:b 2 3|CH G:c 4 5"; got != want {
		t.Fatalf("printed %q, want %q", got, want)
	}
	left := map[string]float32{}
	for i := 0; i < e.PreparedPages().Count(); i++ {
		for _, b := range e.PreparedPages().GetPage(i).Bands {
			for _, o := range b.Objects {
				left[o.Text] = o.Left
				if b.Left != o.Left {
					t.Errorf("%s: band at %v, object at %v", o.Text, b.Left, o.Left)
				}
			}
		}
	}
	if left["G:b"] != left["3"] || left["G:b"] == 0 || left["G:c"] != 0 || left["5"] != 0 {
		t.Errorf("kept bands are in the wrong column: %v", left)
	}
}

// ── Hierarchical band (ivs.8) ─────────────────────────────────────────────────

func TestFlow_Hierarchy(t *testing.T) {
	for _, c := range []struct {
		name string
		rows [][]any
		want string
	}{
		{"own parent", [][]any{{1, 1}, {2, 1}}, "1 2"},
		{"zero root", [][]any{{0, 0}, {1, 0}, {2, 1}}, "0 1 2"},
		{"null parent", [][]any{{1, nil}, {2, 1}, {3, nil}}, "1 2 3"},
		{"unknown parent", [][]any{{2, 7}, {3, 2}}, "2 3"},
		{"cycle", [][]any{{1, 2}, {2, 1}, {3, nil}}, "3"}, // C#: no root leads to 1 and 2
		{"cycle by repeated id", [][]any{{1, nil}, {2, 1}, {1, 2}}, "1 2 1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ds := flowDS(t, "A", "I,P", c.rows...)
			db := flowDataBand("D", "[A.I]", ds)
			db.SetIDColumn("A.I")
			db.SetParentIDColumn("A.P")
			wantFlow(t, flowReport(db, ds), c.want)
		})
	}
}

// ── Calc context after a matrix or built table (ivs.11) ───────────────────────

func TestFlow_TextAfterMatrixUsesBandRow(t *testing.T) {
	newMatrix := func(b *data.BaseDataSource) report.Base {
		mx := matrix.New()
		mx.SetName("Mx")
		mx.SetWidth(100)
		mx.SetHeight(40)
		mx.DataSource = b
		mx.Data.AddRow(matrix.NewHeaderDescriptor("[B.Name]"))
		mx.Data.AddColumn(matrix.NewHeaderDescriptor("[B.Name]"))
		mx.Data.AddCell(matrix.NewCellDescriptor("[B.Name]", matrix.AggregateFunctionCount))
		return mx
	}
	newTable := func(*data.BaseDataSource) report.Base {
		tbl := table.NewTableObject()
		tbl.SetName("Tbl")
		tbl.SetWidth(100)
		tbl.SetHeight(40)
		tbl.ManualBuildEvent = "Tbl_ManualBuild"
		tbl.SetFixedColumns(1)
		row := table.NewTableRow()
		for i := 0; i < 2; i++ {
			tbl.AddColumn(table.NewTableColumn())
			cell := table.NewTableCell()
			cell.SetText("[B.Name]")
			row.AddCell(cell)
		}
		tbl.AddRow(row)
		return tbl
	}
	for name, build := range map[string]func(*data.BaseDataSource) report.Base{
		"matrix":       newMatrix,
		"column table": newTable,
	} {
		t.Run(name, func(t *testing.T) {
			a := flowDS(t, "A", "Name", []any{"a1"}, []any{"a2"})
			b := flowDS(t, "B", "Name", []any{"b1"}, []any{"b2"})
			db := flowDataBand("D", "before", a)
			db.SetHeight(60)
			db.Objects().Add(build(b))
			db.Objects().Add(flowText("After", "after:[Name]"))
			out := flowOutput(t, flowReport(db, a, b))
			for _, want := range []string{"after:a1", "after:a2", "b2"} {
				if !strings.Contains(out, want) {
					t.Errorf("%q not printed in %q", want, out)
				}
			}
		})
	}
}

// â”€â”€ CanBreak (ivs.9) â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€

func flowTallBand(ds band.DataSource, canBreak bool) *band.DataBand {
	db := flowDataBand("D", "a", ds)
	db.SetHeight(1500)
	db.SetCanBreak(canBreak)
	for i, text := range []string{"b", "c"} {
		txt := flowText("D"+text, text)
		txt.SetTop(float32(600 * (i + 1)))
		db.Objects().Add(txt)
	}
	return db
}

func TestFlow_CanBreakSplitsTallBand(t *testing.T) {
	ds := flowDS(t, "A", "V", []any{1}, []any{2})
	// The second row fills the rest of page 2 before it breaks.
	wantFlow(t, flowReport(flowTallBand(ds, true), ds), "a b|c a|b c")
	// Not breakable: the first row is taller than a page, so it breaks at once;
	// the second one moves to a new page first.
	wantFlow(t, flowReport(flowTallBand(ds, false), ds), "a b|c|a b|c")
}

func TestFlow_BreakMovesBandWhenNothingFits(t *testing.T) {
	ds := flowDS(t, "A", "V", []any{1}, []any{2})
	db := flowDataBand("D", "[A.V]", ds)
	db.SetHeight(700)
	db.SetCanBreak(true)
	db.Objects().Get(0).(*object.TextObject).SetHeight(500)
	db.Objects().Get(0).(*object.TextObject).SetCanBreak(false)
	wantFlow(t, flowReport(db, ds), "1|2")
}

// The part of a broken band on the next column is printed in that column.
func TestFlow_BreakToNextColumn(t *testing.T) {
	ds := flowDS(t, "A", "V", []any{1})
	r := flowReport(flowTallBand(ds, true), ds)
	flowColumnPage(r)
	e := engine.New(r)
	if err := e.Run(engine.DefaultRunOptions()); err != nil {
		t.Fatal(err)
	}
	if got := flowPages(e); got != "CH a b CH c" {
		t.Fatalf("printed %q", got)
	}
	bands := e.PreparedPages().GetPage(0).Bands
	if last := bands[len(bands)-1]; last.Left <= 0 || last.Objects[0].Left != last.Left {
		t.Errorf("second part at %v (text %v), want both in column 2", last.Left, last.Objects[0].Left)
	}
}

// A band after a broken one follows it directly.
func TestFlow_BandAfterBrokenBand(t *testing.T) {
	ds := flowDS(t, "A", "V", []any{1})
	db := flowTallBand(ds, true)
	ftr := band.NewDataFooterBand()
	ftr.SetName("F")
	ftr.SetHeight(10)
	ftr.Objects().Add(flowText("FText", "F"))
	db.SetFooter(ftr)
	wantFlow(t, flowReport(db, ds), "a b|c F")
}

// ── Text breaking (ivs.10) ────────────────────────────────────────────────────

// flowFragments prints one breakable band holding text next to a second object
// "end" below it, and returns the fragments of the text, checking that each has
// room for all of its lines and that "end" follows the text.
func flowFragments(t *testing.T, text string, setup func(*object.TextObject)) []preview.PreparedObject {
	t.Helper()
	ds := flowDS(t, "A", "V", []any{1})
	db := flowDataBand("D", text, ds)
	db.SetCanBreak(true)
	db.SetCanGrow(true)
	txt := db.Objects().Get(0).(*object.TextObject)
	txt.SetWidth(200)
	txt.SetCanGrow(true)
	txt.SetWordWrap(true)
	if setup != nil {
		setup(txt)
	}
	end := flowText("End", "end")
	end.SetTop(10)
	db.Objects().Add(end)
	e := engine.New(flowReport(db, ds))
	if err := e.Run(engine.DefaultRunOptions()); err != nil {
		t.Fatal(err)
	}
	var frags []preview.PreparedObject
	ends := 0
	pp := e.PreparedPages()
	for i := 0; i < pp.Count(); i++ {
		for _, b := range pp.GetPage(i).Bands {
			for _, o := range b.Objects {
				if o.Name == "End" {
					ends++
					if last := frags[len(frags)-1]; i != pp.Count()-1 || o.Top < last.Top+last.Height-0.1 || o.Top+o.Height > b.Height+0.1 {
						t.Errorf("end printed at %v (band height %v), text ends at %v", o.Top, b.Height, last.Top+last.Height)
					}
					continue
				}
				if _, h := utils.MeasureText(strings.TrimRight(o.Text, "\n"), o.Font, o.Width); o.TextRenderType == 0 && h > o.Height+0.1 {
					t.Errorf("fragment is %v high, its text needs %v", o.Height, h)
				}
				frags = append(frags, o)
			}
		}
	}
	if ends != 1 {
		t.Errorf("end printed %d times, want 1", ends)
	}
	return frags
}

func flowJoin(frags []preview.PreparedObject) string {
	var sb strings.Builder
	for _, f := range frags {
		sb.WriteString(f.Text)
	}
	return sb.String()
}

func numberedLines(n int, format string) string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf(format, i+1)
	}
	return strings.Join(lines, "\n")
}

func TestFlow_TextBreaksBetweenLines(t *testing.T) {
	for name, text := range map[string]string{
		"lines":   numberedLines(100, "line %d"),
		"wrapped": strings.Repeat("some words that  wrap in the box ", 200),
		"mixed":   numberedLines(150, "paragraph %d is long enough to wrap\n"),
	} {
		t.Run(name, func(t *testing.T) {
			frags := flowFragments(t, text, nil)
			if len(frags) < 2 {
				t.Fatalf("got %d fragments, want at least 2", len(frags))
			}
			if got := flowJoin(frags); got != text {
				t.Errorf("fragments do not add up to the text:\n%q", got)
			}
		})
	}
}

func TestFlow_HtmlTextBreaksBetweenLines(t *testing.T) {
	text := "<b>" + numberedLines(100, "line %d") + "</b>"
	frags := flowFragments(t, text, func(txt *object.TextObject) {
		txt.SetTextRenderType(object.TextRenderTypeHtmlTags)
	})
	if len(frags) != 2 {
		t.Fatalf("got %d fragments, want 2", len(frags))
	}
	if !strings.HasSuffix(frags[0].Text, "\n</b>") || !strings.HasPrefix(frags[1].Text, "<b>line ") {
		t.Errorf("open tags not closed and reopened: %q | %q", frags[0].Text, frags[1].Text)
	}
	if got := strings.ReplaceAll(flowJoin(frags), "</b><b>", ""); got != text {
		t.Errorf("fragments do not add up to the text:\n%q", got)
	}
}
