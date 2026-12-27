package engine

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/data"
)

// isHierarchical mirrors C# DataBand.IsHierarchical.
func isHierarchical(db *band.DataBand) bool {
	return db.IDColumn() != "" && db.ParentIDColumn() != ""
}

// hierarchyItem is a data row with the rows below it.
type hierarchyItem struct {
	rowNo int
	items []*hierarchyItem
	shown bool // repeated ids can form a cycle
}

// makeHierarchy reads rowCount rows from the current one and returns the rows
// that have no parent among them. C# ref: ReportEngine.DataBands.cs MakeHierarchy.
func (e *ReportEngine) makeHierarchy(db *band.DataBand, ds data.DataSource, rowCount int) []*hierarchyItem {
	// The columns are qualified with the data source, "Employees.EmployeeID".
	column := func(name string) string {
		if _, col, ok := strings.Cut(name, "."); ok {
			return col
		}
		return name
	}
	value := func(col string) string {
		if v, _ := ds.GetValue(col); v != nil {
			return fmt.Sprint(v)
		}
		return ""
	}
	idCol, parentCol := column(db.IDColumn()), column(db.ParentIDColumn())

	var rows []*hierarchyItem
	ids := map[string][]*hierarchyItem{}
	children := map[string][]*hierarchyItem{}
	var parents []string // the keys of children in order of appearance
	for i := 0; i < rowCount && !ds.EOF() && !e.stopped(); i++ {
		item := &hierarchyItem{rowNo: ds.CurrentRowNo()}
		id, parent := value(idCol), value(parentCol)
		if parent == id {
			parent = "" // C#: avoid wrong behavior if wrong data specified
		}
		rows = append(rows, item)
		ids[id] = append(ids[id], item)
		if children[parent] == nil {
			parents = append(parents, parent)
		}
		children[parent] = append(children[parent], item)
		if ds.Next() != nil {
			break
		}
	}

	var roots []*hierarchyItem
	for _, parent := range parents {
		if parent == "" || ids[parent] == nil {
			roots = append(roots, children[parent]...)
			continue
		}
		for _, item := range ids[parent] {
			item.items = children[parent]
		}
	}
	return roots
}

// showHierarchy prints rowCount rows of db as a tree and leaves the data source
// behind them. C# ref: ReportEngine.DataBands.cs ShowHierarchy.
func (e *ReportEngine) showHierarchy(db *band.DataBand, rowCount int) error {
	ds, ok := db.DataSourceRef().(data.DataSource)
	if !ok {
		return nil
	}
	start := ds.CurrentRowNo()
	roots := e.makeHierarchy(db, ds, rowCount)
	if err := e.showHierarchyLevel(db, ds, roots, 1, ""); err != nil {
		return err
	}
	// C# stays on the row printed last. The group footer and the bands after this
	// one go back one row from here to print the last row of the block.
	return seekDataRow(ds, start+rowCount)
}

func (e *ReportEngine) showHierarchyLevel(db *band.DataBand, ds data.DataSource, items []*hierarchyItem, level int, prefix string) error {
	if len(items) == 0 || e.stopped() {
		return nil
	}
	saveLevel, saveIndent, saveRowNo := e.hierarchyLevel, e.hierarchyIndent, e.hierarchyRowNo
	defer func() {
		e.hierarchyIndent = saveIndent
		e.setHierarchy(saveLevel, saveRowNo)
	}()
	e.hierarchyIndent = db.Indent() * float32(level-1)
	e.setHierarchy(level, e.hierarchyRowNo)

	if hdr := db.Header(); hdr != nil {
		e.ShowFullBand(&hdr.BandBase)
	}

	for i, item := range items {
		if item.shown {
			continue
		}
		item.shown = true
		rowNo := prefix + strconv.Itoa(i+1)
		if err := seekDataRow(ds, item.rowNo); err != nil {
			return err
		}
		e.nextRow(db, i+1)
		if e.report != nil {
			e.report.SetCalcContext(ds)
		}
		e.setHierarchy(level, rowNo)

		// Only data bands start a new page before their row, as in RunDataBandFull.
		if db.StartNewPage() && db.FlagUseStartNewPage && db.RowNo() > 1 {
			e.startNewPageForCurrent()
		}
		e.ShowFullBand(&db.BandBase)
		outlines := e.openedOutlines

		subBands := dataBandSubBands(db)
		restore := e.applyRelationFilters(db, subBands)
		err := e.runBands(subBands)
		restore()
		if err == nil {
			err = e.showHierarchyLevel(db, ds, item.items, level+1, rowNo+".")
		}
		if err != nil {
			return err
		}

		e.popOutlines(outlines)
		if e.stopped() {
			break
		}
	}

	if ftr := db.Footer(); ftr != nil {
		if e.report != nil {
			e.report.SetCalcContext(ds) // sub-bands changed it
		}
		e.ShowFullBand(&ftr.BandBase)
	}
	return nil
}

// setHierarchy sets the current level and row number of a hierarchy and what
// expressions see of them, including the totals of that level.
func (e *ReportEngine) setHierarchy(level int, rowNo string) {
	levelChanged := level != e.hierarchyLevel
	e.hierarchyLevel = level
	e.hierarchyRowNo = rowNo
	if e.report == nil {
		return
	}
	if d := e.report.Dictionary(); d != nil {
		d.SetSystemVariable("HierarchyLevel", level)
		d.SetSystemVariable("HierarchyRow#", rowNo)
	}
	if levelChanged {
		for _, at := range e.aggregateTotals {
			if e.hierarchyTotals[at] != nil {
				e.syncTotal(at)
			}
		}
	}
}

// seekDataRow moves ds to row n, or behind its last row.
func seekDataRow(ds data.DataSource, n int) error {
	if p, ok := ds.(rowPositioner); ok {
		p.SetCurrentRowNo(n)
		return nil
	}
	if err := ds.First(); err != nil {
		return err
	}
	for i := 0; i < n && ds.Next() == nil; i++ {
	}
	return nil
}
