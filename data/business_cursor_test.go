package data_test

import (
	"testing"

	"github.com/andrewloable/go-fastreport/data"
)

type cursorRow struct {
	Region string
	Name   string
	Amount float64
}

func newCursorDS(t *testing.T, rows []cursorRow) *data.BusinessObjectDataSource {
	t.Helper()
	ds := data.NewBusinessObjectDataSource("Orders", rows)
	if err := ds.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	return ds
}

// The report engine seeks to the first row of each group via SetCurrentRowNo
// and steps back at footers via Prior (engine/groups.go). A data source missing
// either renders only the first group of a grouped report.
func TestBusinessObjectDataSource_CursorSeek(t *testing.T) {
	ds := newCursorDS(t, []cursorRow{
		{"East", "Alice", 99.9},
		{"East", "Bob", 50},
		{"West", "Carol", 12.34},
	})

	ds.SetCurrentRowNo(2)
	if got := ds.CurrentRowNo(); got != 2 {
		t.Fatalf("CurrentRowNo after seek = %d, want 2", got)
	}
	v, err := ds.GetValue("Name")
	if err != nil || v != "Carol" {
		t.Fatalf("GetValue after seek = %v (%v), want Carol", v, err)
	}

	ds.Prior()
	if got := ds.CurrentRowNo(); got != 1 {
		t.Fatalf("CurrentRowNo after Prior = %d, want 1", got)
	}
	if v, _ := ds.GetValue("Name"); v != "Bob" {
		t.Fatalf("GetValue after Prior = %v, want Bob", v)
	}
}

func TestBusinessObjectDataSource_MultiSortRows(t *testing.T) {
	ds := newCursorDS(t, []cursorRow{
		{"West", "Carol", 12.34},
		{"East", "Bob", 50},
		{"West", "Alice", 99.9},
		{"East", "Dan", 7},
	})

	ds.MultiSortRows([]data.SortKey{
		{Column: "Region"},
		{Column: "Amount", Descending: true},
	})

	want := []string{"Bob", "Dan", "Alice", "Carol"}
	if err := ds.First(); err != nil {
		t.Fatalf("First: %v", err)
	}
	for i, w := range want {
		got, err := ds.GetValue("Name")
		if err != nil {
			t.Fatalf("row %d: %v", i, err)
		}
		if got != w {
			t.Errorf("row %d = %v, want %v", i, got, w)
		}
		if err := ds.Next(); err != nil && i != len(want)-1 {
			t.Fatalf("row %d Next: %v", i, err)
		}
	}
}
