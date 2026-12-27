package reportpkg

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadInherited_KeepsBaseDictionaryStylesAndScript(t *testing.T) {
	const base = "<Report><ScriptText>class ReportScript {\nprivate void FromBase(object s, EventArgs e) {\n}\n}</ScriptText>" +
		`<Styles><Style Name="Shared" Fill.Color="Red"/><Style Name="BaseStyle"/></Styles>` +
		`<Dictionary><JsonDataConnection Name="Conn" ConnectionString="d.json"><TableDataSource Name="Orders"/></JsonDataConnection>` +
		`<Relation Name="Rel" ParentDataSource="Orders" ChildDataSource="Orders"/>` +
		`<Parameter Name="Shared" AsString="base"/><Parameter Name="BaseParam" AsString="b"/>` +
		`<Total Name="BaseTotal" Expression="[x]"/></Dictionary><ReportPage Name="Page1"/></Report>`
	load := func(t *testing.T, child string) *Report {
		t.Helper()
		dir := writeFiles(t, map[string]string{"base.frx": base, "child.frx": child})
		r := NewReport()
		if err := r.Load(filepath.Join(dir, "child.frx")); err != nil {
			t.Fatal(err)
		}
		return r
	}

	r := load(t, `<inherited BaseReport="base.frx"><Styles><Style Name="Shared" Fill.Color="Blue"/></Styles>`+
		`<Dictionary><Parameter Name="Shared" AsString="child"/></Dictionary></inherited>`)
	d := r.Dictionary()
	if len(d.Parameters()) != 2 || r.GetParameterValue("Shared") != "child" || r.GetParameterValue("BaseParam") != "b" {
		t.Errorf("parameters = %v, Shared = %v", r.ParameterNames(), r.GetParameterValue("Shared"))
	}
	if len(d.Connections()) != 1 || len(d.DataSources()) != 1 || len(d.Relations()) != 1 {
		t.Errorf("connections %d, data sources %d, relations %d; want 1 each", len(d.Connections()), len(d.DataSources()), len(d.Relations()))
	}
	if len(d.Totals()) != 1 || d.Totals()[0].Expression != "[x]" || len(d.AggregateTotals()) != 1 {
		t.Errorf("totals %d, aggregate totals %d; want 1 each", len(d.Totals()), len(d.AggregateTotals()))
	}
	if r.Styles().Len() != 2 || r.FindStyle("Shared").FillColor.B != 255 {
		t.Errorf("styles = %d, Shared = %+v", r.Styles().Len(), r.FindStyle("Shared"))
	}
	if !strings.Contains(r.ScriptText, "FromBase") || r.CompiledScript == nil {
		t.Errorf("base script not inherited: %q", r.ScriptText)
	}

	r = load(t, `<inherited BaseReport="base.frx">`+"<ScriptText>class ReportScript {\nprivate void FromChild(object s, EventArgs e) {\n}\n}</ScriptText></inherited>")
	if !strings.Contains(r.ScriptText, "FromChild") || r.CompiledScript == nil {
		t.Errorf("child script not used: %q", r.ScriptText)
	}
}

func TestLoadInherited_CycleReturnsError(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"self.frx": `<inherited BaseReport="self.frx"/>`,
		"a.frx":    `<inherited BaseReport="b.frx"/>`,
		"b.frx":    `<inherited BaseReport="./a.frx"/>`,
	})
	for _, name := range []string{"self.frx", "a.frx"} {
		if err := NewReport().Load(filepath.Join(dir, name)); err == nil || !strings.Contains(err.Error(), "itself") {
			t.Errorf("%s: err = %v, want a cycle error", name, err)
		}
	}
}
