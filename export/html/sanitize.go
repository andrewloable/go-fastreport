package html

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/andrewloable/go-fastreport/export"
)

// sanitizeHTML returns markup with only simple formatting tags and attributes
// left. All other markup is escaped, so it shows as text. The result is always
// balanced: it can neither close nor leak into the elements around it.
//
// This has no C# counterpart (see Exporter.SanitizeHTML).
func sanitizeHTML(markup string) string {
	var sb strings.Builder
	var open []string // allowed elements that are still open
	closeTo := func(n int) {
		for len(open) > n {
			fmt.Fprintf(&sb, "</%s>", open[len(open)-1])
			open = open[:len(open)-1]
		}
	}

	z := html.NewTokenizer(strings.NewReader(markup))
	for {
		tt := z.Next()
		raw := string(z.Raw()) // before Token, which may change the buffer
		if tt == html.ErrorToken {
			// End of input; raw holds an unfinished tag, if any.
			sb.WriteString(export.HTMLString(raw))
			closeTo(0)
			return sb.String()
		}
		tok := z.Token()
		switch {
		case tt == html.TextToken:
			sb.WriteString(export.HTMLString(tok.Data))
		case !isSafeTag(tok.Data) || tt == html.CommentToken || tt == html.DoctypeToken:
			sb.WriteString(export.HTMLString(raw))
		case tt == html.EndTagToken:
			for i := len(open) - 1; i >= 0; i-- {
				if open[i] == tok.Data {
					closeTo(i)
					break
				}
			}
		default: // start tag; browsers ignore the "/" in e.g. <b/>
			sb.WriteString("<" + tok.Data)
			for _, a := range tok.Attr {
				if v := safeAttr(tok.Data, a.Key, a.Val); v != "" {
					fmt.Fprintf(&sb, ` %s="%s"`, a.Key, export.HTMLString(v))
				}
			}
			sb.WriteString(">")
			if tok.Data != "br" {
				open = append(open, tok.Data)
			}
		}
	}
}

// Patterns for attribute and CSS values. None of them admits a backslash, a
// comment, a control character or a function other than rgb() and rgba().
var (
	colorRE  = regexp.MustCompile(`^(#?[0-9A-Fa-f]{3,8}|[A-Za-z]+|[Rr][Gg][Bb][Aa]?\([0-9., %/]+\))$`)
	familyRE = func() *regexp.Regexp {
		const name = `[\p{L}\p{M}\p{N} ._-]+`
		const one = `(` + name + `| *'` + name + `' *| *"` + name + `" *)`
		return regexp.MustCompile(`^` + one + `(,` + one + `)*$`)
	}()
	fontSizeRE = regexp.MustCompile(`^[+-]?[0-9]{1,2}$`) // <font size>
	keywordRE  = regexp.MustCompile(`^[A-Za-z-]+( [A-Za-z-]+)*$`)

	// safeCSS holds the CSS properties that are kept, with their allowed values.
	safeCSS = map[string]*regexp.Regexp{
		"color":            colorRE,
		"background-color": colorRE,
		"font-family":      familyRE,
		"font-size":        regexp.MustCompile(`^([0-9]*\.?[0-9]+([A-Za-z]{1,4}|%)?|[A-Za-z-]+)$`),
		"font-weight":      regexp.MustCompile(`^([0-9]{1,4}|[A-Za-z]+)$`),
		"font-style":       keywordRE,
		"text-decoration":  keywordRE,
		"text-align":       keywordRE,
	}
)

// safeAttr returns the value to write for an attribute of an allowed tag, or ""
// when the attribute has to be dropped.
func safeAttr(tag, key, val string) string {
	var re *regexp.Regexp
	switch key {
	case "href":
		if tag != "a" {
			return ""
		}
		return export.SafeURL(val)
	case "style":
		return safeStyle(val)
	case "color":
		re = colorRE
	case "face":
		re = familyRE
	case "size":
		re = fontSizeRE
	default:
		return ""
	}
	if val = strings.TrimSpace(val); !re.MatchString(val) {
		return ""
	}
	return val
}

// safeStyle keeps the declarations of a style attribute that are in safeCSS. A
// ';' inside a quoted value splits it too; the parts then fail the value check.
func safeStyle(css string) string {
	var kept []string
	for decl := range strings.SplitSeq(css, ";") {
		prop, val, _ := strings.Cut(decl, ":")
		prop, val = strings.ToLower(strings.TrimSpace(prop)), strings.TrimSpace(val)
		if re := safeCSS[prop]; re != nil && re.MatchString(val) {
			kept = append(kept, prop+":"+val)
		}
	}
	return strings.Join(kept, ";")
}

func isSafeTag(name string) bool {
	return slices.Contains([]string{"b", "i", "u", "s", "strike", "sub", "sup", "br", "p", "span", "font", "a"}, name)
}
