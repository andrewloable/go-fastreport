package engine_test

import (
	"testing"

	"github.com/andrewloable/go-fastreport/matrix"
	"github.com/andrewloable/go-fastreport/table"
)

// A matrix is built from its template each time it is printed: for every row of
// its band and in both passes (C# keeps the result in a separate ResultTable).
func TestMatrix_PrintedTwice(t *testing.T) {
	for _, doublePass := range []bool{false, true} {
		a := flowDS(t, "A", "V", []any{1}, []any{2})
		b := flowDS(t, "B", "Name,N", []any{"b1", 1}, []any{"b2", 2})
		mx := matrix.New()
		mx.SetName("Mx")
		mx.SetWidth(100)
		mx.SetHeight(30)
		mx.DataSource = b
		row, col := matrix.NewHeaderDescriptor("[B.Name]"), matrix.NewHeaderDescriptor("[B.Name]")
		row.Totals, col.Totals = true, true
		mx.Data.AddRow(row)
		mx.Data.AddColumn(col)
		mx.Data.AddCell(matrix.NewCellDescriptor("[B.N]", matrix.AggregateFunctionSum))
		for i := 0; i < 3; i++ {
			mx.AddColumn(table.NewTableColumn())
		}
		for _, texts := range [][]string{{"corner", "[B.Name]", "Total"}, {"[B.Name]", "", ""}, {"Total", "", ""}} {
			r := table.NewTableRow()
			for _, text := range texts {
				c := table.NewTableCell()
				c.SetText(text)
				r.AddCell(c)
			}
			mx.AddRow(r)
		}
		db := flowDataBand("D", "[A.V]", a)
		db.SetHeight(30)
		db.Objects().Add(mx)
		r := flowReport(db, a, b)
		r.DoublePass = doublePass

		const printed = " corner b1 b2 Total b1 1 1 b2 2 2 Total 1 2 3"
		wantFlow(t, r, "1"+printed+" 2"+printed)
		if w, h, n := mx.Width(), mx.Height(), len(mx.Rows()); w != 100 || h != 30 || n != 3 {
			t.Errorf("the template changed: %v x %v, %d rows", w, h, n)
		}
	}
}
