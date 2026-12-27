package html

import (
	"fmt"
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
				switch a.Key {
				case "style", "color", "face", "size":
				case "href":
					a.Val = export.SafeURL(a.Val)
					if tok.Data != "a" || a.Val == "" {
						continue
					}
				default:
					continue
				}
				fmt.Fprintf(&sb, ` %s="%s"`, a.Key, export.HTMLString(a.Val))
			}
			sb.WriteString(">")
			if tok.Data != "br" {
				open = append(open, tok.Data)
			}
		}
	}
}

func isSafeTag(name string) bool {
	return slices.Contains([]string{"b", "i", "u", "s", "strike", "sub", "sup", "br", "p", "span", "font", "a"}, name)
}
