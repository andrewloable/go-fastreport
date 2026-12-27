package export_test

import (
	"bytes"
	"slices"
	"testing"

	"github.com/andrewloable/go-fastreport/export"
	"github.com/andrewloable/go-fastreport/preview"
)

type objectRecorder struct {
	export.NoopExporter
	names []string
}

func (r *objectRecorder) ExportBand(b *preview.PreparedBand) error {
	for _, o := range b.Objects {
		r.names = append(r.names, o.Name)
	}
	return nil
}

func TestExport_SkipsNotExportableObjects(t *testing.T) {
	band := &preview.PreparedBand{Name: "B", Height: 20, Objects: []preview.PreparedObject{
		{Name: "a"}, {Name: "secret", NotExportable: true}, {Name: "b"},
	}}
	pp := preview.New()
	pp.AddPage(100, 100, 1)
	if err := pp.AddBand(band); err != nil {
		t.Fatal(err)
	}
	base := export.NewExportBase()
	rec := &objectRecorder{}
	if err := base.Export(pp, &bytes.Buffer{}, rec); err != nil {
		t.Fatal(err)
	}
	if want := []string{"a", "b"}; !slices.Equal(rec.names, want) {
		t.Errorf("exported %v, want %v", rec.names, want)
	}
	if got := pp.GetPage(0).Bands[0].Objects; len(got) != 3 || got[1].Name != "secret" || got[2].Name != "b" {
		t.Errorf("the prepared band was modified: %v", got)
	}
}
