package engine

import (
	"strings"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/data"
	"github.com/andrewloable/go-fastreport/report"
)

// initTotals copies the AggregateTotal definitions from the report Dictionary
// into the engine so it can accumulate per-row.  Called once at engine start.
func (e *ReportEngine) initTotals() {
	if e.report == nil {
		return
	}
	dict := e.report.Dictionary()
	if dict == nil {
		return
	}
	e.aggregateTotals = dict.AggregateTotals()
	// Build a set of page-footer band names.
	// Mirrors C# Total.IsPageFooter: true when PrintOn is PageFooterBand,
	// ColumnFooterBand, or a HeaderFooterBandBase with RepeatOnEveryPage.
	// Only page-footer totals participate in the StartKeep/EndKeep mechanism;
	// group-footer totals must not be rolled back by keep-together (C# Total.cs).
	pageFooterBands := e.collectPageFooterBandNames()
	hierarchyBands := e.collectHierarchyBandNames()
	e.hierarchyTotals = make(map[*data.AggregateTotal]map[int]*data.AggregateTotal)
	for _, at := range e.aggregateTotals {
		if hierarchyBands[strings.ToLower(at.PrintOn)] {
			e.hierarchyTotals[at] = make(map[int]*data.AggregateTotal)
		}
		at.EndKeep() // a previous run may have stopped while keeping
		at.Reset()
		if at.PrintOn != "" {
			at.IsPageFooter = pageFooterBands[strings.ToLower(at.PrintOn)]
		}
		e.syncTotal(at) // drop the value of a previous run or pass
	}
}

// collectPageFooterBandNames walks the report's page band tree and returns a
// lower-cased set of band names that qualify as "page footer" bands:
//   - PageFooterBand
//   - ColumnFooterBand
//   - HeaderFooterBandBase with RepeatOnEveryPage=true
//
// Mirrors C# Total.IsPageFooter (Total.cs).
func (e *ReportEngine) collectPageFooterBandNames() map[string]bool {
	result := make(map[string]bool)
	if e.report == nil {
		return result
	}
	for _, page := range e.report.Pages() {
		for _, b := range page.AllBands() {
			walkBands(b, nil, func(b report.Base, _ *band.DataBand) {
				switch v := b.(type) {
				case *band.PageFooterBand:
					result[strings.ToLower(v.Name())] = true
				case *band.ColumnFooterBand:
					result[strings.ToLower(v.Name())] = true
				default:
					// Check for HeaderFooterBandBase with RepeatOnEveryPage.
					type repeatChecker interface {
						RepeatOnEveryPage() bool
						Name() string
					}
					if rc, ok := b.(repeatChecker); ok && rc.RepeatOnEveryPage() {
						result[strings.ToLower(rc.Name())] = true
					}
				}
			})
		}
	}
	return result
}

// collectHierarchyBandNames returns the lower-cased names of the bands inside a
// hierarchical data band, such as its footer.
// C# ref: Total.IsInsideHierarchy. ponytail: bands of a subreport are left out.
func (e *ReportEngine) collectHierarchyBandNames() map[string]bool {
	result := make(map[string]bool)
	for _, page := range e.report.Pages() {
		for _, b := range page.AllBands() {
			walkBands(b, nil, func(b report.Base, parent *band.DataBand) {
				if parent != nil && isHierarchical(parent) && b.Name() != "" {
					result[strings.ToLower(b.Name())] = true
				}
			})
		}
	}
	return result
}

// currentTotal returns the total that counts for at now: totals printed inside a
// hierarchy have a separate one for each level below the first.
// C# ref: Total.FindSubTotal.
func (e *ReportEngine) currentTotal(at *data.AggregateTotal) *data.AggregateTotal {
	levels := e.hierarchyTotals[at]
	if levels == nil || e.hierarchyLevel <= 1 {
		return at
	}
	if levels[e.hierarchyLevel] == nil {
		levels[e.hierarchyLevel] = at.Clone()
	}
	return levels[e.hierarchyLevel]
}

// walkBands calls visit for b and every band inside it, with the data band that
// contains it (C# BandBase.ParentDataBand, without subreports).
func walkBands(b report.Base, parent *band.DataBand, visit func(b report.Base, parent *band.DataBand)) {
	visit(b, parent)
	if bb := extractBandBase(b); bb != nil && bb.Child() != nil {
		inside := parent
		if db, ok := b.(*band.DataBand); ok {
			inside = db
		}
		walkBands(bb.Child(), inside, visit)
	}
	switch v := b.(type) {
	case *band.DataBand:
		if v.Header() != nil {
			walkBands(v.Header(), v, visit)
		}
		if v.Footer() != nil {
			walkBands(v.Footer(), v, visit)
		}
		for _, sub := range dataBandSubBands(v) {
			walkBands(sub, v, visit)
		}
	case *band.GroupHeaderBand:
		if v.Header() != nil {
			walkBands(v.Header(), parent, visit)
		}
		if v.Footer() != nil {
			walkBands(v.Footer(), parent, visit)
		}
		if v.GroupFooter() != nil {
			walkBands(v.GroupFooter(), parent, visit)
		}
		if v.NestedGroup() != nil {
			walkBands(v.NestedGroup(), parent, visit)
		}
		if v.Data() != nil {
			walkBands(v.Data(), parent, visit)
		}
	}
}

// accumulateTotalsForBand adds the current row to the totals whose Evaluator is
// bandName and publishes their new values. Totals with an empty Evaluator always
// accumulate (grand-total behaviour).
//
// C# ref: TotalCollection.ProcessBand → if (total.Evaluator == band) total.AddValue()
// The row of an invisible band only counts for totals with IncludeInvisibleRows.
func (e *ReportEngine) accumulateTotalsForBand(bandName string, visible bool) {
	if e.report == nil || len(e.aggregateTotals) == 0 {
		return
	}

	for _, at := range e.aggregateTotals {
		// Skip if Evaluator is set and doesn't match the current band.
		if at.Evaluator != "" && !strings.EqualFold(at.Evaluator, bandName) {
			continue
		}
		if !visible && !at.IncludeInvisibleRows {
			continue
		}

		var val any

		switch at.TotalType {
		case data.TotalTypeCount:
			val = 1
		default:
			if at.Expression == "" {
				continue
			}
			v, err := e.report.Calc(at.Expression)
			if err != nil {
				continue
			}
			val = v
		}

		if at.EvaluateCondition != "" {
			condVal, err := e.report.Calc(at.EvaluateCondition)
			if err == nil {
				if b, ok := condVal.(bool); ok && !b {
					continue
				}
			}
		}

		_ = e.currentTotal(at).Add(val)

		e.syncTotal(at)
	}
}

// syncTotal publishes the value of at to the dictionary's simple Total of the
// same name, where expressions read it.
func (e *ReportEngine) syncTotal(at *data.AggregateTotal) {
	if dict := e.report.Dictionary(); dict != nil {
		if t := dict.FindTotal(at.Name); t != nil {
			t.Value = e.currentTotal(at).Value()
		}
	}
}

// processTotals updates the totals after band b was shown: a data band adds its
// row to the totals it drives, any band resets the totals printed on it.
// Called once per shown band, however many pages it was split over.
//
// C# ref: ReportEngine.Bands.cs ProcessTotals → TotalCollection.ProcessBand
func (e *ReportEngine) processTotals(b *band.BandBase, visible bool) {
	if b == nil {
		return
	}
	if b.FlagIsDataBand {
		e.accumulateTotalsForBand(b.Name(), visible)
	}
	e.resetTotalsForBand(b.Name(), b.Repeated())
}

// endKeepTotals merges the values collected while keeping into the totals and
// syncs the results to the dictionary so expressions see them.
//
// C# ref: TotalCollection.EndKeep
func (e *ReportEngine) endKeepTotals() {
	for _, at := range e.aggregateTotals {
		at.EndKeep()
		e.syncTotal(at)
	}
}

// resetTotalsForBand resets AggregateTotals whose PrintOn matches bandName and
// whose ResetAfterPrint flag is true.  repeated controls whether the band is a
// reprint; when repeated=true, only totals with ResetOnReprint=true are reset.
//
// C# ref: TotalCollection.ProcessBand →
//
//	else if (total.PrintOn == band && total.ResetAfterPrint)
//	    if (!band.Repeated || total.ResetOnReprint) total.ResetValue()
func (e *ReportEngine) resetTotalsForBand(bandName string, repeated bool) {
	if e.report == nil || len(e.aggregateTotals) == 0 || bandName == "" {
		return
	}
	for _, at := range e.aggregateTotals {
		if !strings.EqualFold(at.PrintOn, bandName) {
			continue
		}
		// C# adds or resets, never both.
		if !at.ResetAfterPrint || strings.EqualFold(at.Evaluator, bandName) {
			continue
		}
		if repeated && !at.ResetOnReprint {
			continue
		}
		e.currentTotal(at).Reset()
		e.syncTotal(at)
	}
}
