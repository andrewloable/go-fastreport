package engine_test

// Groups and relations: header and footer of a group, disabled relations,
// subreports inside groups, data source positions and hidden bands.

import (
	"testing"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/object"
	"github.com/andrewloable/go-fastreport/reportpkg"
)

func dataHeader(name string) *band.DataHeaderBand {
	h := band.NewDataHeaderBand()
	setupBand(&h.BandBase, name, name)
	return h
}

func dataFooter(name string) *band.DataFooterBand {
	f := band.NewDataFooterBand()
	setupBand(&f.BandBase, name, name)
	return f
}

// The header and footer of a group band enclose all its groups; those of the data
// band enclose the rows of one group.
func TestGroup_HeaderAndFooter(t *testing.T) {
	ds := flowDS(t, "A", "G,V", []any{"a", 1}, []any{"a", 2}, []any{"b", 3})
	db := flowDataBand("D", "[A.V]", ds)
	db.SetHeader(dataHeader("dh"))
	db.SetFooter(dataFooter("df"))
	gh := flowGroup("G", "[A.G]", nil, db)
	r := flowReport(gh, ds)
	wantFlow(t, r, "G:a dh 1 2 df G:b dh 3 df")
	gh.SetHeader(dataHeader("GH"))
	gh.SetFooter(dataFooter("GF"))
	wantFlow(t, r, "GH G:a dh 1 2 df G:b dh 3 df GF")

	inner := flowGroup("N", "[A.V]", nil, flowDataBand("D", ".", ds))
	inner.SetHeader(dataHeader("NH"))
	inner.SetFooter(dataFooter("NF"))
	wantFlow(t, flowReport(flowGroup("G", "[A.G]", inner, nil), ds),
		"G:a NH N:1 . N:2 . NF G:b NH N:3 . NF")
}

// KeepWithData of the outer group also keeps the first row of the inner one.
func TestGroup_OuterKeepWithData(t *testing.T) {
	ds := flowDS(t, "A", "G,V", []any{"a", 1}, []any{"b", 2})
	db := flowDataBand("D", "[A.V]", ds)
	db.SetHeight(30)
	outer := flowGroup("G", "[A.G]", flowGroup("N", "[A.V]", nil, db), nil)
	outer.SetKeepWithData(true)
	r := flowReport(outer, ds)
	smallPage(r).PaperHeight = 90 / 3.78
	wantLayout(t, r, "G:a@0 N:1@10 1@20|G:b@0 N:2@10 2@20")
}

func TestRelation_Disabled(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		master, child, rel := flowMasterDetail(t)
		rel.Enabled = enabled
		db := flowDataBand("M", "[P.ID]", master)
		db.Objects().Add(flowDataBand("D", "[C.Name]", child))
		r := flowReport(db, master, child)
		r.Dictionary().AddRelation(rel)
		want := "p1 c1 p2 c2 c3"
		if !enabled {
			want = "p1 c1 c2 c3 p2 c1 c2 c3 p3 c1 c2 c3"
		}
		wantFlow(t, r, want)
	}
}

// Reading a column of the parent must not move the parent band to another row.
func TestRelation_ParentColumnKeepsMasterRow(t *testing.T) {
	master, child, rel := flowMasterDetail(t)
	rel.Enabled = false
	db := flowDataBand("M", "[P.ID]", master)
	db.Objects().Add(flowDataBand("D", "[C.Name]:[C.P.ID]", child))
	r := flowReport(db, master, child)
	r.Dictionary().AddRelation(rel)
	const details = " c1:p1 c2:p2 c3:p2"
	wantFlow(t, r, "p1"+details+" p2"+details+" p3"+details)
}

func TestSubreport_InGroupedBand(t *testing.T) {
	for _, onParent := range []bool{false, true} {
		master, child, rel := flowMasterDetail(t)
		db := flowDataBand("M", "[P.ID]", master)
		so := object.NewSubreportObject()
		so.SetName("SR")
		so.SetReportPageName("Sub")
		so.SetPrintOnParent(onParent)
		db.Objects().Add(so)
		r := flowReport(flowGroup("G", "[P.ID]", nil, db), master, child)
		r.Dictionary().AddRelation(rel)
		sub := reportpkg.NewReportPage()
		sub.SetName("Sub")
		sub.AddBand(flowDataBand("D", "[C.Name]", child))
		r.AddPage(sub)
		wantFlow(t, r, "G:p1 p1 c1 G:p2 p2 c2 c3 G:p3 p3")
	}
}

// C# prints the child, header, footer and details of a hidden band.
func TestHiddenBand_ChildAndDetails(t *testing.T) {
	for _, hide := range []func(b *band.BandBase){
		func(b *band.BandBase) { b.SetVisible(false) },
		func(b *band.BandBase) { b.SetVisibleExpression("1 == 2") },
	} {
		master, child, rel := flowMasterDetail(t)
		db := flowDataBand("M", "[P.ID]", master)
		hide(&db.BandBase)
		db.SetHeader(dataHeader("dh"))
		db.SetChild(childBand("mc"))
		db.Objects().Add(flowDataBand("D", "[C.Name]", child))
		r := flowReport(db, master, child)
		r.Dictionary().AddRelation(rel)
		title := band.NewReportTitleBand()
		setupBand(&title.BandBase, "T", "T")
		hide(&title.BandBase)
		title.SetChild(childBand("tc"))
		r.Pages()[0].SetReportTitle(title)
		wantFlow(t, r, "tc dh mc c1 mc c2 c3")
	}
}
