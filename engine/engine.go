// Package engine implements the go-fastreport report engine.
// It drives report execution: initialising data sources, iterating bands,
// and producing a stream of prepared pages ready for export.
package engine

import (
	"context"
	"fmt"
	"math"
	"sync/atomic"
	"time"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/data"
	"github.com/andrewloable/go-fastreport/object"
	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/reportpkg"
	"github.com/andrewloable/go-fastreport/table"
)

// RunOptions controls optional aspects of a report run.
type RunOptions struct {
	// Append appends output to existing prepared pages instead of replacing them.
	Append bool
	// ResetDataState re-initialises data sources before running.
	ResetDataState bool
	// MaxPages limits the number of output pages (0 = unlimited).
	MaxPages int
	// Context is an optional context for cancellation and deadline support.
	// When the context is cancelled the engine stops after the current band.
	Context context.Context
}

// DefaultRunOptions returns RunOptions with the most common defaults.
func DefaultRunOptions() RunOptions {
	return RunOptions{ResetDataState: true}
}

// ReportEngine drives the execution of a Report.
// It is the Go equivalent of FastReport.Engine.ReportEngine.
type ReportEngine struct {
	// report is the report definition being executed.
	report *reportpkg.Report

	// curX / curY track the current print position on the page (pixels).
	curX float32
	curY float32

	// curColumn is the zero-based index of the current multi-column slot.
	curColumn int

	// date is the snapshot of "now" captured at the start of Phase 1.
	date time.Time

	// finalPass is true during the optional second (double-pass) run.
	finalPass bool

	// pageNo is the logical (displayed) page number of the current page.
	pageNo int

	// totalPages is the total number of logical pages in the prepared output.
	totalPages int

	// knownTotalPages, when > 0, is the first-pass page count used by
	// syncPageVariables as the TotalPages system variable during the second pass.
	// This allows [TotalPages] expressions to resolve correctly in double-pass reports.
	knownTotalPages int

	// bandRepeated is the Repeated flag of the band being printed, see PrintOn.
	bandRepeated bool

	// rowNo is the current data row number within the current data band (1-based).
	rowNo int

	// absRowNo is the absolute row number of the current data band (1-based).
	absRowNo int

	// absRows holds the number of rows each data band has printed in this pass.
	absRows map[*band.DataBand]int

	// openedOutlines is the number of outline entries the last shown data band or
	// group header left open, see popOutlines.
	openedOutlines int

	// hierarchyLevel is the nesting depth in hierarchical reports.
	hierarchyLevel int

	// hierarchyRowNo is a dot-separated string like "1.2.3" for hierarchical reports.
	hierarchyRowNo string

	// hierarchyIndent is the horizontal indent (in pixels) applied to each band
	// when rendering a hierarchical DataBand. It equals DataBand.Indent * (level-1).
	// Mirrors C# ReportEngine.Bands.cs lines 469-476.
	hierarchyIndent float32

	// pagesLimit is the maximum number of prepared pages (0 = unlimited).
	pagesLimit int

	// pageWidth / pageHeight are the usable dimensions of the current page (pixels).
	// These are set from the current ReportPage's paper size minus margins.
	pageWidth  float32
	pageHeight float32

	// freeSpace is the remaining vertical space on the current page (pixels).
	freeSpace float32

	// dataSources is the flat list of data sources registered for this run.
	dataSources []*data.BaseDataSource

	// aggregateTotals holds the aggregate total accumulators for this run.
	// They are populated from the report Dictionary at engine start and
	// accumulated per-row during data band execution.
	aggregateTotals []*data.AggregateTotal

	// hierarchyTotals holds the totals printed inside a hierarchical band, with
	// their separate totals per level, see currentTotal.
	hierarchyTotals map[*data.AggregateTotal]map[int]*data.AggregateTotal

	// startReportFired tracks whether the OnStartReport event has already been fired.
	startReportFired bool

	// aborted is set by Abort and fail. It is atomic because Abort may be
	// called from another goroutine.
	aborted atomic.Bool

	// limitReached is set when the current pass needs a page beyond pageLimit.
	limitReached bool

	// runErr is the first error raised where it cannot be returned (see fail).
	runErr error

	// preparedPages is the output collection built during the run.
	preparedPages *preview.PreparedPages

	// currentPage is the ReportPage template currently being processed.
	currentPage *reportpkg.ReportPage

	// columnStartY is the Y position at the top of the current column body.
	columnStartY float32

	// keep-together state (see keep.go)
	keeping       bool
	keepPosition  int
	keepOutline   *preview.OutlineItem
	keepBookmarks int
	keepCurX      float32
	keepCurY      float32
	keepDeltaY    float32

	// page number tracking (see pagenumbers.go)
	pageNumbers   []pageNumberInfo
	logicalPageNo int
	curPage       int // zero-based index of the current prepared page (-1 before first AddPage)

	// reprint headers/footers (see reprint.go)
	reprintHeaders     []reprintEntry
	reprintFooters     []reprintEntry
	keepReprintHeaders []reprintEntry
	keepReprintFooters []reprintEntry

	// deferred object processing (see processat.go)
	deferredObjects []deferredItem
	stateHandlers   []EngineStateHandler

	// customObjects tracks TextObjects with ProcessAtCustom so that
	// ProcessObject(obj) can manually trigger deferred text evaluation.
	// The map value is the closure that evaluates the text and updates
	// the PreparedObject. Keyed by TextObject pointer.
	// C# equivalent: objectsToProcess list filtered by ProcessInfo.TextObject.
	customObjects map[*object.TextObject]func()

	// ctx is an optional context for cancellation. Nil means no cancellation.
	ctx context.Context

	// isFirstReportPage is true until the first ReportPage template has
	// started rendering. Used for page numbering and CanPrint logic.
	isFirstReportPage bool

	// firstReportPage is the PreparedPages index of the first page rendered
	// for the current report. Used to determine first/last page for PrintOn.
	firstReportPage int

	// originX is the X offset used for reprint bands in subreport contexts.
	// Mirrors C# ReportEngine.originX.
	originX float32

	// outputBand, when non-nil, redirects subreport band output into this
	// PreparedBand instead of adding new PreparedBands to the page.
	// outputBandOffsetX/Y are the Left/Top of the SubreportObject on the
	// parent band, used to offset subreport object coordinates.
	outputBand        *preview.PreparedBand
	outputBandOffsetX float32
	outputBandOffsetY float32

	// groupStack tracks the ancestor GroupHeaderBands of the DataBand currently
	// being iterated. The innermost (direct parent) group is at index 0, and
	// outer groups are appended as showGroupTree recurses. getAllFooters uses
	// this to include GroupFooterBands in the keep-with-data height calculation.
	groupStack []*band.GroupHeaderBand

	// pendingHSplit is set during matrix processing when the matrix table is
	// wider than the page. Consumed after the band is built to split columns
	// across pages. Cleared after use.
	pendingHSplit *matrixHSplitInfo

	// acrossThenDownRendered is set when renderManualBuildAcrossThenDown has
	// already added all PreparedBands for the table directly. showBand must
	// skip its normal AddBand / splitPreparedBandAcrossPages path.
	acrossThenDownRendered bool

	// pendingAcrossTable, when non-nil, holds a deferred ManualBuild
	// AcrossThenDown table that must be rendered AFTER its containing band
	// has been added to the page at the reduced "header-only" height.
	//
	// C# ref: TableObject.SaveState sets parent.Height = Top and registers
	// parent.AfterPrint += ResultTable.GeneratePages (TableObject.cs line 316).
	// This ensures the band's header (TextObjects above the table) renders at
	// the correct page position before the table itself starts generating pages.
	pendingAcrossTable *pendingAcrossTableInfo

	// masterDataBand is the DataBand currently being iterated in RunDataBandFull.
	// It is used by renderSubreport to apply master-detail relation filters to
	// subreport page bands, mirroring C# BandBase.ParentDataBand which walks up
	// through ReportPage.Subreport to reach the enclosing DataBand.
	// C# ref: BandBase.cs ParentDataBand (lines 311-323) and
	//         DataBand.InitDataSource (DataBand.cs line 567).
	masterDataBand *band.DataBand
}

// pendingAcrossTableInfo carries the parameters needed to defer
// renderManualBuildAcrossThenDown until after the containing band is placed.
type pendingAcrossTableInfo struct {
	base     *table.TableBase
	originX  float32
	originY  float32
	bandName string
}

// New creates a ReportEngine for the given report.
func New(r *reportpkg.Report) *ReportEngine {
	return &ReportEngine{
		report:        r,
		pageNo:        1,
		rowNo:         1,
		absRowNo:      1,
		curPage:       -1,
		preparedPages: preview.New(),
	}
}

// ── Properties ────────────────────────────────────────────────────────────────

// CurX returns the current horizontal print position in pixels.
func (e *ReportEngine) CurX() float32 { return e.curX }

// SetCurX sets the current horizontal print position.
func (e *ReportEngine) SetCurX(v float32) { e.curX = v }

// CurY returns the current vertical print position in pixels.
func (e *ReportEngine) CurY() float32 { return e.curY }

// SetCurY sets the current vertical print position.
func (e *ReportEngine) SetCurY(v float32) { e.curY = v }

// CurColumn returns the zero-based index of the current print column.
func (e *ReportEngine) CurColumn() int { return e.curColumn }

// PageWidth returns the usable page width (paper width minus left+right margins) in pixels.
func (e *ReportEngine) PageWidth() float32 { return e.pageWidth }

// PageHeight returns the usable page height (paper height minus top+bottom margins) in pixels.
func (e *ReportEngine) PageHeight() float32 { return e.pageHeight }

// FreeSpace returns the remaining vertical space on the current page in pixels.
// This mirrors the C# FreeSpace property:
//
//	PageHeight - PageFooterHeight - ColumnFooterHeight - GetFootersHeight() - CurY
//
// It computes dynamically from the current state rather than relying on a
// decremented field.
func (e *ReportEngine) FreeSpace() float32 {
	// UnlimitedHeight: return effectively unlimited space so page breaks never trigger.
	if e.currentPage != nil && e.currentPage.UnlimitedHeight {
		return math.MaxFloat32 / 2
	}
	fs := e.pageHeight
	fs -= e.PageFooterHeight()
	fs -= e.ColumnFooterHeight()
	fs -= e.getReprintFootersHeight()
	fs -= e.curY
	if fs < 0 {
		fs = 0
	}
	return fs
}

// effectiveFreeSpace returns the free space available for data bands.
// This is the same as FreeSpace() — it computes the C# FreeSpace property
// which already deducts footer heights.
func (e *ReportEngine) effectiveFreeSpace() float32 {
	return e.FreeSpace()
}

// PageNo returns the current logical page number (1-based).
// In C#, this calls GetLogicalPageNumber() which reads from the pageNumbers
// array and applies InitialPageNumber. The Go version delegates to the same
// helper, falling back to the raw pageNo when the array is empty.
func (e *ReportEngine) PageNo() int { return e.GetLogicalPageNumber() }

// TotalPages returns the total number of logical pages prepared so far.
// In C#, this calls GetLogicalTotalPages() which reads from the pageNumbers
// array. The Go version delegates to the same helper, falling back to the
// raw totalPages when the array is empty.
func (e *ReportEngine) TotalPages() int { return e.GetLogicalTotalPages() }

// RowNo returns the current data row number within the current data band (1-based).
func (e *ReportEngine) RowNo() int { return e.rowNo }

// AbsRowNo returns the absolute row number of the current data band (1-based).
// Unlike RowNo it is not reset by groups or master rows.
func (e *ReportEngine) AbsRowNo() int { return e.absRowNo }

// FinalPass returns true when the engine is in the second (double) pass.
func (e *ReportEngine) FinalPass() bool { return e.finalPass }

// FirstPass returns true when the engine is in the first (or only) pass.
// In single-pass mode this is always true.
func (e *ReportEngine) FirstPass() bool {
	return !(e.report.DoublePass && e.finalPass)
}

// HierarchyLevel returns the nesting depth in hierarchical reports. The first
// level is 1.
func (e *ReportEngine) HierarchyLevel() int { return e.hierarchyLevel }

// HierarchyRowNo returns the dot-separated hierarchy row identifier (e.g. "1.2.3").
func (e *ReportEngine) HierarchyRowNo() string { return e.hierarchyRowNo }

// Date returns the date/time snapshot captured at the start of the run.
func (e *ReportEngine) Date() time.Time { return e.date }

// Aborted returns true if the run was stopped by Abort, Report.Abort or a failure.
func (e *ReportEngine) Aborted() bool {
	return e.aborted.Load() || e.report != nil && e.report.Aborted()
}

// Abort signals the engine to stop processing after the current band. It may
// be called from another goroutine.
func (e *ReportEngine) Abort() { e.aborted.Store(true) }

// cancelled reports whether the run was aborted, failed, or lost its context.
func (e *ReportEngine) cancelled() bool {
	return e.Aborted() || e.ctx != nil && e.ctx.Err() != nil
}

// stopped reports whether no further rows, bands or pages must be started.
// Every loop over data checks it.
func (e *ReportEngine) stopped() bool { return e.limitReached || e.cancelled() }

// stopErr returns the error of a stopped run: the first failure, else the
// cancellation of the context. Abort is not an error.
func (e *ReportEngine) stopErr() error {
	if e.runErr != nil {
		return e.runErr
	}
	if e.ctx != nil && e.ctx.Err() != nil {
		return fmt.Errorf("engine cancelled: %w", e.ctx.Err())
	}
	return nil
}

// fail stops the run because of err, from code that has no error result
// (groups and subreports). Run returns the first such error.
func (e *ReportEngine) fail(err error) {
	if e.runErr == nil {
		e.runErr = err
	}
	e.aborted.Store(true)
}

// UnlimitedHeight returns whether the current page has unlimited (dynamic) height.
// Mirrors C# ReportEngine.UnlimitedHeight property (ReportEngine.cs line 119-122):
//
//	public bool UnlimitedHeight { get { return page.UnlimitedHeight; } }
func (e *ReportEngine) UnlimitedHeight() bool {
	if e.currentPage == nil {
		return false
	}
	return e.currentPage.UnlimitedHeight
}

// UnlimitedWidth returns whether the current page has unlimited (dynamic) width.
// Mirrors C# ReportEngine.UnlimitedWidth property (ReportEngine.cs line 127-130).
func (e *ReportEngine) UnlimitedWidth() bool {
	if e.currentPage == nil {
		return false
	}
	return e.currentPage.UnlimitedWidth
}

// UnlimitedHeightValue returns the current rendered height of the unlimited-height page.
// Mirrors C# ReportEngine.UnlimitedHeightValue getter (ReportEngine.cs line 135-138).
func (e *ReportEngine) UnlimitedHeightValue() float32 {
	if e.currentPage == nil {
		return 0
	}
	return e.currentPage.UnlimitedHeightValue
}

// SetUnlimitedHeightValue sets the current rendered height of the unlimited-height page.
// Mirrors C# ReportEngine.UnlimitedHeightValue setter (ReportEngine.cs line 138).
func (e *ReportEngine) SetUnlimitedHeightValue(v float32) {
	if e.currentPage == nil {
		return
	}
	e.currentPage.UnlimitedHeightValue = v
}

// UnlimitedWidthValue returns the current rendered width of the unlimited-width page.
// Mirrors C# ReportEngine.UnlimitedWidthValue getter (ReportEngine.cs line 144-147).
func (e *ReportEngine) UnlimitedWidthValue() float32 {
	if e.currentPage == nil {
		return 0
	}
	return e.currentPage.UnlimitedWidthValue
}

// SetUnlimitedWidthValue sets the current rendered width of the unlimited-width page.
// Mirrors C# ReportEngine.UnlimitedWidthValue setter (ReportEngine.cs line 147).
func (e *ReportEngine) SetUnlimitedWidthValue(v float32) {
	if e.currentPage == nil {
		return
	}
	e.currentPage.UnlimitedWidthValue = v
}

// ── Run ───────────────────────────────────────────────────────────────────────

// Run executes the report with the provided options.
// It runs Phase 1 (data initialisation), Phase 2 (page generation), and
// Phase 3 (finish events and page limiting).
// Returns an error if any phase fails.
func (e *ReportEngine) Run(opts RunOptions) error {
	e.pagesLimit = opts.MaxPages
	if opts.Context != nil {
		e.ctx = opts.Context
	} else {
		e.ctx = context.Background()
	}

	// Register Engine.* functions so expressions like
	// [Engine.GetBookmarkPage([Categories.CategoryName])] resolve correctly.
	// C# exposes these as methods on the ReportEngine object; in Go we inject
	// them as callable functions in the expression environment.
	// The "Engine." prefix is sanitised to "Engine_" by rewriteEnginePrefix in calc.go.
	e.registerEngineFunctions()

	if err := e.runPhase1(opts.ResetDataState); err != nil {
		e.runFinished()
		return fmt.Errorf("engine phase 1: %w", err)
	}
	// Check context between phases.
	if err := e.ctx.Err(); err != nil {
		e.runFinished()
		return fmt.Errorf("engine cancelled: %w", err)
	}
	if err := e.runPhase2(opts.Append); err != nil {
		e.runFinished()
		return fmt.Errorf("engine phase 2: %w", err)
	}
	e.runFinished()
	return nil
}

// runPhase1 initialises data sources and fires the OnStartReport event.
func (e *ReportEngine) runPhase1(resetDataState bool) error {
	e.date = time.Now()
	e.aborted.Store(false)
	e.report.SetAborted(false)
	e.runErr = nil
	e.knownTotalPages = 0 // left set when a second pass fails
	e.startReportFired = false

	// Seed system variables into the dictionary before data init.
	e.ensureSystemVariables()
	// Initialise aggregate total accumulators from the Dictionary.
	e.initTotals()
	// Evaluate parameter expressions (may reference system variables).
	e.initParameters()

	if resetDataState {
		if err := e.initializeData(); err != nil {
			return err
		}
	}
	// Resolve relation DataSource pointers from their string names.
	if dict := e.report.Dictionary(); dict != nil {
		dict.ResolveRelations()
	}

	// Fire OnStartReport event.
	if e.report.StartReportEvent != "" {
		// Event firing is handled by the script engine in a full implementation.
		// Here we record that it was fired.
	}
	if e.report.OnStartReport != nil {
		e.report.OnStartReport()
	}
	e.startReportFired = true
	return nil
}

// runPhase2 runs one or two passes of page generation.
func (e *ReportEngine) runPhase2(appendMode bool) error {
	if err := e.prepareToFirstPass(appendMode); err != nil {
		return err
	}

	// Fire ReportStarted before page iteration (matches C# RunReportPages wrapper).
	e.OnStateChanged(e.report, EngineStateReportStarted)

	if err := e.runReportPages(); err != nil {
		return err
	}

	// Fire ReportFinished after first pass page iteration.
	e.OnStateChanged(e.report, EngineStateReportFinished)

	// Drop the page past the limit before the pages are counted. C# skips the
	// second pass when the limit is reached, which leaves TotalPages at 0; here
	// it runs, with the number of pages that are kept.
	e.limitPreparedPages()

	// Reset logical page numbers between passes.
	e.ResetLogicalPageNumber()

	// Double-pass: run a second (final) pass to resolve TotalPages references.
	// The first pass establishes totalPages; the second pass re-renders the
	// report with that value known. The first-pass output must be discarded so
	// that the final PreparedPages contains only the second-pass result.
	if e.report.DoublePass && !e.cancelled() {
		e.finalPass = true
		// Save first-pass total so TotalPages expressions resolve correctly.
		e.knownTotalPages = e.totalPages
		e.totalPages = 0
		e.resetPageNumber()
		// Roll back first-pass output, saving bookmarks/outline as fallback.
		// Mirrors C# PrepareToSecondPass → PreparedPages.ClearFirstPass()
		// (ReportEngine.cs:371-372), which rolls back to the PrepareToFirstPass
		// checkpoint while preserving first-pass bookmark items for GetPageNo fallback.
		if e.preparedPages != nil {
			e.preparedPages.ClearFirstPass()
		}
		if err := e.prepareToSecondPass(); err != nil {
			return err
		}

		e.OnStateChanged(e.report, EngineStateReportStarted)

		if err := e.runReportPages(); err != nil {
			return err
		}

		e.OnStateChanged(e.report, EngineStateReportFinished)

		e.knownTotalPages = 0 // reset after second pass
	}
	return e.stopErr()
}

// runFinished fires the OnFinishReport event and enforces the page limit.
func (e *ReportEngine) runFinished() {
	// Fire OnFinishReport event (script engine in full implementation).
	if e.report.FinishReportEvent != "" {
		// event would be fired here
	}
	if e.report.OnFinishReport != nil {
		e.report.OnFinishReport()
	}
	e.limitPreparedPages()
}

// initParameters evaluates Expression fields on all dictionary parameters and
// sets their Value. Child parameters are evaluated recursively after parents so
// that parent values are available to child expressions.
func (e *ReportEngine) initParameters() {
	if e.report == nil {
		return
	}
	dict := e.report.Dictionary()
	if dict == nil {
		return
	}
	var evalParams func(params []*data.Parameter)
	evalParams = func(params []*data.Parameter) {
		for _, p := range params {
			if p.Expression != "" {
				if val, err := e.report.Calc(p.Expression); err == nil {
					p.Value = val
				}
			}
			// Recurse into nested child parameters.
			evalParams(p.Parameters())
		}
	}
	evalParams(dict.Parameters())
}

// dataSourceInit is a testability hook that wraps (*data.BaseDataSource).Init.
// In production it delegates to ds.Init(); tests may replace it temporarily to
// inject an error and cover the otherwise-unreachable error-return branches in
// initializeData, runPhase1, and Run.
var dataSourceInit = func(ds *data.BaseDataSource) error {
	return ds.Init()
}

// prepareToFirstPassHook is a testability hook that implements the body of
// prepareToFirstPass. Tests may replace it to inject an error and cover the
// `return err` branch in runPhase2 (the first-pass prepare step) that is
// otherwise unreachable because the function always returns nil in production.
var prepareToFirstPassHook = func(e *ReportEngine, appendMode bool) error {
	// Mirror C# PrepareToFirstPass: set finalPass based on DoublePass.
	e.finalPass = !e.report.DoublePass
	if !appendMode {
		e.pageNo = e.report.InitialPageNumber
		e.totalPages = 0
		e.curY = 0
		e.curX = 0
		e.curColumn = 0
		e.rowNo = 1
		e.absRowNo = 1
		if e.preparedPages != nil {
			e.preparedPages.Clear()
		}
	}
	e.absRows = nil
	e.isFirstReportPage = true
	e.hierarchyLevel = 1
	e.freeSpace = e.pageHeight
	// Initialise reprint lists, page numbers, and clear deferred objects.
	e.initReprint()
	e.initPageNumbers()
	e.deferredObjects = nil
	// Save first-pass checkpoint so ClearFirstPass can restore it during second pass.
	// Mirrors C# PrepareToFirstPass → PreparedPages.PrepareToFirstPass() (ReportEngine.cs:361).
	if e.preparedPages != nil {
		e.preparedPages.PrepareToFirstPass()
	}
	return nil
}

// prepareToSecondPassHook is a testability hook that implements the body of
// prepareToSecondPass. Tests may replace it to inject an error and cover the
// `return err` branch in runPhase2's double-pass block that is otherwise
// unreachable because the function always returns nil in production.
var prepareToSecondPassHook = func(e *ReportEngine) error {
	e.curY = 0
	e.curX = 0
	e.curColumn = 0
	e.rowNo = 1
	e.absRowNo = 1
	e.absRows = nil
	e.freeSpace = e.pageHeight
	// Mirror C# PrepareToSecondPass: clear totals, deferred objects, first-pass output.
	e.deferredObjects = nil
	// C# InitializeSecondPassData (ReportEngine.cs lines 339-351):
	// reset all data sources to their first row so the second pass
	// re-reads the same data as the first pass.
	e.initializeSecondPassData()
	// C# PrepareToSecondPass also clears totals (Totals.ClearValues).
	e.initTotals()
	return nil
}

// initializeSecondPassData resets all registered data sources back to row 0
// so the second (double-pass) run re-reads the same data as the first pass.
//
// C# ReportEngine.cs InitializeSecondPassData (lines 339-351):
//
//	foreach DataSourceBase where RowCount > 0: data.First()
func (e *ReportEngine) initializeSecondPassData() {
	for _, ds := range e.dataSources {
		if ds != nil && ds.RowCount() > 0 {
			_ = ds.First()
		}
	}
}

// initializeData opens all registered data sources.
func (e *ReportEngine) initializeData() error {
	for _, ds := range e.dataSources {
		if err := dataSourceInit(ds); err != nil {
			return fmt.Errorf("data source %q: %w", ds.Name(), err)
		}
	}
	return nil
}

// prepareToFirstPass resets engine state for the first (or only) pass.
func (e *ReportEngine) prepareToFirstPass(appendMode bool) error {
	return prepareToFirstPassHook(e, appendMode)
}

// prepareToSecondPass resets positioning for the second pass.
func (e *ReportEngine) prepareToSecondPass() error {
	return prepareToSecondPassHook(e)
}

// runReportPages iterates through the report's ReportPages and generates output.
// Pages with Visible=false or referenced as subreport detail pages are skipped.
// This matches C# RunReportPages: if (page.Visible && page.Subreport == null).
func (e *ReportEngine) runReportPages() error {
	// Build the set of page names used as subreport detail pages.
	// Those pages should not be rendered as top-level report pages.
	// Mirrors C# RunReportPages line 92: page.Subreport == null check.
	subreportPages := e.collectAllSubreportPageNames()
	e.limitReached = false

	for _, pg := range e.report.Pages() {
		if e.stopped() {
			break
		}
		if limit := e.pageLimit(); limit > 0 && e.totalPages >= limit && !pg.PrintOnPreviousPage {
			break
		}
		// Skip invisible pages (drill-down/detail pages).
		if !pg.Visible() {
			continue
		}
		// Evaluate VisibleExpression — mirrors C# ReportEngine.Pages.cs lines 81-84.
		// When set, it overrides the static Visible flag.
		if expr := pg.VisibleExpression; expr != "" && e.report != nil {
			if val, err := e.report.Calc(expr); err == nil {
				if bv, ok := val.(bool); ok && !bv {
					continue
				}
			}
		}
		// Skip pages referenced as subreport detail pages.
		// C# RunReportPages line 92: if (page.Subreport == null).
		if subreportPages[pg.Name()] {
			continue
		}
		// Evaluate PrintableExpression — mirrors C# ReportEngine.Pages.cs lines 87-90.
		// When the expression evaluates to false the page is excluded from output.
		if expr := pg.PrintableExpression; expr != "" && e.report != nil {
			if val, err := e.report.Calc(expr); err == nil {
				if bv, ok := val.(bool); ok && !bv {
					continue
				}
			}
		}
		if err := e.RunReportPage(pg); err != nil {
			return err
		}
	}
	return e.stopErr()
}

// resetPageNumber resets the logical page counter for the second pass.
func (e *ReportEngine) resetPageNumber() {
	e.pageNo = e.report.InitialPageNumber
	e.curPage = -1
	e.isFirstReportPage = true
	e.firstReportPage = 0
}

// pageLimit returns the maximum number of pages of this run, 0 for no limit:
// the smaller of RunOptions.MaxPages and Report.MaxPages.
func (e *ReportEngine) pageLimit() int {
	limit := e.pagesLimit
	if e.report != nil && e.report.MaxPages > 0 && (limit <= 0 || e.report.MaxPages < limit) {
		limit = e.report.MaxPages
	}
	return max(limit, 0)
}

// limitPreparedPages enforces the page limit by trimming the pages, their
// counter and their logical page numbers, so that they stay in sync.
// Mirrors C# ReportEngine.LimitPreparedPages (ReportEngine.cs lines 406-424).
func (e *ReportEngine) limitPreparedPages() {
	limit := e.pageLimit()
	if limit == 0 || e.totalPages <= limit {
		return
	}
	e.totalPages = limit
	if e.preparedPages != nil {
		e.preparedPages.TrimTo(limit)
	}
	e.curPage = min(e.curPage, limit-1)
	if n := limit - e.firstReportPage; n > 0 && n < len(e.pageNumbers) {
		e.pageNumbers = e.pageNumbers[:n]
		e.logicalPageNo = e.pageNumbers[n-1].pageNo
	}
}

// ── Data source registration ──────────────────────────────────────────────────

// RegisterDataSource adds a data source to be initialised during Phase 1.
func (e *ReportEngine) RegisterDataSource(ds *data.BaseDataSource) {
	e.dataSources = append(e.dataSources, ds)
}

// DataSources returns the registered data sources.
func (e *ReportEngine) DataSources() []*data.BaseDataSource {
	return e.dataSources
}

// ── Position helpers ──────────────────────────────────────────────────────────

// AdvanceY moves the vertical position down by delta pixels.
// Also decrements the freeSpace field to keep it in sync with curY.
func (e *ReportEngine) AdvanceY(delta float32) {
	e.curY += delta
	e.freeSpace -= delta
	if e.freeSpace < 0 {
		e.freeSpace = 0
	}
}

// NewPage resets the vertical position for a new page and increments counters.
// It also updates the logical page numbering to keep TotalPages() correct.
func (e *ReportEngine) NewPage() {
	e.curY = 0
	e.curX = 0
	e.curColumn = 0
	e.totalPages++
	e.pageNo++
	e.curPage++
	e.IncLogicalPageNumber()
}
