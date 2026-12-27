package reportpkg

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/object"
	"github.com/andrewloable/go-fastreport/report"
	"github.com/andrewloable/go-fastreport/serial"
)

// brokenObject fails to deserialize.
type brokenObject struct{ object.TextObject }

func (*brokenObject) Deserialize(report.Reader) error { return errors.New("boom") }

func TestLoadWarnings(t *testing.T) {
	_ = serial.DefaultRegistry.Register("BrokenTestObject", func() report.Base { return &brokenObject{*object.NewTextObject()} })
	const frx = `<Report><Dictionary><MsSqlDataConnection Name="c"/></Dictionary>` +
		`<ReportPage Name="P"><DataBand Name="D"><FooObject/><BrokenTestObject Name="b"/><TextObject Name="t"/></DataBand></ReportPage></Report>`
	check := func(t *testing.T, r *Report) {
		t.Helper()
		got := r.LoadWarnings()
		want := [][]string{{"MsSqlDataConnection", `"c"`}, {"FooObject"}, {"BrokenTestObject", `"b"`, "boom"}}
		if len(got) != len(want) {
			t.Fatalf("LoadWarnings = %q, want %d entries", got, len(want))
		}
		for i, parts := range want {
			for _, p := range parts {
				if !strings.Contains(got[i], p) {
					t.Errorf("warning %q does not mention %s", got[i], p)
				}
			}
		}
	}

	r := NewReport()
	if err := r.LoadFromString(frx); err != nil {
		t.Fatal(err)
	}
	check(t, r)

	if err := r.LoadFromString(`<Report><ReportPage Name="P"/></Report>`); err != nil {
		t.Fatal(err)
	}
	if len(r.LoadWarnings()) != 0 {
		t.Errorf("warnings of the previous load are kept: %q", r.LoadWarnings())
	}

	// Warnings of a base report are part of the child's.
	dir := writeFiles(t, map[string]string{"base.frx": frx, "child.frx": `<inherited BaseReport="base.frx"/>`})
	if err := r.Load(filepath.Join(dir, "child.frx")); err != nil {
		t.Fatal(err)
	}
	check(t, r)
}
