package reportpkg

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadFromString_MalformedXML(t *testing.T) {
	const valid = `<Report><Styles><Style Name="s"/></Styles><ScriptText>class A {}</ScriptText>` +
		`<ReportPage Name="P1"><Unknown><X/></Unknown></ReportPage><ReportPage Name="P2"><DataBand Name="D"/></ReportPage></Report>`
	if err := NewReport().LoadFromString(valid); err != nil {
		t.Fatalf("valid report: %v", err)
	}
	// Every truncation must be reported, wherever the cut is.
	for i := 2; i < len(valid); i++ {
		if err := NewReport().LoadFromString(valid[:i]); err == nil {
			t.Fatalf("truncated after %q: want error, got nil", valid[:i])
		}
	}
	mismatched := strings.Replace(valid, `</Unknown>`, `</Other>`, 1)
	if err := NewReport().LoadFromString(mismatched); err == nil {
		t.Fatal("mismatched tags: want error, got nil")
	}
}

func TestLoad_AllTestReports(t *testing.T) {
	files, _ := filepath.Glob("../test-reports/*.frx")
	if len(files) == 0 {
		t.Skip("test-reports not available")
	}
	for _, f := range files {
		if err := NewReport().Load(f); err != nil {
			t.Errorf("%s: %v", filepath.Base(f), err)
		}
	}
}
