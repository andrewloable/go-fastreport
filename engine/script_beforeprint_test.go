package engine_test

import (
	"strconv"
	"testing"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/reportpkg"
	"github.com/andrewloable/go-fastreport/script"
)

// scriptReport is a report with rows data rows of 400px (two per page) on which
// add puts one more band. That band, or the data band when add is nil, has the
// BeforePrint handler H, which counts its calls in x; the band prints "x=[x]".
func scriptReport(t *testing.T, rows int, add func(pg *reportpkg.ReportPage) *band.BandBase) *reportpkg.Report {
	t.Helper()
	var values [][]any
	for i := 1; i <= rows; i++ {
		values = append(values, []any{i})
	}
	ds := flowDS(t, "A", "V", values...)
	db := flowDataBand("D", "", ds)
	db.SetHeight(400)
	r := flowReport(db, ds)
	b := &db.BandBase
	if add != nil {
		b = add(r.Pages()[0])
	}
	b.SetName("B")
	b.SetHeight(10)
	if add == nil {
		b.SetHeight(400)
	}
	b.BeforePrintEventName = "H"
	b.Objects().Add(flowText("Text", "x=[x]"))
	calls := 0
	r.CompiledScript = &script.Script{
		ClassState: map[string]any{"x": ""},
		Methods: map[string]script.CompiledMethod{"H": func(ctx *script.Context) {
			calls++
			ctx.ClassState["x"] = "n" + strconv.Itoa(calls)
		}},
	}
	return r
}

func TestScriptBeforePrint_ReportTitle(t *testing.T) {
	title := band.NewReportTitleBand()
	title.SetHeight(10)
	title.BeforePrintEventName = "Title_BeforePrint"
	title.Objects().Add(flowText("Text", "[x]"))
	r := flowReport(flowDataBand("D", "", nil))
	r.Pages()[0].SetReportTitle(title)
	r.ScriptText = "private int x;\nprivate void Title_BeforePrint(object sender, EventArgs e)\n{\n  x = 5;\n}\n"
	r.CompileScripts()
	wantFlow(t, r, "5")
}

func TestScriptBeforePrint_PageHeaderPerPage(t *testing.T) {
	r := scriptReport(t, 4, func(pg *reportpkg.ReportPage) *band.BandBase {
		b := band.NewPageHeaderBand()
		pg.SetPageHeader(b)
		return &b.BandBase
	})
	wantFlow(t, r, "x=n1|x=n2")
	r.DoublePass = true // C# calls the handler in both passes
	r.CompiledScript.ClassState["x"] = ""
	wantFlow(t, r, "x=n5|x=n6")
}

func TestScriptBeforePrint_PageFooter(t *testing.T) {
	wantFlow(t, scriptReport(t, 4, func(pg *reportpkg.ReportPage) *band.BandBase {
		b := band.NewPageFooterBand()
		pg.SetPageFooter(b)
		return &b.BandBase
	}), "x=n1|x=n2")
}

func TestScriptBeforePrint_ReportSummary(t *testing.T) {
	wantFlow(t, scriptReport(t, 1, func(pg *reportpkg.ReportPage) *band.BandBase {
		b := band.NewReportSummaryBand()
		pg.SetReportSummary(b)
		return &b.BandBase
	}), "x=n1")
}

func TestScriptBeforePrint_ColumnHeader(t *testing.T) {
	wantFlow(t, scriptReport(t, 4, func(pg *reportpkg.ReportPage) *band.BandBase {
		b := band.NewColumnHeaderBand()
		pg.SetColumnHeader(b)
		return &b.BandBase
	}), "x=n1|x=n2")
}

func TestScriptBeforePrint_Overlay(t *testing.T) {
	wantFlow(t, scriptReport(t, 4, func(pg *reportpkg.ReportPage) *band.BandBase {
		b := band.NewOverlayBand()
		pg.SetOverlay(b)
		return &b.BandBase
	}), "x=n1|x=n2")
}

func TestScriptBeforePrint_DataBandOnce(t *testing.T) {
	wantFlow(t, scriptReport(t, 2, nil), "x=n1 x=n2")
}

// C# BandBase.SaveState calls the handler before the engine looks at Visible, so
// the handler of a hidden band runs, and VisibleExpression sees its results.
func TestScriptBeforePrint_HiddenBand(t *testing.T) {
	for _, dataBand := range []bool{true, false} {
		var b *band.BandBase
		r := scriptReport(t, 1, func(pg *reportpkg.ReportPage) *band.BandBase {
			if dataBand {
				b = &pg.Bands()[0].(*band.DataBand).BandBase
				b.Objects().RemoveAt(0)
			} else {
				title := band.NewReportTitleBand()
				pg.SetReportTitle(title)
				b = &title.BandBase
			}
			return b
		})
		b.SetVisibleExpression(`[x] == "n1"`)
		wantFlow(t, r, "x=n1")
		wantFlow(t, r, "")
	}
}
