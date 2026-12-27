package utils

import (
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/style"
)

func TestSplitText(t *testing.T) {
	f := style.DefaultFont()
	texts := []string{
		"", "one", "a\nb\nc", "a\r\nb\r\n\r\nc\r\n", "a\rb\rc", "\n\n\n",
		"  leading and   double  spaces wrap at some point \n and \t go on  ",
		strings.Repeat("unbreakable", 20),
		"héllo wörld \xff bad bytes " + strings.Repeat("日本語", 20),
	}
	for _, text := range texts {
		for _, width := range []float32{0, 60, 200} {
			// Taking the text line by line gives every line once.
			total := linesOf(text, f, width)
			rest, n := text, 0
			var got strings.Builder
			for {
				head, tail := SplitText(rest, f, width, 1)
				if _, h := MeasureText(strings.TrimRight(head, "\r\n"), f, width); h > FontLineHeight(f)+0.1 {
					t.Errorf("%q at %v: head %q takes more than one line", text, width, head)
				}
				got.WriteString(head)
				n++
				if tail == "" || n > 1000 {
					break
				}
				rest = tail
			}
			if got.String() != text {
				t.Errorf("%q at %v: pieces give %q", text, width, got.String())
			}
			// A final line break leaves an empty last line that needs no piece.
			if n != total && n != total-1 {
				t.Errorf("%q at %v: %d pieces, want %d", text, width, n, total)
			}
			if head, tail := SplitText(text, f, width, total); head != text || tail != "" {
				t.Errorf("%q at %v: all lines should fit, tail %q", text, width, tail)
			}
		}
	}
	if head, tail := SplitText("a", f, 0, 0); head != "" || tail != "a" {
		t.Errorf("no lines: %q, %q", head, tail)
	}
}

// linesOf counts the lines MeasureText lays out.
func linesOf(text string, f style.Font, width float32) int {
	_, h := MeasureText(text, f, width)
	return int(h/FontLineHeight(f) + 0.5)
}

func TestSplitHtmlText(t *testing.T) {
	f := style.DefaultFont()
	for _, c := range []struct {
		text       string
		lines      int
		head, tail string
	}{
		{"a<br>b<br/>c", 2, "a<br>b<br/>", "c"},
		{`<b>x <font color="red">one` + "\ntwo</font></b> y", 1,
			`<b>x <font color="red">one` + "\n</font></b>", `<b><font color="red">two</font></b> y`},
		{"<i>a</i>\nb", 1, "<i>a</i>\n", "b"},
		{"a\nb", 2, "a\nb", ""},
		{"single", 0, "single", ""},
		{"a < b\nc", 1, "a < b\n", "c"},
	} {
		if head, tail := SplitHtmlText(c.text, f, 0, c.lines); head != c.head || tail != c.tail {
			t.Errorf("%q: got %q, %q; want %q, %q", c.text, head, tail, c.head, c.tail)
		}
	}
}
