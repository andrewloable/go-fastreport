package export_test

import (
	"testing"

	"github.com/andrewloable/go-fastreport/export"
)

func TestCSSFontName(t *testing.T) {
	for _, name := range []string{
		"", "Arial", "Segoe UI", "Arial, sans-serif", "Font_1.5-b",
		"ＭＳ ゴシック", "微软雅黑", "맑은 고딕", "नोतो", "Čapek",
	} {
		if got := export.CSSFontName(name); got != name {
			t.Errorf("CSSFontName(%q) = %q, want it unchanged", name, got)
		}
	}
	for in, want := range map[string]string{
		`Arial&quot;x`:                 "Arialquotx",
		"Arial&#59;color&#58;red":      "Arial59color58red",
		`A'";{}<>\/()*:=@` + "\n\x00B": "AB",
	} {
		if got := export.CSSFontName(in); got != want {
			t.Errorf("CSSFontName(%q) = %q, want %q", in, got, want)
		}
	}
}
