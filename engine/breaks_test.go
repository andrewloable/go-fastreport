package engine_test

import (
	"testing"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/engine"
	"github.com/andrewloable/go-fastreport/object"
	"github.com/andrewloable/go-fastreport/reportpkg"
)

// newRunningEngine creates an engine that has completed a Run() so
// PreparedPages and page state are initialised.
func newRunningEngine(t *testing.T) *engine.ReportEngine {
	t.Helper()
	r := reportpkg.NewReport()
	pg := reportpkg.NewReportPage()
	r.AddPage(pg)
	e := engine.New(r)
	if err := e.Run(engine.DefaultRunOptions()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	return e
}

// ── BreakBand ─────────────────────────────────────────────────────────────────

func TestBreakBand_CanBreakSplitsBand(t *testing.T) {
	e := newRunningEngine(t)

	// Consume most of the page so only 50px remain.
	toConsume := e.FreeSpace() - 50
	if toConsume > 0 {
		e.AdvanceY(toConsume)
	}

	b := band.NewBandBase()
	b.SetName("BreakTest")
	b.SetHeight(200) // larger than remaining 50px
	b.SetVisible(true)
	b.SetCanBreak(true)
	// C# only breaks a band when at least one object fits above the line.
	txt := object.NewTextObject()
	txt.SetHeight(20)
	txt.SetText("above")
	b.Objects().Add(txt)

	pp := e.PreparedPages()
	pg0Count := len(pp.GetPage(0).Bands)

	e.BreakBand(b)

	// The top portion should have been added to the current page.
	pg0 := pp.GetPage(0)
	if len(pg0.Bands) <= pg0Count {
		t.Error("BreakBand should have added a portion of the band to the current page")
	}
}

func TestBreakBand_NoBreak_NewPage(t *testing.T) {
	e := newRunningEngine(t)

	// Consume all but 10px of free space.
	toConsume := e.FreeSpace() - 10
	if toConsume > 0 {
		e.AdvanceY(toConsume)
	}

	b := band.NewBandBase()
	b.SetName("NoBreakTest")
	b.SetHeight(200)
	b.SetVisible(true)
	b.SetCanBreak(false)

	initialPages := e.PreparedPages().Count()
	e.BreakBand(b)

	// A new page should have been started.
	if e.PreparedPages().Count() <= initialPages {
		t.Error("BreakBand (no-break) should have started a new page")
	}
}
