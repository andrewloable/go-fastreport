package engine_test

import (
	"image/color"
	"reflect"
	"testing"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/engine"
	"github.com/andrewloable/go-fastreport/object"
	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/report"
	"github.com/andrewloable/go-fastreport/reportpkg"
	"github.com/andrewloable/go-fastreport/style"
)

func TestPreparedObject_OutlineDashAndFill(t *testing.T) {
	gradient := &style.LinearGradientFill{StartColor: color.RGBA{R: 255, A: 255}, EndColor: color.RGBA{B: 255, A: 255}}
	shape := object.NewShapeObject()
	shape.SetDashPattern([]float32{2, 3})
	shape.SetFill(gradient)
	line := object.NewLineObject()
	line.SetDashPattern([]float32{4, 5})

	hdr := band.NewPageHeaderBand()
	hdr.SetVisible(true)
	hdr.SetHeight(60)
	for _, o := range []report.Base{shape, line, object.NewContainerObject(), object.NewAdvMatrixObject()} {
		g := o.(interface {
			SetWidth(float32)
			SetHeight(float32)
			SetVisible(bool)
		})
		g.SetWidth(40)
		g.SetHeight(20)
		g.SetVisible(true)
		hdr.Objects().Add(o)
	}
	pg := reportpkg.NewReportPage()
	pg.SetPageHeader(hdr)
	r := reportpkg.NewReport()
	r.AddPage(pg)
	e := engine.New(r)
	if err := e.Run(engine.DefaultRunOptions()); err != nil {
		t.Fatal(err)
	}
	var objs []preview.PreparedObject
	for _, b := range e.PreparedPages().GetPage(0).Bands {
		objs = append(objs, b.Objects...)
	}
	if len(objs) < 4 {
		t.Fatalf("%d objects, want 4", len(objs))
	}
	if objs[0].NoOutline || objs[1].NoOutline || !objs[2].NoOutline || !objs[3].NoOutline {
		t.Error("NoOutline must be set for the container and the matrix only")
	}
	if !reflect.DeepEqual(objs[0].DashPattern, []float32{2, 3}) || !reflect.DeepEqual(objs[1].DashPattern, []float32{4, 5}) {
		t.Errorf("dash patterns %v, %v", objs[0].DashPattern, objs[1].DashPattern)
	}
	if objs[0].PolyFill != style.Fill(gradient) {
		t.Errorf("fill of the shape is %v", objs[0].PolyFill)
	}
}

func TestInnerSubreport_KeepsBandGradient(t *testing.T) {
	r := reportpkg.NewReport()
	main, sub := reportpkg.NewReportPage(), reportpkg.NewReportPage()
	sub.SetName("Sub")
	r.AddPage(main)
	r.AddPage(sub)
	db := band.NewDataBand()
	db.SetName("SubBand")
	db.SetVisible(true)
	db.SetWidth(40)
	db.SetHeight(10)
	db.SetFill(&style.LinearGradientFill{StartColor: color.RGBA{R: 255, A: 255}, EndColor: color.RGBA{B: 255, A: 255}})
	sub.AddBand(db)

	sr := object.NewSubreportObject()
	sr.SetReportPageName("Sub")
	sr.SetPrintOnParent(true)
	sr.SetVisible(true)
	hdr := band.NewDataBand()
	hdr.SetName("Host")
	hdr.SetVisible(true)
	hdr.SetHeight(20)
	hdr.Objects().Add(sr)
	main.AddBand(hdr)

	e := engine.New(r)
	if err := e.Run(engine.DefaultRunOptions()); err != nil {
		t.Fatal(err)
	}
	for _, b := range e.PreparedPages().GetPage(0).Bands {
		for _, o := range b.Objects {
			if o.Kind == preview.ObjectTypeBandBackground && o.BackgroundCSS != "" {
				return
			}
		}
	}
	t.Error("the gradient of the subreport band is lost")
}
