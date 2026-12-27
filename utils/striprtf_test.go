package utils

import "testing"

func TestStripRTF_Text(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"code page", `{\rtf1 caf\'e9 \'80\'93x\'94}`, "café €“x”"},
		{"literals", `{\rtf1 A\\B\{C\}D}`, `A\B{C}D`},
		{"zero byte", `{\rtf1 P\'00Q}`, "PQ"},
		{"unicode with fallback", `{\rtf1 \u233?a\u233\'e9b\u8364 ?c}`, "éaéb€c"},
		{"fallback length", `{\rtf1 {\uc0\u233 a}{\uc2\u233 ??b}}`, "éaéb"},
		{"fallback ends with the group", `{\rtf1 {\u233}a}`, "éa"},
		{"emoji", `{\rtf1 \u-10179?\u-8704?!}`, "😀!"},
		{"lone surrogate", `{\rtf1 \u-10179?x}`, "\uFFFDx"},
		{"paragraphs", `{\rtf1\pard one\par\pard two}`, "one\ntwo"},
	} {
		if got := StripRTF(tc.in); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
