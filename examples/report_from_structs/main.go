// Example: report_from_structs builds a grouped report directly from a Go
// slice — no .frx file — and writes report.html and report.pdf.
//
//	go run ./examples/report_from_structs/
package main

import (
	"fmt"
	"os"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/data"
	_ "github.com/andrewloable/go-fastreport/engine" // registers the engine used by Report.Prepare
	"github.com/andrewloable/go-fastreport/export/html"
	"github.com/andrewloable/go-fastreport/export/pdf"
	"github.com/andrewloable/go-fastreport/format"
	"github.com/andrewloable/go-fastreport/object"
	"github.com/andrewloable/go-fastreport/reportpkg"
	"github.com/andrewloable/go-fastreport/style"
	"github.com/andrewloable/go-fastreport/units"
)

// Order is the business object bound to the report. Exported struct fields
// become columns: [Orders.Region], [Orders.Customer], [Orders.Amount].
type Order struct {
	Region   string
	Customer string
	Amount   float64
}

var orders = []Order{
	{"East", "Alice", 99.90},
	{"East", "Bob", 50.00},
	{"West", "Carol", 12.34},
	{"West", "Dan", 7.00},
}

// mm converts millimetres to the pixel units all object coordinates use.
func mm(v float32) float32 { return v * units.Millimeters }

// text is a small helper — object coordinates are relative to the band.
func text(name, expr string, left, top, width, height float32) *object.TextObject {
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

func buildReport() (*reportpkg.Report, error) {
	r := reportpkg.NewReport()
	r.Info.Name = "Order Report"

	// ── Dictionary: parameters, data, aggregates ──────────────────────────
	dict := r.Dictionary()
	dict.AddParameter(&data.Parameter{Name: "Title", Value: "Orders by Region"})

	ds := dict.RegisterData(orders, "Orders")
	if err := ds.Init(); err != nil { // Init is required — the engine does not call it
		return nil, fmt.Errorf("data source: %w", err)
	}

	// Aggregates must be AggregateTotal (AddTotal alone is only a name/value
	// pair — the engine accumulates AggregateTotals).
	dict.AddAggregateTotal(&data.AggregateTotal{
		Name:            "RegionTotal",
		Expression:      "[Orders.Amount]",
		TotalType:       data.TotalTypeSum,
		Evaluator:       "Data1",        // the DataBand that drives it
		PrintOn:         "GroupFooter1", // the band it prints on
		ResetAfterPrint: true,           // per-group subtotal
	})
	dict.AddAggregateTotal(&data.AggregateTotal{
		Name:       "GrandTotal",
		Expression: "[Orders.Amount]",
		TotalType:  data.TotalTypeSum,
		Evaluator:  "Data1",
		PrintOn:    "ReportSummary1",
	})

	// ── Page ──────────────────────────────────────────────────────────────
	pg := reportpkg.NewReportPage()
	pg.SetName("Page1")
	r.AddPage(pg)

	// Report title.
	title := band.NewReportTitleBand()
	title.SetName("ReportTitle1")
	title.SetHeight(mm(15))
	title.SetVisible(true)
	heading := text("Title", "[Title]", 0, 0, mm(190), mm(10))
	f := style.DefaultFont()
	f.Size = 16
	f.Style |= style.FontStyleBold
	heading.SetFont(f)
	title.Objects().Add(heading)
	pg.SetReportTitle(title)

	// Data band — one row per Order.
	db := band.NewDataBand()
	db.SetName("Data1")
	db.SetHeight(mm(6))
	db.SetVisible(true)
	db.SetDataSource(ds)
	db.Objects().Add(text("cust", "[Orders.Customer]", mm(5), 0, mm(60), mm(5)))

	amount := text("amt", "[Orders.Amount]", mm(70), 0, mm(30), mm(5))
	amount.SetHorzAlign(object.HorzAlignRight)
	amount.SetFormat(&format.CurrencyFormat{ // SetFormat, not SetFormats
		DecimalDigits:    2,
		DecimalSeparator: ".",
		GroupSeparator:   ",",
		CurrencySymbol:   "$",
	})
	db.Objects().Add(amount)

	// Group footer — prints the per-region subtotal.
	gf := band.NewGroupFooterBand()
	gf.SetName("GroupFooter1")
	gf.SetHeight(mm(7))
	gf.SetVisible(true)
	gf.Objects().Add(text("gtot", "Subtotal: [RegionTotal]", mm(5), 0, mm(95), mm(5)))

	// Group header owns the data band and the group footer. Add ONLY the
	// group header to the page — adding the data band separately renders it
	// twice.
	gh := band.NewGroupHeaderBand()
	gh.SetName("GroupHeader1")
	gh.SetHeight(mm(7))
	gh.SetVisible(true)
	gh.SetCondition("[Orders.Region]")
	gh.Objects().Add(text("grp", "Region: [Orders.Region]", 0, 0, mm(100), mm(5)))
	gh.AddChild(db)
	gh.AddChild(gf)
	pg.AddBand(gh)

	// Report summary — grand total.
	summary := band.NewReportSummaryBand()
	summary.SetName("ReportSummary1")
	summary.SetHeight(mm(8))
	summary.SetVisible(true)
	summary.Objects().Add(text("tot", "Total: [GrandTotal]", mm(5), 0, mm(95), mm(5)))
	pg.SetReportSummary(summary)

	// Page footer — system variables.
	footer := band.NewPageFooterBand()
	footer.SetName("PageFooter1")
	footer.SetHeight(mm(8))
	footer.SetVisible(true)
	footer.Objects().Add(text("pn", "Page [Page] of [TotalPages]", 0, 0, mm(190), mm(5)))
	pg.SetPageFooter(footer)

	return r, nil
}

func writeFile(path string, fn func(*os.File) error) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := fn(f); err != nil {
		f.Close() //nolint:errcheck
		return err
	}
	return f.Close()
}

func main() {
	r, err := buildReport()
	if err != nil {
		fmt.Fprintln(os.Stderr, "build:", err)
		os.Exit(1)
	}

	// DoublePass resolves [TotalPages] by running the report twice.
	r.DoublePass = true
	if err := r.Prepare(); err != nil {
		fmt.Fprintln(os.Stderr, "prepare:", err)
		os.Exit(1)
	}
	pp := r.PreparedPages()
	fmt.Fprintf(os.Stderr, "rendered %d page(s)\n", pp.Count())

	if err := writeFile("report.html", func(f *os.File) error {
		exp := html.NewExporter()
		exp.Title = r.Info.Name
		exp.EmbedCSS = true
		return exp.Export(pp, f)
	}); err != nil {
		fmt.Fprintln(os.Stderr, "html:", err)
		os.Exit(1)
	}

	if err := writeFile("report.pdf", func(f *os.File) error {
		exp := pdf.NewExporter()
		exp.Title = r.Info.Name
		return exp.Export(pp, f)
	}); err != nil {
		fmt.Fprintln(os.Stderr, "pdf:", err)
		os.Exit(1)
	}

	fmt.Fprintln(os.Stderr, "wrote report.html and report.pdf")
}
