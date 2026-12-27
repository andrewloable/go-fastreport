package pdf

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"unicode"

	"github.com/andrewloable/go-fastreport/export"
	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/style"
	"github.com/andrewloable/go-fastreport/utils"
)

// textStyle is the look of a run of characters. Sizes are in points.
type textStyle struct {
	alias     string  // PDF font resource
	size      float64 // font size
	rise      float64 // baseline shift: up for superscript, down for subscript
	lineSize  float64 // font size that counts for the line height
	color     color.RGBA
	back      color.RGBA // highlight, A=0 for none
	underline bool
	strikeout bool
}

// textRune is one character with its style. Runs of the same style share the
// textStyle pointer.
type textRune struct {
	r  rune
	st *textStyle
}

// textLine is one laid-out line of text.
type textLine struct {
	runes []textRune
	last  bool // last line of its paragraph
}

// textStyleOf converts a font and colour, and registers the font.
func (e *Exporter) textStyleOf(font style.Font, col color.RGBA) *textStyle {
	if font.Name == "" {
		font.Name = style.DefaultFont().Name
	}
	if font.Size <= 0 {
		font.Size = style.DefaultFont().Size
	}
	if col.A == 0 {
		col.A = 255 // the engine drops transparent text, so this is an unset colour
	}
	bold := font.Style&style.FontStyleBold != 0
	italic := font.Style&style.FontStyleItalic != 0
	st := &textStyle{
		size: float64(font.Size), lineSize: float64(font.Size), color: col,
		underline: font.Style&style.FontStyleUnderline != 0,
		strikeout: font.Style&style.FontStyleStrikeout != 0,
	}
	if e.fontMgr != nil {
		st.alias = e.fontMgr.RegisterFont(font.Name, bold, italic)
	} else {
		st.alias = pdfFontAlias(font.Name, bold, italic)
	}
	return st
}

// textParagraphs splits the text of obj into its paragraphs, applying HTML tags
// if the object uses them. base is the style of the object.
func (e *Exporter) textParagraphs(obj *preview.PreparedObject, base *textStyle) [][]textRune {
	text := strings.ReplaceAll(obj.Text, "\r\n", "\n")
	var paras [][]textRune
	// TextRenderType 1 is HtmlTags, 2 is HtmlParagraph.
	if obj.Kind != preview.ObjectTypeHtml && obj.TextRenderType != 1 && obj.TextRenderType != 2 {
		for _, para := range strings.Split(text, "\n") {
			paras = append(paras, appendRunes(nil, para, base))
		}
		return paras
	}
	for _, line := range utils.NewHtmlTextRenderer(text, obj.Font, base.color).Lines() {
		var para []textRune
		for _, run := range line.Runs {
			st := e.textStyleOf(run.Font, run.Color)
			st.back = run.BackgroundColor
			st.underline = run.Underline || base.underline
			st.strikeout = run.Strikeout || base.strikeout
			// C# ref: TextRenderer.cs Run.GetFont and Run.Top.
			if run.Baseline != utils.BaselineNormal {
				st.size *= 0.6
				st.rise = 0.15 * 1.2 * st.size
				if run.Baseline == utils.BaselineSubscript {
					st.rise = -0.45 * 1.2 * st.size
				}
			}
			para = appendRunes(para, run.Text, st)
		}
		paras = append(paras, para)
	}
	return paras
}

func appendRunes(dst []textRune, text string, st *textStyle) []textRune {
	for _, r := range text {
		dst = append(dst, textRune{r, st})
	}
	return dst
}

// eachRun calls f for every run of characters of the same style.
func eachRun(runes []textRune, f func(st *textStyle, text string)) {
	for i := 0; i < len(runes); {
		var sb strings.Builder
		st := runes[i].st
		for ; i < len(runes) && runes[i].st == st; i++ {
			sb.WriteRune(runes[i].r)
		}
		f(st, sb.String())
	}
}

func (e *Exporter) measureRunes(runes []textRune) float64 {
	w := 0.0
	eachRun(runes, func(st *textStyle, text string) { w += e.measureText(st.alias, text, st.size) })
	return w
}

// splitWords splits runes at white space. Every word but the first starts with
// one space, which has the style of the white space it replaces.
func splitWords(runes []textRune) [][]textRune {
	var words [][]textRune
	var space *textStyle
	inWord := false
	for _, r := range runes {
		if unicode.IsSpace(r.r) {
			if inWord {
				space = r.st
			}
			inWord = false
			continue
		}
		if !inWord {
			inWord = true
			var word []textRune
			if len(words) > 0 {
				word = append(word, textRune{' ', space})
			}
			words = append(words, word)
		}
		words[len(words)-1] = append(words[len(words)-1], r)
	}
	return words
}

// wrapRunes breaks paragraphs into lines of at most maxWidth. Words wider than
// maxWidth are broken between characters. Without wordWrap every paragraph is
// one line.
func wrapRunes(paras [][]textRune, maxWidth float64, measure func([]textRune) float64, wordWrap bool) []textLine {
	var lines []textLine
	for _, para := range paras {
		if !wordWrap {
			lines = append(lines, textLine{para, true})
			continue
		}
		var current []textRune
		for i, w := range splitWords(para) {
			if i > 0 {
				if candidate := append(current[:len(current):len(current)], w...); measure(candidate) <= maxWidth {
					current = candidate
					continue
				}
				lines = append(lines, textLine{current, false})
				w = w[1:] // the space
			}
			// Break a word that is longer than the line.
			for measure(w) > maxWidth {
				n, width := len(w), 0.0
				for i := range w {
					width += measure(w[i : i+1])
					if i > 0 && width > maxWidth {
						n = i
						break
					}
				}
				if n == len(w) { // a single character
					break
				}
				lines = append(lines, textLine{w[:n], false})
				w = w[n:]
			}
			current = w
		}
		lines = append(lines, textLine{current, true})
	}
	return lines
}

// renderTextObject writes PDF operators for a TextObject: background, text,
// Underlines and border, in the order of C# TextObject.Draw.
func (e *Exporter) renderTextObject(c *Contents, b *preview.PreparedBand, obj preview.PreparedObject) {
	x, y, w, h := e.objectRectPt(b, obj)
	e.pdfBackground(c, x, y, w, h, obj.FillColor, obj.BackgroundCSS)
	if obj.Text != "" {
		e.renderText(c, x, y, w, h, &obj)
	}
	e.pdfDrawBorder(c, x, y, w, h, &obj.Border)
}

// renderText lays out and draws the text of obj in the given box.
func (e *Exporter) renderText(c *Contents, xPt, yPt, wPt, hPt float64, obj *preview.PreparedObject) {
	boxX, boxY, boxW, boxH := xPt, yPt, wPt, hPt
	base := e.textStyleOf(obj.Font, obj.TextColor)

	// Object padding applies to the unrotated box, as in C# TextObject.DrawText.
	padL, padT := float64(export.PixelsToPoints(obj.PaddingLeft)), float64(export.PixelsToPoints(obj.PaddingTop))
	padR, padB := float64(export.PixelsToPoints(obj.PaddingRight)), float64(export.PixelsToPoints(obj.PaddingBottom))
	open := "q "
	if obj.Clip {
		open += fmt.Sprintf("%.4f %.4f %.4f %.4f re W n ", xPt, yPt, wPt, hPt)
	}
	if wPt > padL+padR {
		xPt, wPt = xPt+padL, wPt-padL-padR
	}
	if hPt > padT+padB {
		yPt, hPt = yPt+padB, hPt-padT-padB
	}

	// Rotated text is laid out in a box centred on the origin, which the cm
	// operator below turns clockwise around the object's centre. 90° and 270°
	// lay out along the object's height.
	open += e.pdfFillColorOp(base.color)
	angle := ((obj.Angle % 360) + 360) % 360
	if angle != 0 {
		sin, cos := math.Sincos(float64(angle) * math.Pi / 180)
		open += fmt.Sprintf(" %.6f %.6f %.6f %.6f %.4f %.4f cm",
			cos, -sin, sin, cos, xPt+wPt/2, yPt+hPt/2)
		if angle == 90 || angle == 270 {
			wPt, hPt = hPt, wPt
		}
		xPt, yPt = -wPt/2, -hPt/2
	}

	lines := wrapRunes(e.textParagraphs(obj, base), wPt, e.measureRunes, obj.WordWrap)

	// Line height: 1.2× the largest font size on the line, unless LineHeight is set.
	fixedHeight := float64(export.PixelsToPoints(obj.LineHeight))
	lineMetrics := func(l textLine) (size, height float64) {
		size = base.size
		for _, r := range l.runes {
			size = max(size, r.st.lineSize)
		}
		if fixedHeight > 0 {
			return size, fixedHeight
		}
		return size, size * 1.2
	}
	totalTextH := 0.0
	for _, l := range lines {
		_, lh := lineMetrics(l)
		totalTextH += lh
	}

	// Top of the first line, based on VertAlign and kept inside the box. PDF y is
	// bottom-up; yPt is the bottom of the object box.
	top := yPt + hPt
	switch obj.VertAlign {
	case 1: // Center
		top = min(top, yPt+(hPt+totalTextH)/2)
	case 2: // Bottom
		top = min(top, yPt+totalTextH)
	}

	// Highlights and the lines of underlined and struck out text are collected:
	// paths are not allowed inside a text object.
	type rule struct {
		x, y, w, h float64
		col        color.RGBA
	}
	var backs, rules []rule
	var text strings.Builder

	// showRunes draws runes from x and adds a last space up to x+width.
	cur := *base
	fmt.Fprintf(&text, "/%s %.2f Tf\n", cur.alias, cur.size)
	showRunes := func(x, y, width float64, runes []textRune) {
		end := x + width
		n := 0
		eachRun(runes, func(st *textStyle, s string) {
			n += len([]rune(s))
			if st.alias != cur.alias || st.size != cur.size {
				fmt.Fprintf(&text, "/%s %.2f Tf\n", st.alias, st.size)
			}
			if st.color != cur.color {
				if st.color.A == 255 && cur.color.A != 255 {
					text.WriteString(e.pdfAlphaOp("ca", 255))
				}
				text.WriteString(e.pdfFillColorOp(st.color) + "\n")
			}
			cur = *st
			str := "(" + pdfEscape(s) + ")"
			if strings.HasPrefix(st.alias, "EF") && e.fontMgr != nil {
				str = e.fontMgr.EncodeText(st.alias, s)
			}
			// Tm sets the text line matrix: an absolute position.
			fmt.Fprintf(&text, "1 0 0 1 %.4f %.4f Tm %s Tj\n", x, y+st.rise, str)
			w := e.measureText(st.alias, s, st.size)
			if n == len(runes) {
				w = end - x
			}
			if w > 0 {
				if st.back.A > 0 {
					backs = append(backs, rule{x, y - 0.2*st.lineSize, w, 1.2 * st.lineSize, st.back})
				}
				if st.underline {
					rules = append(rules, rule{x, y + st.rise - 0.1*st.size, w, 0.05 * st.size, st.color})
				}
				if st.strikeout {
					rules = append(rules, rule{x, y + st.rise + 0.3*st.size, w, 0.05 * st.size, st.color})
				}
			}
			x += w
		})
	}

	for i, line := range lines {
		// The baseline is one font size below the top of a line, which leaves room
		// for descenders inside the (possibly clipped) box.
		size, lineHeight := lineMetrics(line)
		lineY := top - size
		top -= lineHeight
		if lineY < yPt-lineHeight { // below the object bottom — stop rendering
			break
		}

		// Justify all but the last line of each paragraph; ForceJustify adds the
		// very last line (C# TextRenderer.AlignLines). Every word is positioned
		// on its own because Tw does not apply to 2-byte (Identity-H) codes.
		if obj.HorzAlign == 3 && (!line.last || obj.ForceJustify && i == len(lines)-1) {
			words := splitWords(line.runes)
			free := wPt
			for j, w := range words {
				if j > 0 { // move the space to the end of the word before
					words[j-1] = append(words[j-1][:len(words[j-1]):len(words[j-1])], w[0])
					words[j] = w[1:]
				}
				free -= e.measureRunes(words[j])
			}
			if len(words) > 1 && free > 0 {
				gap := free / float64(len(words)-1)
				wx := xPt
				for j, w := range words {
					width := e.measureRunes(w)
					if j < len(words)-1 {
						width = e.measureRunes(w[:len(w)-1]) + gap
					}
					showRunes(wx, lineY, width, w)
					wx += width
				}
				continue
			}
		}

		// Horizontal alignment.
		lineX := xPt
		lineW := e.measureRunes(line.runes)
		switch obj.HorzAlign {
		case 1: // Center
			lineX = xPt + (wPt-lineW)/2
		case 2: // Right
			lineX = xPt + wPt - lineW
		}
		showRunes(max(lineX, xPt), lineY, lineW, line.runes)
	}

	c.WriteString(open + "\n")
	for _, r := range backs {
		e.pdfFillRect(c, r.x, r.y, r.w, r.h, r.col)
	}
	c.WriteString("BT\n" + text.String() + "ET\n")
	for _, r := range rules {
		e.pdfFillRect(c, r.x, r.y, r.w, r.h, r.col)
	}
	c.WriteString("Q\n")

	// C# ref: TextObject.DrawUnderlines. The pitch is the line height used above.
	if obj.Underlines && angle == 0 {
		pen := preview.PreparedObject{Border: obj.Border}
		if l := pen.Border.Lines[0]; l != nil && l.Style != style.LineStyleSolid {
			l = l.Clone()
			l.Style = style.LineStyleSolid
			pen.Border.Lines[0] = l
		}
		penOp := e.pdfPenOp(&pen)
		pitch := base.size * 1.2
		if fixedHeight > 0 {
			pitch = fixedHeight
		}
		for ly := boxY + boxH - pitch - 0.75; ly > boxY; ly -= pitch {
			c.WriteString(fmt.Sprintf("q %s %.4f %.4f m %.4f %.4f l S Q\n", penOp, boxX, ly, boxX+boxW, ly))
		}
	}
}
