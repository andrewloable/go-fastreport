package engine_test

import (
	"testing"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/data"
	"github.com/andrewloable/go-fastreport/reportpkg"
)

type sortRow struct{ A, B int }

// sortedOutput prints [S.A][S.B] for rows registered with RegisterData.
func sortedOutput(t *testing.T, filter string, rows []sortRow, sort ...band.SortSpec) string {
	t.Helper()
	ds := data.NewBusinessObjectDataSource("S", rows)
	if err := ds.Init(); err != nil {
		t.Fatal(err)
	}
	db := flowDataBand("D", "[S.A][S.B]", ds)
	db.SetFilter(filter)
	db.SetSort(sort)
	r := reportpkg.NewReport()
	r.Dictionary().AddDataSource(ds)
	pg := reportpkg.NewReportPage()
	pg.AddBand(db)
	r.AddPage(pg)
	return flowOutput(t, r)
}

var (
	sortA     = band.SortSpec{Expression: "[S.A]"}
	sortB     = band.SortSpec{Expression: "[S.B]"}
	sortADesc = band.SortSpec{Expression: "[S.A]", Order: band.SortOrderDescending}
)

func TestSetSort_RegisterData(t *testing.T) {
	rows := []sortRow{{3, 0}, {1, 0}, {2, 0}}
	if got := sortedOutput(t, "", rows, sortA); got != "10 20 30" {
		t.Errorf("printed %q", got)
	}
	if rows[0].A != 3 {
		t.Error("the caller's slice was reordered")
	}
}

func TestSetSort_RegisterDataDescending(t *testing.T) {
	if got := sortedOutput(t, "", []sortRow{{3, 0}, {1, 0}, {2, 0}}, sortADesc); got != "30 20 10" {
		t.Errorf("printed %q", got)
	}
}

func TestSetSort_RegisterDataTwoKeys(t *testing.T) {
	if got := sortedOutput(t, "", []sortRow{{2, 1}, {1, 9}, {1, 3}}, sortA, sortB); got != "13 19 21" {
		t.Errorf("printed %q", got)
	}
}

func TestSetSort_RegisterDataWithFilter(t *testing.T) {
	if got := sortedOutput(t, "[S.A] > 1", []sortRow{{3, 0}, {1, 0}, {2, 0}}, sortA); got != "20 30" {
		t.Errorf("printed %q", got)
	}
}
