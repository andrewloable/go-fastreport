package image_test

import (
	"image/color"
	"testing"

	"github.com/andrewloable/go-fastreport/preview"
)

func TestShape_NoOutline(t *testing.T) {
	for noOutline, want := range map[bool]color.RGBA{true: {R: 255, G: 255, B: 255, A: 255}, false: {A: 255}} {
		img := renderBandPNG(t, &preview.PreparedBand{Height: 50, Width: 50, Objects: []preview.PreparedObject{
			{Kind: preview.ObjectTypeShape, Left: 10, Top: 10, Width: 20, Height: 20, NoOutline: noOutline},
		}})
		if got := color.RGBAModel.Convert(img.At(10, 15)); got != want {
			t.Errorf("NoOutline=%v: edge pixel %v, want %v", noOutline, got, want)
		}
	}
}
