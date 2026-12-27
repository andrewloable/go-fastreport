package utils

import "testing"

func TestRTFToHTML_Text(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"hex markup", `{\rtf1 \'3cscript\'3e\'26}`, "&lt;script&gt;&amp;"},
		{"unicode markup", `{\rtf1 \u60?script\u62?}`, "&lt;script&gt;"},
		{"hex text", `{\rtf1 \'41b}`, "Ab"},
		{"code page", `{\rtf1 caf\'e9 \'80}`, "caf&#233; &#8364;"},
		{"zero byte", `{\rtf1 P\'00Q}`, "PQ"},
		{"literals", `{\rtf1 A\\B\{C\}D}`, `A\B{C}D`},
		{"fallback", `{\rtf1 \u233?a\u233\'e9b}`, "&#233;a&#233;b"},
		{"fallback length", `{\rtf1 {\uc0\u233 a}{\uc2\u233 ??b}\u233 ?c}`, "&#233;a&#233;b&#233;c"},
		{"emoji", `{\rtf1 \u-10179?\u-8704?!}`, "&#128512;!"},
		{"formatting", `{\rtf1 {\b B}\par x\line\tab y\~z}`, "<b>B</b><br>\nx<br>\n&nbsp;&nbsp;&nbsp;&nbsp;y&#45;z"},
	} {
		if got := RTFToHTML(tc.in); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
