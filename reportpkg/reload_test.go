package reportpkg

import (
	"testing"

	"github.com/andrewloable/go-fastreport/preview"
)

func TestLoad_ReplacesPreviousReport(t *testing.T) {
	const (
		reportA = `<Report DoublePass="true">` + "<ScriptText>class A {\nprivate void M(object s, EventArgs e) {\n}\n}</ScriptText>" +
			`<Styles><Style Name="sa"/></Styles><Dictionary><JsonDataConnection Name="ca" ConnectionString="a.json">` +
			`<TableDataSource Name="da" TableName="x"/></JsonDataConnection><Parameter Name="pa"/><Total Name="ta"/></Dictionary>` +
			`<ReportPage Name="A1"/><ReportPage Name="A2"/></Report>`
		reportB = `<Report><Styles><Style Name="sb"/></Styles><Dictionary><Parameter Name="pb"/></Dictionary><ReportPage Name="B1"/></Report>`
	)
	r := NewReport()
	r.RegisterFunction("F", func([]any) (any, error) { return 1, nil })
	dict := r.Dictionary()
	early := dict.RegisterData([]map[string]any{{"x": 1}}, "Early")
	if err := r.LoadFromString(reportA); err != nil {
		t.Fatal(err)
	}
	if r.CompiledScript == nil {
		t.Fatal("script of the first report not compiled")
	}
	late := dict.RegisterData([]map[string]any{{"x": 1}}, "Late")
	r.SetPreparedPages(preview.New())
	if err := r.LoadFromString(reportB); err != nil {
		t.Fatal(err)
	}

	if r.PageCount() != 1 || r.Page(0).Name() != "B1" {
		t.Errorf("PageCount = %d, want only B1", r.PageCount())
	}
	if r.Styles().Len() != 1 || r.FindStyle("sb") == nil {
		t.Errorf("Styles = %d, want only sb", r.Styles().Len())
	}
	if p := r.Dictionary().Parameters(); len(p) != 1 || p[0].Name != "pb" {
		t.Errorf("Parameters = %v, want only pb", r.ParameterNames())
	}
	if r.Dictionary() != dict {
		t.Error("a Dictionary obtained before Load must stay valid")
	}
	if len(dict.Totals()) != 0 || len(dict.AggregateTotals()) != 0 || len(dict.Connections()) != 0 {
		t.Error("totals or connections of the first report are still there")
	}
	if r.ScriptText != "" || r.CompiledScript != nil || r.DoublePass || r.preparedPages != nil {
		t.Error("script, flags or prepared pages of the first report are still there")
	}
	// Data and functions registered by the application survive, as in C#.
	if ds := dict.DataSources(); len(ds) != 2 || ds[0] != early || ds[1] != late {
		t.Errorf("DataSources = %v, want Early and Late", r.DataSourceNames())
	}
	if len(r.CustomFunctions()) != 1 {
		t.Error("registered function was lost")
	}
}
