package html_test

import (
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/preview"
)

func TestHyperlink_EscapedAndSchemeChecked(t *testing.T) {
	for _, tc := range []struct {
		name     string
		kind     int
		value    string
		wantHref string // "" = no link at all
	}{
		{"javascript", 1, "javascript:alert(1)", ""},
		{"mixed case", 1, "JaVaScRiPt:alert(1)", ""},
		{"leading space", 1, " javascript:alert(1)", ""},
		{"embedded tab", 1, "java\tscript:alert(1)", ""},
		{"scheme and quote", 1, `javascript:alert(1)" onclick="evil()`, ""},
		// The '&' is escaped, so the browser never decodes the entity to ':'.
		{"entity colon", 1, "javascript&#58;alert(1)", "javascript&amp;#58;alert(1)"},
		{"quote", 1, `https://x/" onclick="evil()`, "https://x/&quot; onclick=&quot;evil()"},
		{"ampersand", 1, "https://x/?a=1&b=2", "https://x/?a=1&amp;b=2"},
		{"relative", 1, "docs/page.html", "docs/page.html"},
		{"bookmark quote", 3, `a"b`, "#a&quot;b"},
		{"page number quote", 2, `1"><script>`, "#PageN1&quot;&gt;&lt;script&gt;"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := exportHTML(t, buildPage([]preview.PreparedObject{{
				Kind: preview.ObjectTypeText, Width: 100, Height: 20, Text: "Click",
				HyperlinkKind: tc.kind, HyperlinkValue: tc.value,
			}}))
			if tc.wantHref == "" {
				if strings.Contains(out, "href=") || strings.Contains(out, "onclick") {
					t.Errorf("unsafe link emitted: %s", out)
				}
			} else if !strings.Contains(out, ` href="`+tc.wantHref+`">`) {
				t.Errorf("want href %q in %s", tc.wantHref, out)
			}
			if !strings.Contains(out, "Click") {
				t.Error("link text lost")
			}
		})
	}
}
