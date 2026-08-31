package reportpkg_test

// Concurrent-render coverage for acadrixa-jiv: a single Cloudflare Container
// instance serves multiple requests at once, so Report.Prepare() must be safe
// to call from many goroutines simultaneously.

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/band"
	_ "github.com/andrewloable/go-fastreport/engine" // registers prepare func
	htmlexp "github.com/andrewloable/go-fastreport/export/html"
	"github.com/andrewloable/go-fastreport/object"
	"github.com/andrewloable/go-fastreport/reportpkg"
)

// TestReport_Prepare_ConcurrentRendersDoNotRace renders many distinct reports
// concurrently through the public Report.Prepare() path. Each render's report
// carries a marker unique to it; if concurrent renders share mutable state
// incorrectly, one render's output will contain another's marker. Run under
// -race so any unsynchronized access to package-level state is also caught.
func TestReport_Prepare_ConcurrentRendersDoNotRace(t *testing.T) {
	const n = 16

	for i := 0; i < n; i++ {
		t.Run(fmt.Sprintf("render-%d", i), func(t *testing.T) {
			t.Parallel()

			marker := fmt.Sprintf("Report-%d-Marker", i)

			r := reportpkg.NewReport()
			pg := reportpkg.NewReportPage()

			hdr := band.NewPageHeaderBand()
			hdr.SetName("PageHeader")
			hdr.SetHeight(20)
			hdr.SetVisible(true)

			txt := object.NewTextObject()
			txt.SetName("Title")
			txt.SetText(marker)
			txt.SetLeft(0)
			txt.SetTop(0)
			txt.SetWidth(200)
			txt.SetHeight(20)
			txt.SetVisible(true)
			hdr.Objects().Add(txt)

			pg.SetPageHeader(hdr)
			r.AddPage(pg)

			if err := r.Prepare(); err != nil {
				t.Fatalf("Prepare: %v", err)
			}

			exp := htmlexp.NewExporter()
			var buf bytes.Buffer
			if err := exp.Export(r.PreparedPages(), &buf); err != nil {
				t.Fatalf("HTML export: %v", err)
			}
			out := buf.String()

			if !strings.Contains(out, marker) {
				t.Fatalf("expected own marker %q in output, got:\n%s", marker, out)
			}
			for j := 0; j < n; j++ {
				if j == i {
					continue
				}
				other := fmt.Sprintf("Report-%d-Marker", j)
				if strings.Contains(out, other) {
					t.Fatalf("render %d's output leaked render %d's marker %q", i, j, other)
				}
			}
		})
	}
}
