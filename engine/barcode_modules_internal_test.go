package engine

// go-fastreport-xrhz7: extractBarcodeModules used to sample a barcode's
// raster image at 1 pixel per module. At small render sizes this biases the
// per-pixel luminance threshold heavily toward "dark" (confirmed empirically:
// PDF417 rendered at 15x15 came out ~100% dark, DataMatrix ~86%, Code128
// ~89%), which is what made small barcodes render as solid black rectangles
// in PDF output. barcodeModulesFor fixes this by (a) using each barcode
// type's true logical module grid via GetMatrix() when available, and
// (b) boosting the raster render resolution before sampling otherwise.

import (
	"image"
	"testing"

	"github.com/andrewloable/go-fastreport/barcode"
)

// pctDarkModules returns the percentage of true (dark) cells in a module matrix.
func pctDarkModules(t *testing.T, m [][]bool) float64 {
	t.Helper()
	total, dark := 0, 0
	for _, row := range m {
		for _, v := range row {
			total++
			if v {
				dark++
			}
		}
	}
	if total == 0 {
		t.Fatal("empty module matrix")
	}
	return 100 * float64(dark) / float64(total)
}

// go-fastreport-xrhz7: barcode types exposing GetMatrix() must produce an
// identical, resolution-independent module matrix regardless of the
// requested render size — the true logical grid, not a raster sample.
func TestBarcodeModulesFor_MatrixTypes_ResolutionIndependent(t *testing.T) {
	cases := []struct {
		name    string
		newFn   func() (barcode.BarcodeBase, error)
	}{
		{"QR", func() (barcode.BarcodeBase, error) {
			q := barcode.NewQRBarcode()
			return q, q.Encode("HELLO WORLD 1234567890 go-fastreport test payload")
		}},
		{"DataMatrix", func() (barcode.BarcodeBase, error) {
			d := barcode.NewDataMatrixBarcode()
			return d, d.Encode("HELLO WORLD 1234567890 go-fastreport test payload")
		}},
		{"Aztec", func() (barcode.BarcodeBase, error) {
			a := barcode.NewAztecBarcode()
			return a, a.Encode("HELLO WORLD 1234567890")
		}},
		{"PDF417", func() (barcode.BarcodeBase, error) {
			p := barcode.NewPDF417Barcode()
			return p, p.Encode("HELLO WORLD 1234567890 go-fastreport test payload")
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bc, err := tc.newFn()
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			r, ok := bc.(interface {
				Render(w, h int) (image.Image, error)
			})
			if !ok {
				t.Fatalf("%s does not implement Render", tc.name)
			}

			var results []float64
			for _, sz := range []int{15, 20, 80, 300} {
				img, err := r.Render(sz, sz)
				if err != nil {
					t.Fatalf("Render(%d,%d): %v", sz, sz, err)
				}
				mods := barcodeModulesFor(bc, img, sz, sz)
				pct := pctDarkModules(t, mods)
				if pct > 80 {
					t.Errorf("size=%d: %.1f%% dark modules — looks like a solid black rectangle bug", sz, pct)
				}
				results = append(results, pct)
			}
			for i := 1; i < len(results); i++ {
				if results[i] != results[0] {
					t.Errorf("dark%% varied by render size (not resolution-independent): %v", results)
					break
				}
			}
		})
	}
}

// go-fastreport-xrhz7: barcode types without GetMatrix (e.g. 1D linear
// codes) must still avoid the solid-black failure mode at small render
// sizes, via the boosted-resolution fallback in barcodeModulesFor.
func TestBarcodeModulesFor_RasterFallback_NotSolidBlackAtSmallSize(t *testing.T) {
	c := barcode.NewCode128Barcode()
	if err := c.Encode("123456789012"); err != nil {
		t.Fatalf("encode: %v", err)
	}
	img, err := c.Render(15, 15)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	mods := barcodeModulesFor(c, img, 15, 15)
	pct := pctDarkModules(t, mods)
	if pct > 80 {
		t.Errorf("Code128 at 15x15: %.1f%% dark modules — looks like a solid black rectangle bug", pct)
	}
}
