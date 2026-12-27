package image_test

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"testing"

	imgexport "github.com/andrewloable/go-fastreport/export/image"
	"github.com/andrewloable/go-fastreport/preview"
)

// fillCSS returns the CSS that the engine writes for a gradient, glass or
// texture fill: here red above blue.
func fillCSS(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{R: 255, A: 255}
			if y >= h/2 {
				c = color.RGBA{B: 255, A: 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return "background: url('data:image/Png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()) + "') no-repeat !important;-webkit-print-color-adjust:exact;"
}

func TestBackgroundImageFill(t *testing.T) {
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	red, blue := color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}
	css := fillCSS(t, 40, 20)
	for name, band := range map[string]*preview.PreparedBand{
		"object":  {Top: 10, Height: 20, Width: 100, Objects: []preview.PreparedObject{{Left: 10, Width: 40, Height: 20, BackgroundCSS: css}}},
		"band":    {Top: 10, Height: 20, Left: 10, Width: 40, BackgroundCSS: css},
		"cropped": {Top: 10, Height: 40, Left: 10, Width: 40, BackgroundHeight: 20, BackgroundCSS: fillCSS(t, 60, 20)},
	} {
		for _, scale := range []int{1, 2} {
			pp := preview.New()
			pp.AddPage(100, 100, 1)
			_ = pp.AddBand(band)
			exp := imgexport.NewExporter()
			exp.Format = imgexport.ImageFormatPNG
			exp.Scale = float64(scale)
			var buf bytes.Buffer
			if err := exp.Export(pp, &buf); err != nil {
				t.Fatal(err)
			}
			img, err := png.Decode(&buf)
			if err != nil {
				t.Fatal(err)
			}
			for p, want := range map[image.Point]color.RGBA{
				{X: 9, Y: 15}: white, {X: 11, Y: 11}: red, {X: 48, Y: 15}: red, {X: 30, Y: 27}: blue, {X: 51, Y: 15}: white, {X: 30, Y: 31}: white,
			} {
				if got := color.RGBAModel.Convert(img.At(p.X*scale, p.Y*scale)); got != want {
					t.Errorf("%s, scale %d: pixel %v = %v, want %v", name, scale, p, got, want)
				}
			}
		}
	}
}

func TestBackgroundImageFill_Broken(t *testing.T) {
	for _, css := range []string{"color:red", "background: url('data:image/Png;base64,%%%')", "background: url('data:image/Png;base64,AAAA')"} {
		renderBandPNG(t, &preview.PreparedBand{Height: 10, Width: 10, BackgroundCSS: css}) // must not panic
	}
}
