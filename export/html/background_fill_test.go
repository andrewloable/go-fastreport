package html_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/preview"
)

// C# LayerBack draws a fill that is not solid as a picture, also below rotated
// text and for the bands of a subreport printed on its parent.
func TestBackgroundCSS_RotatedTextAndBandBackground(t *testing.T) {
	const css = "background: url('data:image/Png;base64,AAAA') no-repeat !important;"
	for name, obj := range map[string]preview.PreparedObject{
		"rotated": {Kind: preview.ObjectTypeText, Text: "x", Angle: 90, Width: 40, Height: 20, BackgroundCSS: css},
		"band":    {Kind: preview.ObjectTypeBandBackground, Width: 40, Height: 20, BackgroundCSS: css},
	} {
		out := exportHTML(t, buildPage([]preview.PreparedObject{obj}))
		m := regexp.MustCompile(`\.(s\d+) \{ ` + regexp.QuoteMeta(css)).FindStringSubmatch(out)
		if m == nil {
			t.Errorf("%s: no class for the fill", name)
			continue
		}
		if n := len(regexp.MustCompile(`class="s\d+ `+m[1]+`"`).FindAllString(out, -1)); n != 1 {
			t.Errorf("%s: fill used %d times, want 1 in\n%s", name, n, strings.TrimSpace(out))
		}
	}
}
