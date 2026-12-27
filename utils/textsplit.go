package utils

import (
	"image/color"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/image/font/basicfont"

	"github.com/andrewloable/go-fastreport/style"
)

// SplitText splits text after its first maxLines visual lines, word-wrapped at
// maxWidth pixels (0 = no wrap) like MeasureText does. head+tail is always the
// original text; tail is empty when all lines fit.
//
// Ref: TextObject.cs BreakText, which cuts at the charactersFitted index.
func SplitText(text string, f style.Font, maxWidth float32, maxLines int) (head, tail string) {
	face := faceForStyle(f)
	if face == basicfont.Face7x13 {
		maxWidth = scaleMaxWidth(maxWidth, f) // as in MeasureText
	}
	pos := 0
	for left := maxLines; left > 0; {
		para := text[pos:]
		end := strings.IndexAny(para, "\r\n")
		if end >= 0 {
			para = para[:end]
		}
		lines := wrapLines(para, face, maxWidth)
		if len(lines) > left {
			pos += wrappedPrefix(para, lines[:left])
			break
		}
		left -= len(lines)
		if end < 0 {
			return text, ""
		}
		pos += end + 1
		if strings.HasPrefix(text[pos-1:], "\r\n") {
			pos++
		}
	}
	return text[:pos], text[pos:]
}

// wrappedPrefix returns the length of the part of para that was wrapped into
// lines, including the white space behind it. Wrapping only drops or replaces
// white space, so all other characters are found in order.
func wrappedPrefix(para string, lines []string) int {
	pos := 0
	skip := func(space bool) {
		for pos < len(para) {
			r, size := utf8.DecodeRuneInString(para[pos:])
			if unicode.IsSpace(r) != space {
				return
			}
			pos += size
			if !space {
				return // one character
			}
		}
	}
	for _, line := range lines {
		for _, r := range line {
			if !unicode.IsSpace(r) {
				skip(true)
				skip(false)
			}
		}
	}
	skip(true)
	return pos
}

// SplitHtmlText is SplitText for text with HTML tags. Tags that are open at the
// cut are closed at the end of head and opened again at the start of tail. Text
// without a place to cut is returned whole as head.
//
// Ref: TextObject.cs BreakText, which prepends the current style to the rest.
func SplitHtmlText(text string, f style.Font, maxWidth float32, maxLines int) (head, tail string) {
	// A cut keeps text[:end] visible above it and resumes at next.
	type cut struct {
		end, next int
		open      []string
	}
	var cuts []cut
	var open []string
	for i := 0; i < len(text); {
		size := 1
		if text[i] == '<' {
			if end := strings.IndexByte(text[i:], '>'); end > 0 {
				size = end + 1
				tag := strings.TrimSpace(text[i+1 : i+end])
				lower := strings.ToLower(tag)
				switch {
				case strings.HasPrefix(lower, "/"):
					if len(open) > 0 {
						open = open[:len(open)-1]
					}
				case lower == "br" || strings.HasPrefix(lower, "br ") || strings.HasSuffix(lower, "/"):
					cuts = append(cuts, cut{i, i + size, append([]string(nil), open...)})
				case lower != "":
					open = append(open, tag)
				}
			}
		} else if text[i] == ' ' || text[i] == '\n' {
			cuts = append(cuts, cut{i, i + 1, append([]string(nil), open...)})
		}
		i += size
	}

	lineH := FontLineHeight(f)
	fits := func(s string) bool {
		h := NewHtmlTextRenderer(s, f, color.RGBA{}).MeasureHeight(maxWidth)
		return int(h/lineH+0.5) <= maxLines
	}
	if fits(text) {
		return text, ""
	}
	n := sort.Search(len(cuts), func(i int) bool { return !fits(text[:cuts[i].end]) })
	if n == 0 {
		return text, ""
	}
	c := cuts[n-1]
	head, tail = text[:c.next], text[c.next:]
	for i := len(c.open) - 1; i >= 0; i-- {
		head += "</" + strings.Fields(c.open[i])[0] + ">"
		tail = "<" + c.open[i] + ">" + tail
	}
	return head, tail
}
