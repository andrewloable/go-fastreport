package table

import (
	"github.com/andrewloable/go-fastreport/report"
	"github.com/andrewloable/go-fastreport/serial"
)

// readChildren keeps the attributes that obj did not read and reads its
// children. Other readers than serial.Reader, as used by tests, only get the
// children that DeserializeChild knows.
func readChildren(r report.Reader, obj report.Base) {
	if sr, ok := r.(*serial.Reader); ok {
		sr.KeepUnsupported(obj)
		sr.ReadChildren(obj)
		return
	}
	cd, ok := obj.(report.ChildDeserializer)
	if !ok {
		return
	}
	for {
		childType, more := r.NextChild()
		if !more {
			return
		}
		cd.DeserializeChild(childType, r)
		if r.FinishChild() != nil {
			return
		}
	}
}

// DeserializeChild handles table-level child elements during FRX deserialization.
// It intercepts TableColumn and TableRow children and appends them to the
// internal slices, preventing them from being added to an Objects() collection
// (which TableBase does not have).
func (t *TableBase) DeserializeChild(childType string, r report.Reader) bool {
	switch childType {
	case "TableColumn":
		col := NewTableColumn()
		_ = col.Deserialize(r)
		readChildren(r, col)
		t.columns = append(t.columns, col)
		return true
	case "TableRow":
		row := NewTableRow()
		_ = row.Deserialize(r)
		readChildren(r, row)
		t.rows = append(t.rows, row)
		return true
	}
	return false
}

// DeserializeChild reads the cells of the row.
func (r *TableRow) DeserializeChild(childType string, rd report.Reader) bool {
	if childType != "TableCell" {
		return false
	}
	cell := NewTableCell()
	_ = cell.Deserialize(rd)
	readChildren(rd, cell) // e.g. PictureObject
	r.AddCell(cell)
	return true
}
