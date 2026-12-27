package export_test

import (
	"testing"

	"github.com/andrewloable/go-fastreport/export"
)

func TestSafeURL(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		// Dangerous schemes, including the disguises browsers undo.
		{"javascript:alert(1)", ""},
		{"JaVaScRiPt:alert(1)", ""},
		{" javascript:alert(1)", ""},
		{"\x00\x01\x1f javascript:alert(1)", ""},
		{"\n\t\rjavascript:alert(1)", ""},
		{"java\tscript:alert(1)", ""},
		{"java\nscript:alert(1)", ""},
		{"java\r\nscript:alert(1)", ""},
		{"javascript\t:alert(1)", ""},
		{"java\x00script:alert(1)", ""},
		{"\u00a0javascript:alert(1)", ""},
		{"java&Tab;script:alert(1)", ""},
		{"vbscript:x", ""},
		{"data:text/html,<script>alert(1)</script>", ""},
		{"blob:https://example.com/x", ""},
		{"view-source:javascript:alert(1)", ""},
		{":javascript:alert(1)", ""},

		// Allowed.
		{"", ""},
		{"https://example.com/?a=1&b=2", "https://example.com/?a=1&b=2"},
		{"HTTP://example.com", "HTTP://example.com"},
		{"  https://example.com\n", "https://example.com"},
		{"ht\ntps://example.com", "https://example.com"},
		{"mailto:a@example.com", "mailto:a@example.com"},
		{"tel:+123", "tel:+123"},
		{"ftp://example.com/x", "ftp://example.com/x"},
		{"file:///c:/x.pdf", "file:///c:/x.pdf"},
		{"//example.com/x", "//example.com/x"},
		{"docs/page.html", "docs/page.html"},
		{"/a:b", "/a:b"},
		{"?t=12:30", "?t=12:30"},
		{"#a:b", "#a:b"},
	} {
		if got := export.SafeURL(tc.in); got != tc.want {
			t.Errorf("SafeURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
