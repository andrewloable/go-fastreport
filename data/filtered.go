package data

import "fmt"

// filterKey pairs a child column name with the parent value it must equal.
type filterKey struct {
	column string
	value  any
}

// FilteredDataSource wraps a DataSource and iterates only those rows whose
// specified columns equal specified parent values. It is used by the engine
// to implement master-detail relation filtering: before rendering each parent
// row, the engine creates (or updates) a FilteredDataSource for each child
// DataBand so that the child only sees rows whose join-key columns match the
// current parent row values.
type FilteredDataSource struct {
	inner  DataSource
	keys   []filterKey
	match  func() (bool, error) // optional extra test of inner's current row
	rows   []int                // indices into inner's rows that pass the filter
	cursor int                  // position in rows slice
}

// NewFilteredDataSource creates a FilteredDataSource wrapping inner.
// keys maps child column names → required values (equality check).
//
// The constructor calls inner.First() internally to scan all rows, so inner
// must already be initialized and positioned at start (or First() called).
func NewFilteredDataSource(inner DataSource, childColumns, parentValues []string) (*FilteredDataSource, error) {
	f := &FilteredDataSource{
		inner:  inner,
		cursor: -1,
	}
	for i, col := range childColumns {
		var val any
		if i < len(parentValues) {
			val = parentValues[i]
		}
		f.keys = append(f.keys, filterKey{column: col, value: val})
	}
	if err := f.rebuildIndex(); err != nil {
		return nil, err
	}
	return f, nil
}

// NewFilteredDataSourceFunc creates a FilteredDataSource with the rows of inner
// for which match returns true. match is called with inner positioned on the
// row to test; an error from it is returned.
func NewFilteredDataSourceFunc(inner DataSource, match func() (bool, error)) (*FilteredDataSource, error) {
	f := &FilteredDataSource{inner: inner, match: match, cursor: -1}
	if err := f.rebuildIndex(); err != nil {
		return nil, err
	}
	return f, nil
}

// rebuildIndex scans all rows of inner and records indices of matching rows.
func (f *FilteredDataSource) rebuildIndex() error {
	f.rows = f.rows[:0]
	f.cursor = -1

	if err := f.inner.First(); err != nil {
		// Empty data source — no rows.
		return nil
	}

	for !f.inner.EOF() {
		rowNo := f.inner.CurrentRowNo()
		ok, err := f.rowMatches()
		if err != nil {
			return err
		}
		if ok {
			f.rows = append(f.rows, rowNo)
		}
		if err := f.inner.Next(); err != nil {
			break
		}
	}
	return nil
}

// rowMatches returns true when the current inner row satisfies all key filters.
func (f *FilteredDataSource) rowMatches() (bool, error) {
	for _, k := range f.keys {
		val, err := f.inner.GetValue(k.column)
		if err != nil {
			return false, nil
		}
		// Compare as strings for simplicity (covers int/float cases too).
		if fmt.Sprint(val) != fmt.Sprint(k.value) {
			return false, nil
		}
	}
	if f.match != nil {
		return f.match()
	}
	return true, nil
}

// seekInner positions inner at the row index stored in f.rows[f.cursor].
func (f *FilteredDataSource) seekInner() error {
	if f.cursor < 0 || f.cursor >= len(f.rows) {
		return nil
	}
	target := f.rows[f.cursor]
	if cur := f.inner.CurrentRowNo(); cur < 0 || cur > target {
		if err := f.inner.First(); err != nil {
			return err
		}
	}
	for f.inner.CurrentRowNo() < target {
		if err := f.inner.Next(); err != nil {
			return err
		}
	}
	return nil
}

// ── DataSource interface ───────────────────────────────────────────────────────

// Inner returns the underlying (unfiltered) DataSource that this
// FilteredDataSource wraps. Used by relation-matching code to unwrap the
// filter layer when comparing data source pointers.
func (f *FilteredDataSource) Inner() DataSource { return f.inner }

// Name delegates to inner.
func (f *FilteredDataSource) Name() string { return f.inner.Name() }

// Alias delegates to inner.
func (f *FilteredDataSource) Alias() string { return f.inner.Alias() }

// Init is a no-op for FilteredDataSource since the index is built at
// construction time. Calling inner.Init() would reset the inner source
// and lose the cursor position needed for row-level access.
func (f *FilteredDataSource) Init() error { return nil }

// First positions at the first matching row.
func (f *FilteredDataSource) First() error {
	if len(f.rows) == 0 {
		f.cursor = 0
		return ErrEOF
	}
	f.cursor = 0
	return f.seekInner()
}

// Next advances to the next matching row.
func (f *FilteredDataSource) Next() error {
	f.cursor++
	if f.cursor >= len(f.rows) {
		return ErrEOF
	}
	return f.seekInner()
}

// Prior moves the cursor one matching row backwards.
func (f *FilteredDataSource) Prior() { f.SetCurrentRowNo(f.cursor - 1) }

// SetCurrentRowNo positions the cursor on the given matching row (0-based).
func (f *FilteredDataSource) SetCurrentRowNo(n int) {
	f.cursor = n
	_ = f.seekInner()
}

// EOF returns true when all matching rows have been consumed.
func (f *FilteredDataSource) EOF() bool { return f.cursor >= len(f.rows) }

// RowCount returns the number of rows that pass the filter.
func (f *FilteredDataSource) RowCount() int { return len(f.rows) }

// CurrentRowNo returns the cursor position within the filtered rows (0-based).
func (f *FilteredDataSource) CurrentRowNo() int { return f.cursor }

// GetValue delegates to inner for the current row.
func (f *FilteredDataSource) GetValue(column string) (any, error) {
	return f.inner.GetValue(column)
}

// Columns returns the column list from inner if it exposes one.
func (f *FilteredDataSource) Columns() []Column {
	type hasColumns interface{ Columns() []Column }
	if c, ok := f.inner.(hasColumns); ok {
		return c.Columns()
	}
	return nil
}

// Close delegates to inner.
func (f *FilteredDataSource) Close() error { return f.inner.Close() }

// SortRows delegates sorting to the inner data source (if it implements
// Sortable) and then rebuilds the filtered row index. This ensures that
// child DataBand sort specs are applied even when the data source is
// wrapped in a relation filter.
// C# equivalent: DataSource.Init(relation, filter, sort) applies sort
// before relation filtering; the end result is the same.
func (f *FilteredDataSource) SortRows(specs []SortSpec) {
	if inner, ok := f.inner.(Sortable); ok {
		inner.SortRows(specs)
		_ = f.rebuildIndex()
	}
}

// ExprSortRows delegates expression-based sorting to the inner data source and
// rebuilds the filtered row index afterward.
func (f *FilteredDataSource) ExprSortRows(keyFn func(row map[string]any) any, descending bool) {
	if inner, ok := f.inner.(ExpressionSortable); ok {
		inner.ExprSortRows(keyFn, descending)
		_ = f.rebuildIndex()
	}
}

// MultiSortRows delegates multi-key sorting to the inner data source and
// rebuilds the filtered row index afterward.
func (f *FilteredDataSource) MultiSortRows(keys []SortKey) {
	if inner, ok := f.inner.(MultiSortable); ok {
		inner.MultiSortRows(keys)
		_ = f.rebuildIndex()
	}
}
