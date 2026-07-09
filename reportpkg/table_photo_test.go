package reportpkg_test

import (
	"os"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/engine"
	"github.com/andrewloable/go-fastreport/preview"
)

// runTableFrxWithNorthWind loads Table.frx, binds nwind.xml data sources, and
// runs the engine. Shared by the go-fastreport-14npw and go-fastreport-q2miy
// regression tests below, which both exercise Table.frx's ManualBuild tables.
func runTableFrxWithNorthWind(t *testing.T) *engine.ReportEngine {
	t.Helper()
	r := loadFRXSmoke(t, "Table.frx")

	nwindPath := testReportsDir() + "/nwind.xml"
	nwindRaw, err := os.ReadFile(nwindPath)
	if err != nil {
		t.Skipf("cannot read nwind.xml: %v", err)
	}
	loadNorthWindForReport(r, nwindRaw)

	e := engine.New(r)
	if err := e.Run(engine.DefaultRunOptions()); err != nil {
		t.Fatalf("run: %v", err)
	}
	return e
}

// go-fastreport-14npw / go-fastreport-q2miy: Table.frx binds employee photos
// (Table3, column-first ManualBuild) and category pictures (Table2, row-first
// ManualBuild) via PictureObject.DataColumn. Both must produce PreparedObjects
// with Kind=ObjectTypePicture and a valid (non-negative) BlobIdx.
func TestTableFrx_PhotosRenderWithImageData(t *testing.T) {
	e := runTableFrxWithNorthWind(t)

	pp := e.PreparedPages()
	if pp.Count() == 0 {
		t.Fatal("no prepared pages")
	}

	var picturesWithBlob, picturesWithoutBlob int
	for pi := 0; pi < pp.Count(); pi++ {
		pg := pp.GetPage(pi)
		for _, b := range pg.Bands {
			for _, obj := range b.Objects {
				if obj.Kind != preview.ObjectTypePicture {
					continue
				}
				// Section-background placeholders in AcrossThenDown tables use
				// BlobIdx=-1 intentionally; only count objects with real dimensions.
				if obj.Width <= 0 || obj.Height <= 0 {
					continue
				}
				if obj.BlobIdx >= 0 {
					picturesWithBlob++
				} else {
					picturesWithoutBlob++
				}
			}
		}
	}

	// nwind.xml has 9 Employees and 8 Categories, each bound to a PictureObject
	// (Employees.Photo in Table3, Categories.Picture in Table2).
	const wantMin = 17
	if picturesWithBlob < wantMin {
		t.Errorf("expected at least %d rendered picture objects with image data, got %d (and %d without)",
			wantMin, picturesWithBlob, picturesWithoutBlob)
	}
}

// go-fastreport-q2miy: Table2's ManualBuild is row-first (no FixedRows/
// FixedColumns) - "PrintRow(0); PrintColumns(); foreach: PrintRow(1);
// PrintColumns()". Every [Categories.*] expression must be evaluated to real
// data; none should survive as literal bracket text in the rendered output.
func TestTableFrx_RowFirstManualBuildEvaluatesExpressions(t *testing.T) {
	e := runTableFrxWithNorthWind(t)

	pp := e.PreparedPages()
	if pp.Count() == 0 {
		t.Fatal("no prepared pages")
	}

	wantNames := []string{
		"Beverages", "Condiments", "Confections", "Dairy Products",
		"Grains/Cereals", "Meat/Poultry", "Produce", "Seafood",
	}
	found := make(map[string]bool)
	var allText strings.Builder

	for pi := 0; pi < pp.Count(); pi++ {
		pg := pp.GetPage(pi)
		for _, b := range pg.Bands {
			for _, obj := range b.Objects {
				if obj.Text == "" {
					continue
				}
				allText.WriteString(obj.Text)
				allText.WriteByte('\n')
				for _, name := range wantNames {
					if strings.Contains(obj.Text, name) {
						found[name] = true
					}
				}
			}
		}
	}

	if strings.Contains(allText.String(), "[Categories.") {
		t.Error("output still contains an unevaluated [Categories.*] expression")
	}
	for _, name := range wantNames {
		if !found[name] {
			t.Errorf("expected category %q to appear in rendered output", name)
		}
	}
}
