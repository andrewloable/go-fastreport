package pdf_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/andrewloable/go-fastreport/export/pdf"
	"github.com/andrewloable/go-fastreport/preview"
)

// ExportBase.Export does not pass its io.Writer to the concrete exporter, so
// ExportToFile has to route through the exporter's own Export(pages, w).
// Going straight to ExportBase.Export leaves the PDF writer nil and panics.
func TestExporter_ExportToFile(t *testing.T) {
	pp := preview.New()
	pp.AddPage(600, 800, 1)

	path := filepath.Join(t.TempDir(), "report.pdf")
	exp := pdf.NewExporter()
	if err := exp.ExportToFile(pp, path, exp); err != nil {
		t.Fatalf("ExportToFile: %v", err)
	}

	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if fi.Size() == 0 {
		t.Fatal("ExportToFile wrote an empty file")
	}
}
