package image_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	imgexport "github.com/andrewloable/go-fastreport/export/image"
	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/style"
)

func renderBandPNG(t *testing.T, b *preview.PreparedBand) image.Image {
	t.Helper()
	pp := preview.New()
	pp.AddPage(100, 100, 1)
	_ = pp.AddBand(b)
	exp := imgexport.NewExporter()
	exp.Format = imgexport.ImageFormatPNG
	var buf bytes.Buffer
	if err := exp.Export(pp, &buf); err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestExportBand_Background(t *testing.T) {
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	red := color.RGBA{R: 255, A: 255}
	blue := color.RGBA{B: 255, A: 255}
	border := *style.NewBorder()
	border.VisibleLines = style.BorderLinesAll
	border.SetColor(blue)

	for name, tc := range map[string]struct {
		band preview.PreparedBand
		want map[image.Point]color.RGBA
	}{
		"empty": {
			preview.PreparedBand{Top: 10, Height: 40, Width: 100},
			map[image.Point]color.RGBA{{X: 0, Y: 10}: white, {X: 50, Y: 30}: white, {X: 99, Y: 49}: white},
		},
		"fill": {
			preview.PreparedBand{Left: 20, Top: 10, Height: 40, Width: 50, FillColor: red},
			map[image.Point]color.RGBA{
				{X: 19, Y: 30}: white, {X: 20, Y: 10}: red, {X: 69, Y: 49}: red, {X: 70, Y: 30}: white, {X: 30, Y: 50}: white,
			},
		},
		"border": {
			preview.PreparedBand{Left: 20, Top: 10, Height: 40, Width: 50, Border: border},
			map[image.Point]color.RGBA{{X: 20, Y: 30}: blue, {X: 69, Y: 30}: blue, {X: 40, Y: 49}: blue, {X: 40, Y: 30}: white},
		},
		"background height": {
			preview.PreparedBand{Height: 40, Width: 50, BackgroundHeight: 10, FillColor: red},
			map[image.Point]color.RGBA{{X: 5, Y: 9}: red, {X: 5, Y: 10}: white},
		},
		"no background": {
			preview.PreparedBand{Height: 40, Width: 50, NoBackground: true, FillColor: red, Border: border},
			map[image.Point]color.RGBA{{X: 0, Y: 0}: white, {X: 5, Y: 10}: white},
		},
		"band merged from a subreport": {
			preview.PreparedBand{Height: 40, Width: 50, Objects: []preview.PreparedObject{
				{Kind: preview.ObjectTypeBandBackground, Left: 10, Width: 20, Height: 20, FillColor: red},
			}},
			map[image.Point]color.RGBA{{X: 5, Y: 5}: white, {X: 15, Y: 5}: red},
		},
	} {
		img := renderBandPNG(t, &tc.band)
		for p, want := range tc.want {
			if got := color.RGBAModel.Convert(img.At(p.X, p.Y)); got != want {
				t.Errorf("%s: pixel %v = %v, want %v", name, p, got, want)
			}
		}
	}
}
