package rtf_test

import (
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/style"
)

func TestRTFExporter_EncodingAndPosition(t *testing.T) {
	out := exportRTF(t, buildPageWithObjects([]preview.PreparedObject{
		{Text: "smile 😀 é", Left: 96, Width: 96, Height: 20, Font: style.Font{Name: `A{b}\c;é`}},
		{Kind: preview.ObjectTypeRTF, Width: 96, Height: 20,
			Text: `{\rtf1{\fonttbl{\f0 Leaky;}}\pard caf\'e9\par next\par}`},
	}))
	for _, want := range []string{
		`smile \u-10179?\u-8704? \u233?`,
		`\phpg\pvpg\absx1440\absy`,
		`{\f2 A\{b\}\\c\u233?;}`,
		` caf\u233?\line next\par}`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output misses %s", want)
		}
	}
	if strings.Contains(out, "Leaky") {
		t.Error("the font table of the source leaked into the output")
	}
	if t.Failed() {
		t.Log(out)
	}
}
