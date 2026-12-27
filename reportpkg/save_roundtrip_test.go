package reportpkg

import "testing"

func TestSave_KeepsFalseFlagsAndScript(t *testing.T) {
	const script = "class A {\n  bool f(int a) { return a < 1 && a > 0; } // \"q\"\n}\n"
	src := NewReport()
	if err := src.LoadFromString(`<Report ConvertNulls="false"><ScriptText><![CDATA[` + script + `]]></ScriptText>` +
		`<Dictionary><Total Name="T" ResetAfterPrint="false" ResetOnReprint="false"/><Total Name="U"/><Total Name="V" ResetOnReprint="true"/></Dictionary>` +
		`<ReportPage Name="P"/></Report>`); err != nil {
		t.Fatal(err)
	}
	first, err := src.SaveToString()
	if err != nil {
		t.Fatal(err)
	}
	got := NewReport()
	if err := got.LoadFromString(first); err != nil {
		t.Fatal(err)
	}
	if got.ConvertNulls {
		t.Error("ConvertNulls=false was lost")
	}
	if got.ScriptText != script {
		t.Errorf("ScriptText = %q, want %q", got.ScriptText, script)
	}
	totals := got.Dictionary().Totals()
	if totals[0].ResetAfterPrint || totals[0].ResetOnReprint {
		t.Errorf("false flags were lost: %+v", totals[0])
	}
	if !totals[1].ResetAfterPrint || totals[1].ResetOnReprint {
		t.Errorf("default flags changed: %+v", totals[1])
	}
	if !totals[2].ResetOnReprint {
		t.Errorf("ResetOnReprint=true was lost: %+v", totals[2])
	}
	second, err := got.SaveToString()
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Errorf("second round-trip differs:\n%s\n%s", first, second)
	}
}
