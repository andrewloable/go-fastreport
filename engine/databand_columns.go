package engine

import (
	"image/color"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/data"
	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/utils"
)

// dataBandColumnState tracks the current column position while rendering a
// multi-column DataBand. Rows are placed left-to-right (AcrossThenDown layout)
// before the Y cursor advances.
type dataBandColumnState struct {
	// colCount is the number of columns (>= 2 when multi-column mode is active).
	colCount int
	// colWidth is the pixel width of each column (= db.Width()).
	colWidth float32
	// colIdx is the index of the next column to fill (0-based).
	colIdx int
	// rowY is the Y position for the current row of columns.
	rowY float32
	// rowHeight is the maximum band height seen in the current column row.
	rowHeight float32
}

// newDataBandColumnState creates a dataBandColumnState for db if multi-column
// mode is active (Columns.Count > 1). Returns nil for single-column bands.
func newDataBandColumnState(e *ReportEngine, db *band.DataBand) *dataBandColumnState {
	cols := db.Columns()
	if cols == nil || cols.Count() <= 1 {
		return nil
	}
	return &dataBandColumnState{
		colCount: cols.Count(),
		colWidth: db.Width(),
		colIdx:   0,
		rowY:     e.curY,
	}
}

// showBandInColumn renders db into the prepared pages at the current column
// position without advancing curY prematurely. curY is only advanced when
// all columns in a column-row have been filled.
//
// It returns true if a page break occurred (the caller may need to handle
// header reprinting). The column state is updated in-place.
func (e *ReportEngine) showBandInColumn(db *band.DataBand, cs *dataBandColumnState) {
	bb := &db.BandBase
	e.openedOutlines = 0
	if !bb.Visible() {
		e.processTotals(bb, false)
		return
	}

	height := e.CalcBandHeight(bb)
	if height <= 0 {
		e.processTotals(bb, true)
		return
	}

	// Check free space: if this is the first column of a new column-row and the
	// band doesn't fit, start a new page.
	// Use FreeSpace() (computed, deducts footer height) rather than e.freeSpace
	// (raw field), mirroring C# ReportEngine.Bands.cs where FreeSpace already
	// deducts PageFooterHeight. Mirrors ShowBand free-space check in bands.go:487.
	if cs.colIdx == 0 && bb.FlagCheckFreeSpace && e.FreeSpace() < height {
		e.startNewPageForCurrent()
		cs.rowY = e.curY
	}

	if e.addBandOutline(bb) {
		e.openedOutlines = 1
	}

	// Track the tallest band in this column-row.
	if height > cs.rowHeight {
		cs.rowHeight = height
	}

	// Compute X offset for this column.
	// C# ref: ReportEngine.DataBands.cs line 263 — when Config.RightToLeft, reverse the column index.
	colPos := cs.colIdx
	if utils.DefaultConfig.GetRightToLeft() {
		colPos = cs.colCount - cs.colIdx - 1
	}
	xOffset := float32(colPos) * cs.colWidth

	if e.preparedPages != nil {
		// C# RenderBandAcrossThenDown creates an "outputBand" wrapper per column-row
		// (columnNo==0). outputBand.Assign(dataBand) copies properties; then the Fill
		// is overridden to transparent and Border to empty. The wrapper is rendered
		// BEFORE the individual column bands (via ShowBand(outputBand, false)), so its
		// background div appears first in the HTML output.
		// C# ref: ReportEngine.DataBands.cs lines 244-261 (outputBand setup) and 290-294
		//         (ShowBand(outputBand, false) when all columns are filled or last row).
		if cs.colIdx == 0 {
			wrapper := &preview.PreparedBand{
				Name:          bb.Name(),
				Left:          0,
				Top:           cs.rowY,
				Height:        height,
				Width:         cs.colWidth,
				NotExportable: !bb.Exportable(),
				// Transparent fill + no border: mirrors outputBand.Fill=new SolidFill()
				// and outputBand.Border=new Border() after Assign(dataBand).
				FillColor: color.RGBA{R: 0, G: 0, B: 0, A: 0},
			}
			_ = e.preparedPages.AddBand(wrapper)
		}

		pb := &preview.PreparedBand{
			Name:          bb.Name(),
			Left:          xOffset,
			Top:           cs.rowY,
			Height:        height,
			Width:         cs.colWidth,
			NotExportable: !bb.Exportable(),
		}
		// Populate fill/border for band background rendering.
		// Mirrors C# RenderBandAcrossThenDown → outputBand copies DataBand properties.
		populateBandProps(bb, pb)
		// Restore Width/Left after populateBandProps: showDataBandBody calls
		// db.SetWidth(ActualWidth()) which may have set the band width to 0 when
		// Columns.Width is unset. The column width is cs.colWidth (from db.Width()
		// before the SetWidth call), not bb.Width() (which may now be 0).
		// C# ref: RenderBandAcrossThenDown uses dataBand.Width directly as colWidth.
		pb.Width = cs.colWidth
		pb.Left = xOffset
		// Populate objects, then shift each object's Left by the column X offset.
		e.populateBandObjects(bb, pb)
		for i := range pb.Objects {
			pb.Objects[i].Left += xOffset
		}
		if e.canPrintHere(bb, false) {
			_ = e.preparedPages.AddBand(pb)
		}
	}

	// Advance to the next column. When all columns are filled, advance Y.
	cs.colIdx++
	if cs.colIdx >= cs.colCount {
		// All columns in this row are filled — advance the vertical cursor.
		e.AdvanceY(cs.rowHeight)
		cs.rowY = e.curY
		cs.colIdx = 0
		cs.rowHeight = 0
	}

	// Fire events after placing the band.
	bb.FireAfterLayout()
	bb.FireAfterPrint()
	e.processTotals(bb, true)
}

// flushColumnRow flushes any partially-filled column row at the end of iteration.
// If colIdx > 0, some columns were filled but the row was not complete; we
// advance curY by the recorded rowHeight.
func (e *ReportEngine) flushColumnRow(cs *dataBandColumnState) {
	if cs == nil || cs.colIdx == 0 {
		return
	}
	e.AdvanceY(cs.rowHeight)
	cs.rowY = e.curY
	cs.colIdx = 0
	cs.rowHeight = 0
}

// rowPositioner is a local interface for data sources that support direct row positioning.
type rowPositioner interface{ SetCurrentRowNo(int) }

// colPosition returns the X offset for column colIdx out of colCount total columns,
// using the pre-computed positions slice. When Config.RightToLeft is enabled the
// column order is reversed (mirrors C# ReportEngine.DataBands.cs lines 263/342/375/422).
func colPosition(colIdx, colCount int, positions []float32) float32 {
	idx := colIdx
	if utils.DefaultConfig.GetRightToLeft() {
		idx = colCount - colIdx - 1
	}
	if idx < len(positions) {
		return positions[idx]
	}
	// Fallback: equal-width columns (positions slice shorter than expected).
	if len(positions) > 0 {
		w := positions[0]
		if len(positions) > 1 {
			w = positions[1] - positions[0]
		}
		return float32(idx) * w
	}
	return 0
}

// renderDownThenAcross renders a multi-column DataBand with DownThenAcross layout.
// Each column is filled top-to-bottom before moving to the next column.
//
// Mirrors C# RenderBandDownThenAcross (ReportEngine.DataBands.cs lines 301-457):
//   - Pre-computes heights for all rows.
//   - Determines rowsPerColumn = ceil(rowCount / colCount), bounded by MinRowCount.
//   - If max column height > FreeSpace: renders rows page-by-page with column/page breaks.
//   - Else: renders all rows in columns, advancing X each rowsPerColumn rows.
func (e *ReportEngine) renderDownThenAcross(db *band.DataBand, rowCount int) {
	ds := db.DataSourceRef()
	cols := db.Columns()
	colCount := cols.Count()
	positions := cols.Positions()

	// Get the current data source row as the starting row index.
	saveRow := 0
	if fullDS, ok := ds.(data.DataSource); ok {
		saveRow = fullDS.CurrentRowNo()
	}

	// Step 1: Pre-compute heights for all rows (C# lines 223-227).
	heights := make([]float32, rowCount)
	for i := 0; i < rowCount && !e.stopped(); i++ {
		if rp, ok := ds.(rowPositioner); ok {
			rp.SetCurrentRowNo(saveRow + i)
		}
		if fullDS, ok := ds.(data.DataSource); ok && e.report != nil {
			e.report.SetCalcContext(fullDS)
		}
		heights[i] = e.CalcBandHeight(&db.BandBase)
	}
	// Restore to start row.
	if rp, ok := ds.(rowPositioner); ok {
		rp.SetCurrentRowNo(saveRow)
	}

	// Step 2: Determine rows per column (C# lines 307-309).
	rowsPerColumn := (rowCount + colCount - 1) / colCount // ceil division
	if cols.MinRowCount > 0 && rowsPerColumn < cols.MinRowCount {
		rowsPerColumn = cols.MinRowCount
	}

	// Step 3: Compute max column height (C# lines 312-327).
	maxHeight := float32(0)
	for col := 0; col < colCount; col++ {
		var colH float32
		for row := 0; row < rowsPerColumn; row++ {
			rowIdx := row + col*rowsPerColumn
			if rowIdx >= rowCount {
				break
			}
			colH += heights[rowIdx]
		}
		if colH > maxHeight {
			maxHeight = colH
		}
	}

	saveCurX := e.curX
	startColumnY := e.curY
	colIdx := 0

	if maxHeight > e.FreeSpace() {
		// Not enough space: render rows down-then-across with column/page breaks.
		// Mirrors C# lines 338-390.
		for i := 0; i < rowCount && !e.stopped(); i++ {
			if rp, ok := ds.(rowPositioner); ok {
				rp.SetCurrentRowNo(saveRow + i)
			}
			if fullDS, ok := ds.(data.DataSource); ok && e.report != nil {
				e.report.SetCalcContext(fullDS)
			}

			// Set column X position (reversed when Config.RightToLeft).
			// C# ref: ReportEngine.DataBands.cs line 342/375.
			e.curX = colPosition(colIdx, colCount, positions) + saveCurX

			// Check if this row fits in the remaining space.
			if heights[i] > e.FreeSpace() && i != 0 {
				colIdx++
				if colIdx >= colCount {
					// No more columns: start a new page and render remaining rows.
					colIdx = 0
					e.curX = saveCurX
					e.startNewPage()
					startColumnY = e.curY
					// Render remaining rows via recursion (C# calls this method again).
					if rp, ok := ds.(rowPositioner); ok {
						rp.SetCurrentRowNo(saveRow + i)
					}
					e.renderDownThenAcross(db, rowCount-i)
					// Position DS past all rows (C# line 455).
					if rp, ok := ds.(rowPositioner); ok {
						rp.SetCurrentRowNo(saveRow + rowCount)
					}
					e.curX = saveCurX
					return
				}
				// Advance to the next column, reset Y.
				e.curY = startColumnY
				i-- // retry the same row in the new column
				continue
			}

			e.ShowFullBand(&db.BandBase)
			e.popOutlines(e.openedOutlines)
			if i < rowCount-1 {
				e.nextRow(db, db.RowNo()+1)
			}
		}
	} else {
		// Enough space: render all rows in proper column order (C# lines 393-453).
		maxY := e.curY
		rowNo := 0

		for i := 0; i < rowCount && !e.stopped(); i++ {
			if rp, ok := ds.(rowPositioner); ok {
				rp.SetCurrentRowNo(saveRow + i)
			}
			if fullDS, ok := ds.(data.DataSource); ok && e.report != nil {
				e.report.SetCalcContext(fullDS)
			}

			// Set column X position (reversed when Config.RightToLeft).
			// C# ref: ReportEngine.DataBands.cs line 422.
			e.curX = colPosition(colIdx, colCount, positions) + saveCurX

			e.ShowFullBand(&db.BandBase)
			e.popOutlines(e.openedOutlines)
			if e.curY > maxY {
				maxY = e.curY
			}

			if i < rowCount-1 {
				e.nextRow(db, db.RowNo()+1)
			}
			rowNo++

			// When we've filled rowsPerColumn rows, advance to the next column.
			if rowNo >= rowsPerColumn {
				colIdx++
				rowNo = 0
				e.curY = startColumnY
			}
		}

		e.curX = saveCurX
		e.curY = maxY
	}

	// Position DS past all rows (C# line 455).
	if rp, ok := ds.(rowPositioner); ok {
		rp.SetCurrentRowNo(saveRow + rowCount)
	}
}
