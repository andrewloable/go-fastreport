package reportpkg_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/data"
	_ "github.com/andrewloable/go-fastreport/engine"
	htmlexp "github.com/andrewloable/go-fastreport/export/html"
	"github.com/andrewloable/go-fastreport/object"
	"github.com/andrewloable/go-fastreport/reportpkg"
)

type groupOrder struct {
	Region   string
	Customer string
	Amount   float64
}

func groupText(name, expr string, left, top, width, height float32) *object.TextObject {
	t := object.NewTextObject()
	t.SetName(name)
	t.SetText(expr)
	t.SetLeft(left)
	t.SetTop(top)
	t.SetWidth(width)
	t.SetHeight(height)
	t.SetVisible(true)
	return t
}

// A grouped report driven by a Go slice must render every group, not just the
// first. The engine seeks to each group's first row via SetCurrentRowNo, so a
// BusinessObjectDataSource lacking that method silently drops groups 2..n.
func TestGroupedReport_OverBusinessObjectDataSource(t *testing.T) {
	r := reportpkg.NewReport()
	dict := r.Dictionary()
	ds := dict.RegisterData([]groupOrder{
		{"East", "Alice", 100},
		{"East", "Bob", 50},
		{"West", "Carol", 12},
		{"South", "Dan", 7},
	}, "Orders")
	if err := ds.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	dict.AddAggregateTotal(&data.AggregateTotal{
		Name:            "RegionTotal",
		Expression:      "[Orders.Amount]",
		TotalType:       data.TotalTypeSum,
		Evaluator:       "Data1",
		PrintOn:         "GroupFooter1",
		ResetAfterPrint: true,
	})

	pg := reportpkg.NewReportPage()
	pg.SetName("Page1")
	r.AddPage(pg)

	db := band.NewDataBand()
	db.SetName("Data1")
	db.SetHeight(20)
	db.SetVisible(true)
	db.SetDataSource(ds)
	db.Objects().Add(groupText("cust", "[Orders.Customer]", 0, 0, 200, 15))

	gf := band.NewGroupFooterBand()
	gf.SetName("GroupFooter1")
	gf.SetHeight(20)
	gf.SetVisible(true)
	gf.Objects().Add(groupText("sub", "Subtotal:[RegionTotal]", 0, 0, 200, 15))

	gh := band.NewGroupHeaderBand()
	gh.SetName("GroupHeader1")
	gh.SetHeight(20)
	gh.SetVisible(true)
	gh.SetCondition("[Orders.Region]")
	gh.AddChild(db)
	gh.AddChild(gf)
	pg.AddBand(gh)

	if err := r.Prepare(); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	var buf bytes.Buffer
	if err := htmlexp.NewExporter().Export(r.PreparedPages(), &buf); err != nil {
		t.Fatalf("Export: %v", err)
	}
	out := buf.String()

	for _, want := range []string{"Alice", "Bob", "Carol", "Dan", "Subtotal:150", "Subtotal:12", "Subtotal:7"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}
}
