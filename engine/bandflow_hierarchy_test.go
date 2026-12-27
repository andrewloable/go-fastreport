package engine_test

// Behaviour tests for hierarchical data bands (C# ReportEngine.ShowHierarchy).

import (
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/data"
	"github.com/andrewloable/go-fastreport/engine"
	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/reportpkg"
)

// hierarchyBand prints rows (I: id, P: parent) as a tree.
func hierarchyBand(text string, ds *data.BaseDataSource) *band.DataBand {
	db := flowDataBand("D", text, ds)
	db.SetIDColumn("A.I")
	db.SetParentIDColumn("A.P")
	return db
}

func hierarchyFooter(text string) *band.DataFooterBand {
	f := band.NewDataFooterBand()
	setupBand(&f.BandBase, "F", text)
	return f
}

func addHierarchySummary(r *reportpkg.Report, text string) {
	s := band.NewReportSummaryBand()
	setupBand(&s.BandBase, "Summary", text)
	r.Pages()[0].SetReportSummary(s)
}

// 1 (2 (4), 3), 5
func hierarchyRows(t *testing.T) *data.BaseDataSource {
	return flowDS(t, "A", "I,P", []any{1, nil}, []any{2, 1}, []any{3, 1}, []any{4, 2}, []any{5, nil})
}

func TestHierarchy_LevelAndRowVariables(t *testing.T) {
	ds := hierarchyRows(t)
	db := hierarchyBand("[A.I]:[HierarchyLevel]:[HierarchyRow#]:[Row#]:[AbsRow#]", ds)
	wantFlow(t, flowReport(db, ds), "1:1:1:1:1 2:2:1.1:1:2 4:3:1.1.1:1:3 3:2:1.2:2:4 5:1:2:2:5")
}

func TestHierarchy_HeaderFooterPerLevel(t *testing.T) {
	ds := hierarchyRows(t)
	db := hierarchyBand("[A.I]", ds)
	h := band.NewDataHeaderBand()
	setupBand(&h.BandBase, "H", "<[HierarchyLevel]")
	db.SetHeader(h)
	db.SetFooter(hierarchyFooter("[HierarchyLevel]>"))
	wantFlow(t, flowReport(db, ds), "<1 1 <2 2 <3 4 3> 3 2> 5 1>")
}

func TestHierarchy_SubBands(t *testing.T) {
	ds := hierarchyRows(t)
	details := flowDS(t, "B", "I,V", []any{1, "a"}, []any{4, "b"}, []any{4, "c"}, []any{5, "d"})
	db := hierarchyBand("[A.I]", ds)
	db.SetIndent(10)
	db.AddChild(flowDataBand("Sub", "[B.V]", details))
	r := flowReport(db, ds, details)
	r.Dictionary().AddRelation(&data.Relation{
		Name: "R", Enabled: true, ParentDataSource: ds, ChildDataSource: details,
		ParentSourceName: "A", ChildSourceName: "B",
		ParentColumns: []string{"I"}, ChildColumns: []string{"I"},
	})
	wantFlow(t, r, "1 a 2 4 b c 3 5 d")
}

func TestHierarchy_MaxRows(t *testing.T) {
	ds := hierarchyRows(t)
	db := hierarchyBand("[A.I]", ds)
	db.SetMaxRows(3)
	wantFlow(t, flowReport(db, ds), "1 2 3")
}

// Rows without their parent follow each other per missing parent, as in C#.
func TestHierarchy_OrphanOrder(t *testing.T) {
	ds := flowDS(t, "A", "I,P", []any{2, 7}, []any{3, nil}, []any{4, 7})
	wantFlow(t, flowReport(hierarchyBand("[A.I]", ds), ds), "2 4 3")
}

func TestHierarchy_InGroup(t *testing.T) {
	ds := flowDS(t, "A", "I,P,G", []any{1, nil, "x"}, []any{3, nil, "x"}, []any{2, 1, "x"}, []any{4, nil, "y"}, []any{5, 4, "y"})
	gh := flowGroup("G", "[A.G]", nil, hierarchyBand("[A.I]:[HierarchyRow#]", ds))
	gf := band.NewGroupFooterBand()
	gf.SetName("GF")
	gf.SetHeight(10)
	gf.Objects().Add(flowText("GFText", "/[A.G]"))
	gh.SetGroupFooter(gf)
	wantFlow(t, flowReport(gh, ds), "G:x 1:1 2:1.1 3:2 /x G:y 4:1 5:1.1 /y")
}

func TestHierarchy_StateAfterwards(t *testing.T) {
	ds := hierarchyRows(t)
	db := hierarchyBand("[A.I]", ds)
	r := flowReport(db, ds)
	addHierarchySummary(r, "[HierarchyLevel][HierarchyRow#] [A.I]")
	wantFlow(t, r, "1 2 4 3 5 1 5")
}

// Totals printed inside the hierarchy count each level apart (C# Total.IsInsideHierarchy).
func TestHierarchy_Totals(t *testing.T) {
	ds := hierarchyRows(t)
	db := hierarchyBand("[A.I]", ds)
	db.SetFooter(hierarchyFooter("=[Level]"))
	r := flowReport(db, ds)
	addHierarchySummary(r, "all=[All]")
	for name, printOn := range map[string]string{"Level": "F", "All": "Summary"} {
		at := data.NewAggregateTotal(name)
		at.Expression = "[A.I]"
		at.Evaluator = "D"
		at.PrintOn = printOn
		at.ResetAfterPrint = true
		r.Dictionary().AddAggregateTotal(at)
	}
	r.DoublePass = true
	wantFlow(t, r, "1 2 4 =4 3 =5 5 =6 all=15")
}

func outlineTree(items []*preview.OutlineItem) string {
	var out []string
	for _, it := range items {
		s := it.Text
		if len(it.Children) > 0 {
			s += "(" + outlineTree(it.Children) + ")"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func wantOutline(t *testing.T, e *engine.ReportEngine, want string) {
	t.Helper()
	if err := e.Run(engine.DefaultRunOptions()); err != nil {
		t.Fatal(err)
	}
	if got := outlineTree(e.PreparedPages().Outline.Root.Children); got != want {
		t.Errorf("outline %q, want %q", got, want)
	}
}

// The outline has the shape of the bands (C# AddBandOutline, OutlineUp).
func TestOutline_Nesting(t *testing.T) {
	t.Run("hierarchy", func(t *testing.T) {
		ds := hierarchyRows(t)
		db := hierarchyBand("[A.I]", ds)
		db.SetOutlineExpression("[A.I]")
		wantOutline(t, engine.New(flowReport(db, ds)), "1(2(4) 3) 5")
	})
	rows := func(t *testing.T) *data.BaseDataSource {
		return flowDS(t, "A", "I,G", []any{1, "x"}, []any{2, "x"}, []any{3, "y"})
	}
	t.Run("group and page", func(t *testing.T) {
		ds := rows(t)
		db := flowDataBand("D", "[A.I]", ds)
		db.SetOutlineExpression("[A.I]")
		gh := flowGroup("G", "[A.G]", nil, db)
		gh.SetOutlineExpression("[A.G]")
		r := flowReport(gh, ds)
		r.Pages()[0].OutlineExpression = "P"
		wantOutline(t, engine.New(r), "P(x(1 2) y(3))")
	})
	t.Run("hidden row", func(t *testing.T) {
		ds := rows(t)
		db := flowDataBand("D", "[A.I]", ds)
		db.SetOutlineExpression("[A.I]")
		db.SetVisibleExpression("[A.I] != 1")
		gh := flowGroup("G", "[A.G]", nil, db)
		gh.SetOutlineExpression("[A.G]")
		wantOutline(t, engine.New(flowReport(gh, ds)), "x(2) y(3)")
	})
	for name, layout := range map[string]band.ColumnLayout{
		"across": band.ColumnLayoutAcrossThenDown, "down": band.ColumnLayoutDownThenAcross,
	} {
		t.Run(name, func(t *testing.T) {
			ds := rows(t)
			db := flowDataBand("D", "[A.I]", ds)
			db.SetOutlineExpression("[A.I]")
			_ = db.Columns().SetCount(2)
			db.Columns().Layout = layout
			r := flowReport(db, ds)
			r.Pages()[0].OutlineExpression = "P"
			wantOutline(t, engine.New(r), "P(1 2 3)")
		})
	}
}

// The outline entry points to the page the band is printed on.
func TestOutline_PageAfterBreak(t *testing.T) {
	ds := flowDS(t, "A", "I", []any{1}, []any{2})
	db := flowDataBand("D", "[A.I]", ds)
	db.SetHeight(600)
	db.SetOutlineExpression("[A.I]")
	e := engine.New(flowReport(db, ds))
	wantOutline(t, e, "1 2")
	if it := e.PreparedPages().Outline.Root.Children[1]; it.PageIdx != 1 || it.OffsetY != 0 {
		t.Errorf("entry on page %d at %v, want page 1 at 0", it.PageIdx, it.OffsetY)
	}
}
