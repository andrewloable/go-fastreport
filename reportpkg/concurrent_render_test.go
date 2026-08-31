package reportpkg_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/andrewloable/go-fastreport/engine"
	htmlexp "github.com/andrewloable/go-fastreport/export/html"
)

// TestConcurrentRenders_RealReports renders several real .frx reports at the
// same time, each from its own goroutine with its own Report instance. Nothing
// is shared, so this must be safe; run under -race to catch per-report state
// that has leaked into package-level variables.
//
// Reports are chosen to cover the subsystems that historically kept state in
// globals: matrices (matrix header items and descriptor templates) and
// barcodes (the DataMatrix placement cache).
func TestConcurrentRenders_RealReports(t *testing.T) {
	files := []string{
		"Matrix.frx",
		"Simple Matrix.frx",
		"Matrix With Columns Only.frx",
		"Matrix With Rows Only.frx",
		"Advanced Matrix.frx",
		"Objects Inside The Matrix.frx",
		"Barcode.frx",
		"QR-Codes.frx",
		"Simple List.frx",
		"Groups.frx",
	}

	nwindRaw, err := os.ReadFile(testReportsDir() + "/nwind.xml")
	if err != nil {
		t.Skipf("cannot read nwind.xml: %v", err)
	}

	for _, f := range files {
		t.Run(f, func(t *testing.T) {
			t.Parallel()

			r := loadFRXSmoke(t, f)
			loadNorthWindForReport(r, nwindRaw)

			e := engine.New(r)
			if err := e.Run(engine.DefaultRunOptions()); err != nil {
				t.Fatalf("run %s: %v", f, err)
			}
			var buf bytes.Buffer
			if err := htmlexp.NewExporter().Export(e.PreparedPages(), &buf); err != nil {
				t.Fatalf("export %s: %v", f, err)
			}
			if buf.Len() == 0 {
				t.Fatalf("export %s: empty output", f)
			}
		})
	}
}
