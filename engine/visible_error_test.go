package engine_test

import (
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/engine"
	"github.com/andrewloable/go-fastreport/reportpkg"
)

// C# raises the error of a VisibleExpression that cannot be evaluated. Showing
// the object instead could reveal what the expression is meant to hide.
func TestVisibleExpression_ErrorFailsRun(t *testing.T) {
	const bad = ` VisibleExpression="[NoSuchName] &gt; 5"`
	for name, attrs := range map[string][2]string{"band": {bad, ""}, "object": {"", bad}} {
		r := reportpkg.NewReport()
		err := r.LoadFromString(`<Report><ReportPage Name="P"><ReportTitleBand Name="B" Width="700" Height="40"` + attrs[0] +
			`><TextObject Name="T" Width="100" Height="20" Text="secret"` + attrs[1] + `/></ReportTitleBand></ReportPage></Report>`)
		if err != nil {
			t.Fatal(err)
		}
		err = engine.New(r).Run(engine.DefaultRunOptions())
		if err == nil || !strings.Contains(err.Error(), "visible expression") {
			t.Errorf("%s: err = %v, want the expression error", name, err)
		}
	}
}
