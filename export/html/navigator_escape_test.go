package html

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/preview"
)

func TestExportToDir_TitleAndBaseNameEscaped(t *testing.T) {
	const title = `</title></script><script>alert("1")</script>\`
	for _, mode := range []ExportMode{ExportModeMultiPage, ExportModeNavigator} {
		pp := preview.New()
		pp.AddPage(100, 100, 1)
		exp := NewExporter()
		exp.Mode = mode
		exp.Title = title
		exp.BaseName = `a'b & #5%`
		dir := t.TempDir()
		if err := exp.ExportToDir(pp, dir); err != nil {
			t.Fatal(err)
		}
		read := func(name string) string {
			b, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}

		index, page := read("index.html"), read(exp.BaseName+"1.html")
		for name, s := range map[string]string{"index": index, "page": page} {
			if strings.Contains(s, "<script>") || !strings.Contains(s, "<title>&lt;/title&gt;&lt;/script&gt;") {
				t.Errorf("mode %v: %s: title not escaped:\n%s", mode, name, s)
			}
		}
		if want := `="a%27b%20&amp;%20%235%251.html"`; !strings.Contains(index, want) {
			t.Errorf("mode %v: index has no link %s:\n%s", mode, want, index)
		}
		if mode != ExportModeNavigator {
			continue
		}
		if want := `src="a%27b%20&amp;%20%235%25.nav.html"`; !strings.Contains(index, want) {
			t.Errorf("index has no frame %s:\n%s", want, index)
		}
		nav := read(exp.BaseName + ".nav.html")
		for _, want := range []string{
			`var frRepName = "\u003C/title\u003E\u003C/script\u003E\u003Cscript\u003Ealert(\"1\")\u003C/script\u003E\\";`,
			`var frPrefix="a%27b%20\u0026%20%235%25";`,
		} {
			if !strings.Contains(nav, want) {
				t.Errorf("navigator has no %s:\n%s", want, nav)
			}
		}
	}
}

func TestFileURL(t *testing.T) {
	for in, want := range map[string]string{
		"page1.html":     "page1.html",
		"sub/page1.html": "sub/page1.html",
		"javascript:x":   "./javascript:x",
	} {
		if got := fileURL(in); got != want {
			t.Errorf("fileURL(%q) = %q, want %q", in, got, want)
		}
	}
}
