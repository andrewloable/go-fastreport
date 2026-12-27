// Package web provides HTTP handler utilities for go-fastreport.
package web

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"slices"

	"github.com/andrewloable/go-fastreport/export"
	"github.com/andrewloable/go-fastreport/export/html"
	imgexport "github.com/andrewloable/go-fastreport/export/image"
	"github.com/andrewloable/go-fastreport/export/pdf"
	"github.com/andrewloable/go-fastreport/preview"
)

// HTMLHandler returns an http.Handler that exports pp as an HTML document.
// Options configure the HTML exporter (title, CSS embedding, scale, etc.).
//
// Query parameter "pages" (optional): page range string like "1,3-5" or "all".
// Content-Type is set to "text/html; charset=utf-8".
func HTMLHandler(pp *preview.PreparedPages, opts ...HTMLOption) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		exp := html.NewExporter()
		for _, opt := range opts {
			opt(exp)
		}
		serve(w, r, "text/html; charset=utf-8", "", nil, &exp.ExportBase, func(out io.Writer) error { return exp.Export(pp, out) })
	})
}

// PDFHandler returns an http.Handler that exports pp as a PDF document.
//
// If filename is non-empty, a Content-Disposition: attachment header is set.
// Query parameter "pages" (optional): page range string.
func PDFHandler(pp *preview.PreparedPages, filename string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		exp := pdf.NewExporter()
		serve(w, r, "application/pdf", filename, nil, &exp.ExportBase, func(out io.Writer) error { return exp.Export(pp, out) })
	})
}

// ImageHandler returns an http.Handler that exports pages of pp as one PNG image.
// Several pages are combined vertically, because a response can hold one image only.
// When that image would be larger than DefaultMaxImagePixels (see
// WithMaxImagePixels), the client gets a 400.
//
// Query parameter "pages" (optional): page range string.
// Content-Type is set to "image/png".
func ImageHandler(pp *preview.PreparedPages, opts ...ImageOption) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		exp := newImageExporter(opts)
		serve(w, r, "image/png", "", nil, &exp.ExportBase, func(out io.Writer) error { return exp.Export(pp, out) })
	})
}

// DefaultMaxImagePixels limits the combined image of several pages in an image
// response: about 55 A4 pages at 96 dpi, for which the server needs about 400 MB.
const DefaultMaxImagePixels = 50_000_000

// ErrBadRequest is wrapped by the errors that the client causes: a malformed
// "pages" parameter, or more pages than fit in one image. A handler replies to
// them with status 400; a HandlerOptions.ErrorHandler can test for them with
// errors.Is.
var ErrBadRequest = errors.New("bad request")

// newImageExporter returns the exporter for an image response: PNG, with all
// selected pages in one image.
func newImageExporter(opts []ImageOption) *imgexport.Exporter {
	exp := imgexport.NewExporter()
	exp.Format = imgexport.ImageFormatPNG
	exp.MaxCombinedPixels = DefaultMaxImagePixels
	for _, opt := range opts {
		opt(exp)
	}
	exp.SeparateFiles = false
	return exp
}

// serve selects the pages of the request in base, runs export into a buffer and sends the result, so that a failing export
// never leaves a partial body behind a 200 status. A non-empty filename makes
// the response an attachment.
//
// On failure no headers have been set yet and onError writes the reply. When it
// is nil, the client gets a plain 400 with the message of an ErrBadRequest; any
// other error is logged and the client gets a plain 500 without details.
func serve(w http.ResponseWriter, r *http.Request, contentType, filename string,
	onError func(http.ResponseWriter, *http.Request, error), base *export.ExportBase, export func(io.Writer) error) {
	var buf bytes.Buffer
	err := applyQueryPageRange(base, r)
	if err == nil {
		err = export(&buf)
	}
	if errors.Is(err, imgexport.ErrImageTooLarge) {
		err = fmt.Errorf("%w: %w", ErrBadRequest, err)
	}
	if err != nil {
		if onError != nil {
			onError(w, r, err)
			return
		}
		if errors.Is(err, ErrBadRequest) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		log.Printf("web: report generation failed: %v", err)
		http.Error(w, "report generation failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", contentType)
	if filename != "" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	}
	_, _ = w.Write(buf.Bytes()) // fails only when the client is gone
}

// ── CORS middleware ───────────────────────────────────────────────────────────

// CORSConfig holds CORS configuration for the web handlers.
type CORSConfig struct {
	// AllowedOrigins is a list of allowed origins. Use ["*"] to allow any origin.
	AllowedOrigins []string
	// AllowedMethods is the list of allowed HTTP methods (default: GET, OPTIONS).
	AllowedMethods []string
	// AllowedHeaders is the list of allowed request headers.
	AllowedHeaders []string
	// AllowCredentials sets the Access-Control-Allow-Credentials header.
	// It has no effect when AllowedOrigins contains "*": list the trusted
	// origins instead.
	AllowCredentials bool
	// MaxAge is the preflight cache duration in seconds (0 = no header).
	MaxAge int
}

// DefaultCORSConfig returns a permissive CORS configuration suitable for
// development. Production deployments should restrict AllowedOrigins.
func DefaultCORSConfig() CORSConfig {
	return CORSConfig{
		AllowedOrigins: []string{"*"},
		AllowedMethods: []string{"GET", "POST", "OPTIONS"},
		AllowedHeaders: []string{"Accept", "Content-Type"},
	}
}

// WithCORS wraps next with CORS headers based on cfg.
// It handles OPTIONS preflight requests and sets the appropriate
// Access-Control-* headers on all responses.
func WithCORS(next http.Handler, cfg CORSConfig) http.Handler {
	if len(cfg.AllowedMethods) == 0 {
		cfg.AllowedMethods = []string{"GET", "OPTIONS"}
	}

	wildcard := slices.Contains(cfg.AllowedOrigins, "*")
	allowOriginFor := func(origin string) string {
		if wildcard {
			return "*"
		}
		if slices.Contains(cfg.AllowedOrigins, origin) {
			return origin
		}
		return ""
	}

	joinStr := func(parts []string, sep string) string {
		result := ""
		for i, p := range parts {
			if i > 0 {
				result += sep
			}
			result += p
		}
		return result
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !wildcard && len(cfg.AllowedOrigins) > 0 {
			// The response depends on the Origin header, also when that is
			// missing or not allowed: caches must keep the variants apart.
			w.Header().Add("Vary", "Origin")
		}
		origin := r.Header.Get("Origin")
		allowed := allowOriginFor(origin)
		if allowed == "" && origin != "" {
			// Origin not allowed — serve request without CORS headers.
			next.ServeHTTP(w, r)
			return
		}
		if allowed == "" {
			// No Origin header (non-browser request).
			next.ServeHTTP(w, r)
			return
		}

		w.Header().Set("Access-Control-Allow-Origin", allowed)
		w.Header().Set("Access-Control-Allow-Methods", joinStr(cfg.AllowedMethods, ", "))
		if len(cfg.AllowedHeaders) > 0 {
			w.Header().Set("Access-Control-Allow-Headers", joinStr(cfg.AllowedHeaders, ", "))
		}
		if cfg.AllowCredentials && !wildcard {
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		if cfg.MaxAge > 0 {
			// Use simple integer formatting without fmt import.
			age := cfg.MaxAge
			tmp := [20]byte{}
			idx := len(tmp)
			for age > 0 {
				idx--
				tmp[idx] = byte('0' + age%10)
				age /= 10
			}
			w.Header().Set("Access-Control-Max-Age", string(tmp[idx:]))
		}

		// Handle OPTIONS preflight.
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// applyQueryPageRange reads the "pages" query parameter and sets the export
// base's page range. Supported values:
//
//   - empty or "all" → PageRangeAll (default)
//   - a page range string like "1,3-5,7" → PageRangeCustom
//
// A malformed range gives an ErrBadRequest.
//
// A range set by the WithPageRange middleware wins; the query is then ignored.
func applyQueryPageRange(base *export.ExportBase, r *http.Request) error {
	if o, ok := r.Context().Value(ctxKeyPageRange{}).(pageRangeOverride); ok {
		base.PageRange = o.pr
		base.PageNumbers = o.pageNumbers
		return nil
	}
	pages := r.URL.Query().Get("pages")
	if pages == "" || pages == "all" {
		base.PageRange = export.PageRangeAll
		return nil
	}
	// Checks the syntax only, which does not depend on the number of pages.
	if _, err := export.ParsePageNumbers(pages, 1); err != nil {
		return fmt.Errorf("%w: %w", ErrBadRequest, err)
	}
	base.PageRange = export.PageRangeCustom
	base.PageNumbers = pages
	return nil
}

// ── HTML options ──────────────────────────────────────────────────────────────

// HTMLOption is a functional option for configuring the HTML exporter.
type HTMLOption func(*html.Exporter)

// WithTitle sets the HTML document title.
func WithTitle(title string) HTMLOption {
	return func(e *html.Exporter) { e.Title = title }
}

// WithEmbedCSS controls whether CSS is embedded inline (default true).
func WithEmbedCSS(embed bool) HTMLOption {
	return func(e *html.Exporter) { e.EmbedCSS = embed }
}

// WithHTMLScale sets the rendering scale factor.
func WithHTMLScale(scale float32) HTMLOption {
	return func(e *html.Exporter) { e.Scale = scale }
}

// ── Image options ─────────────────────────────────────────────────────────────

// ImageOption is a functional option for configuring the image exporter.
type ImageOption func(*imgexport.Exporter)

// WithImageScale sets the PNG rendering scale factor.
func WithImageScale(scale float64) ImageOption {
	return func(e *imgexport.Exporter) { e.Scale = scale }
}

// WithMaxImagePixels sets the largest size (width × height) of the image that
// combines several pages, instead of DefaultMaxImagePixels. 0 means no limit. A
// single page is never limited.
func WithMaxImagePixels(pixels int) ImageOption {
	return func(e *imgexport.Exporter) { e.MaxCombinedPixels = pixels }
}
