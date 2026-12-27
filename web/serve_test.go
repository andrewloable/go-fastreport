package web

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/preview"
)

func TestServe_FailingExport(t *testing.T) {
	rec := httptest.NewRecorder()
	serve(rec, httptest.NewRequest("GET", "/", nil), "application/pdf", "a.pdf", nil, func(w io.Writer) error {
		_, _ = io.WriteString(w, "%PDF-partial")
		return errors.New("secret dsn")
	})
	checkFailure(t, "serve", rec)
}

func TestHandlers_FailingExport_NoDetails(t *testing.T) {
	opts := HandlerOptions{Disposition: "attachment", Filename: "a"}
	for name, h := range map[string]http.Handler{
		"HTMLHandler":  HTMLHandler(preview.New()),
		"PDFHandler":   PDFHandler(preview.New(), "a.pdf"),
		"ImageHandler": ImageHandler(preview.New()),
		"html":         NewHandler(preview.New(), FormatHTML, opts),
		"pdf":          NewHandler(preview.New(), FormatPDF, opts),
		"image":        NewHandler(preview.New(), FormatImage, opts),
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/?pages=secret", nil))
		checkFailure(t, name, rec)
	}
}

func checkFailure(t *testing.T, name string, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("%s: status %d, want 500", name, rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != "report generation failed" {
		t.Errorf("%s: body %q", name, got)
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != "" {
		t.Errorf("%s: Content-Disposition %q on an error reply", name, cd)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Errorf("%s: Content-Type %q on an error reply", name, ct)
	}
}

func TestAttachmentFilename_Parseable(t *testing.T) {
	const name = "a\"b é.pdf"
	pp := preview.New()
	pp.AddPage(100, 100, 1)
	for label, h := range map[string]http.Handler{
		"PDFHandler": PDFHandler(pp, name),
		"NewHandler": NewHandler(pp, FormatPDF, HandlerOptions{Disposition: "attachment", Filename: name}),
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		cd := rec.Header().Get("Content-Disposition")
		disp, params, err := mime.ParseMediaType(cd)
		if err != nil || disp != "attachment" || params["filename"] != name {
			t.Errorf("%s: header %q parsed to %q %v, %v", label, cd, disp, params, err)
		}
	}
}
