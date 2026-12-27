package reportpkg_test

import (
	"os"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/engine"
	"github.com/andrewloable/go-fastreport/preview"
)

// Data, subtotal and total cells of a matrix carry the number behind the text.
func TestMatrixCells_TypedValue(t *testing.T) {
	nwindRaw, err := os.ReadFile(testReportsDir() + "/nwind.xml")
	if err != nil {
		t.Skipf("cannot read nwind.xml: %v", err)
	}
	r := loadFRXSmoke(t, "Two Row Dimensions.frx")
	loadNorthWindForReport(r, nwindRaw)
	e := engine.New(r)
	if err := e.Run(engine.DefaultRunOptions()); err != nil {
		t.Fatal(err)
	}
	cells := 0
	pp := e.PreparedPages()
	for i := range pp.Count() {
		for _, b := range pp.GetPage(i).Bands {
			for _, o := range b.Objects {
				if o.Kind != preview.ObjectTypeText || !strings.HasPrefix(o.Text, "$") {
					continue
				}
				cells++
				if v, ok := o.Value.(float64); !ok || v == 0 {
					t.Errorf("%q: value %#v, want a number", o.Text, o.Value)
				}
			}
		}
	}
	if cells == 0 {
		t.Error("no currency cells found")
	}
}
