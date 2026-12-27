package web

import (
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/andrewloable/go-fastreport/preview"
)

// One response holds one PNG, whatever pages are asked for.
func TestImageHandlers_OneImage(t *testing.T) {
	pp := preview.New()
	for i := range 3 {
		pp.AddPage(100, 100, i+1)
	}
	for name, h := range map[string]http.Handler{
		"ImageHandler": ImageHandler(pp),
		"NewHandler":   NewHandler(pp, FormatImage, HandlerOptions{}),
	} {
		for query, height := range map[string]int{"": 300, "?pages=2": 100, "?pages=1-2": 200} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("GET", "/"+query, nil))
			img, err := png.Decode(rec.Body)
			if err != nil {
				t.Errorf("%s %q: status %d, %v", name, query, rec.Code, err)
				continue
			}
			if got := img.Bounds().Dy(); got != height || rec.Body.Len() != 0 {
				t.Errorf("%s %q: height %d, want %d; %d bytes after the image", name, query, got, height, rec.Body.Len())
			}
		}
	}
}
