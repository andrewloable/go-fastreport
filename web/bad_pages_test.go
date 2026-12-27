package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/export"
	"github.com/andrewloable/go-fastreport/preview"
)

func TestHandlers_MalformedPages(t *testing.T) {
	pp := preview.New()
	pp.AddPage(100, 100, 1)
	handlers := map[string]http.Handler{
		"HTMLHandler":  HTMLHandler(pp),
		"PDFHandler":   PDFHandler(pp, "a.pdf"),
		"ImageHandler": ImageHandler(pp),
		"html":         NewHandler(pp, FormatHTML, HandlerOptions{}),
		"pdf":          NewHandler(pp, FormatPDF, HandlerOptions{}),
		"image":        NewHandler(pp, FormatImage, HandlerOptions{}),
	}
	status := func(h http.Handler, query string) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/"+query, nil))
		return rec.Code
	}
	for name, h := range handlers {
		for query, want := range map[string]int{
			"?pages=abc": 400, "?pages=1-x": 400, "?pages=-": 400,
			"": 200, "?pages=1": 200, "?pages=1-": 200, "?pages=all": 200,
		} {
			if got := status(h, query); got != want {
				t.Errorf("%s %q: status %d, want %d", name, query, got, want)
			}
		}
		// A bad range in the program is not the client's fault.
		if got := status(WithPageRange(export.PageRangeCustom, "abc")(h), ""); got != 500 {
			t.Errorf("%s: bad WithPageRange: status %d, want 500", name, got)
		}
	}
}

func TestImageHandlers_PixelLimit(t *testing.T) {
	pp := preview.New()
	for i := range 3 {
		pp.AddPage(100, 100, i+1)
	}
	get := func(h http.Handler, query string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/"+query, nil))
		return rec
	}
	limit := WithMaxImagePixels(20_000) // two pages
	for name, h := range map[string]http.Handler{
		"ImageHandler": ImageHandler(pp, limit),
		"NewHandler":   NewHandler(pp, FormatImage, HandlerOptions{ImageOpts: []ImageOption{limit}}),
	} {
		for query, want := range map[string]int{"": 400, "?pages=1-": 400, "?pages=1-2": 200, "?pages=3": 200} {
			rec := get(h, query)
			if rec.Code != want {
				t.Errorf("%s %q: status %d, want %d", name, query, rec.Code, want)
			}
			if want == 400 && !strings.Contains(rec.Body.String(), "select fewer pages") {
				t.Errorf("%s %q: body %q", name, query, rec.Body)
			}
		}
	}
	// The scale counts, but a single page is always served.
	scaled := ImageHandler(pp, limit, WithImageScale(2))
	if a, b := get(scaled, "?pages=1-2").Code, get(scaled, "?pages=1").Code; a != 400 || b != 200 {
		t.Errorf("scale 2: two pages %d, one page %d, want 400, 200", a, b)
	}
	if got := get(ImageHandler(pp, WithMaxImagePixels(0)), "").Code; got != 200 {
		t.Errorf("no limit: status %d", got)
	}

	// The default limit stops a long report.
	long := preview.New()
	for i := range 60 {
		long.AddPage(794, 1123, i+1)
	}
	if got := get(ImageHandler(long), "").Code; got != 400 {
		t.Errorf("60 A4 pages: status %d, want 400", got)
	}

	var got error
	h := NewHandler(pp, FormatImage, HandlerOptions{ImageOpts: []ImageOption{limit},
		ErrorHandler: func(_ http.ResponseWriter, _ *http.Request, err error) { got = err }})
	for _, query := range []string{"", "?pages=x"} {
		got = nil
		if get(h, query); !errors.Is(got, ErrBadRequest) {
			t.Errorf("ErrorHandler %q: error %v, want ErrBadRequest", query, got)
		}
	}
}
