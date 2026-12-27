package svg_test

import (
	"encoding/base64"
	"image/color"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/style"
)

func TestSVG_Fills(t *testing.T) {
	css := "background: url('data:image/Png;base64," + base64.StdEncoding.EncodeToString(makePNG(60, 20)) + "') no-repeat !important;"
	want := `<svg x="10.00" y="0.00" width="40.00" height="20.00"><image width="60" height="20" href="data:image/png;base64,`
	for _, kind := range []preview.ObjectType{preview.ObjectTypeText, preview.ObjectTypePicture, preview.ObjectTypeBandBackground} {
		obj := preview.PreparedObject{Kind: kind, BlobIdx: -1, Left: 10, Width: 40, Height: 20, BackgroundCSS: css}
		if out := exportSVG(t, buildPageWithObjects([]preview.PreparedObject{obj})); !strings.Contains(out, want) {
			t.Errorf("kind %d: fill picture is not drawn:\n%s", kind, out)
		}
	}
	pp := preview.New()
	pp.AddPage(100, 100, 1)
	_ = pp.AddBand(&preview.PreparedBand{Left: 10, Width: 40, Height: 20, BackgroundCSS: css, FillColor: color.RGBA{G: 255, A: 255}})
	if out := exportSVG(t, pp); !strings.Contains(out, want) || !strings.Contains(out, `height="20.00" fill="#00FF00"`) {
		t.Errorf("band background is not drawn:\n%s", out)
	}

	shape := preview.PreparedObject{Kind: preview.ObjectTypeShape, ShapeKind: 2, Width: 40, Height: 20,
		PolyFill: &style.LinearGradientFill{StartColor: color.RGBA{R: 255, A: 255}, EndColor: color.RGBA{B: 255, A: 255}}}
	if out := exportSVG(t, buildPageWithObjects([]preview.PreparedObject{shape})); !strings.Contains(out, `<pattern id="fill1"`) || !strings.Contains(out, `fill="url(#fill1)"`) {
		t.Errorf("gradient of a shape is not drawn:\n%s", out)
	}
}

func TestSVG_NoOutline(t *testing.T) {
	obj := preview.PreparedObject{Kind: preview.ObjectTypeShape, Width: 40, Height: 20, NoOutline: true}
	if out := exportSVG(t, buildPageWithObjects([]preview.PreparedObject{obj})); strings.Contains(out, "stroke") {
		t.Errorf("container without border has an outline:\n%s", out)
	}
}
