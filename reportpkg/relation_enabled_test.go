package reportpkg_test

import (
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/data"
	"github.com/andrewloable/go-fastreport/reportpkg"
)

// Enabled is true when the attribute is missing, and survives a save.
func TestRelationEnabled_Roundtrip(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		r := reportpkg.NewReport()
		r.Dictionary().AddRelation(&data.Relation{Name: "R", Enabled: enabled, ParentSourceName: "A", ChildSourceName: "B"})
		frx, err := r.SaveToString()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(frx, "Enabled") == enabled {
			t.Errorf("enabled %v: saved as %s", enabled, frx)
		}
		r2 := reportpkg.NewReport()
		if err := r2.LoadFromString(frx); err != nil {
			t.Fatal(err)
		}
		if got := r2.Dictionary().Relations()[0].Enabled; got != enabled {
			t.Errorf("Enabled = %v after a round trip, want %v", got, enabled)
		}
	}
}
