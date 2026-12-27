package image_test

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"testing"

	"golang.org/x/image/tiff"

	imgexport "github.com/andrewloable/go-fastreport/export/image"
	"github.com/andrewloable/go-fastreport/preview"
)

// The stream is one TIFF: every page is reachable through the IFD chain.
func TestImageExport_MultiFrameTIFF_OneFile(t *testing.T) {
	grays := []uint8{0, 255, 0}
	for _, mono := range []bool{false, true} {
		pp := preview.New()
		for i, g := range grays {
			// Odd sizes: the pixel data may have an odd length.
			pp.AddPage(float32(31+2*i), 21, i+1)
			_ = pp.AddBand(&preview.PreparedBand{Name: "B", Height: 21, FillColor: color.RGBA{R: g, G: g, B: g, A: 255}})
		}
		exp := imgexport.NewExporter()
		exp.Format = imgexport.ImageFormatTIFF
		exp.MultiFrameTiff = true
		exp.MonochromeTiff = mono
		var buf bytes.Buffer
		if err := exp.Export(pp, &buf); err != nil {
			t.Fatal(err)
		}

		data, le := buf.Bytes(), binary.LittleEndian
		if n := bytes.Count(data, []byte("II*\x00")); n != 1 {
			t.Errorf("mono %v: %d TIFF headers, want 1", mono, n)
		}
		page := 0
		for ifd := le.Uint32(data[4:]); ifd != 0 && page <= len(grays); page++ {
			if ifd%2 != 0 {
				t.Errorf("mono %v page %d: IFD at odd offset %d", mono, page, ifd)
			}
			// The decoder reads the first IFD only: point the header to this one.
			one := bytes.Clone(data)
			le.PutUint32(one[4:], ifd)
			img, err := tiff.Decode(bytes.NewReader(one))
			if err != nil {
				t.Fatalf("mono %v page %d: %v", mono, page, err)
			}
			if page < len(grays) {
				if got, want := img.Bounds().Dx(), 31+2*page; got != want {
					t.Errorf("mono %v page %d: width %d, want %d", mono, page, got, want)
				}
				if r, _, _, _ := img.At(5, 5).RGBA(); uint8(r>>8) != grays[page] {
					t.Errorf("mono %v page %d: gray %d, want %d", mono, page, r>>8, grays[page])
				}
			}
			ifd = le.Uint32(data[int(ifd)+2+12*int(le.Uint16(data[ifd:])):])
		}
		if page != len(grays) {
			t.Errorf("mono %v: %d pages in the IFD chain, want %d", mono, page, len(grays))
		}
	}
}
