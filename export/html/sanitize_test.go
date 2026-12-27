package html_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/export/html"
	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/style"
)

func exportSanitized(t *testing.T, pp *preview.PreparedPages, on bool) string {
	t.Helper()
	exp := html.NewExporter()
	exp.SanitizeHTML = on
	var buf bytes.Buffer
	if err := exp.Export(pp, &buf); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestSanitizeHTML_Text(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`<b>ok</b> a &lt; b`, `<b>ok</b> a &lt; b`},
		{`x<br/>y<br>z`, `x<br>y<br>z`},
		{`<script>alert(1)</script>`, `&lt;script&gt;alert(1)&lt;/script&gt;`},
		{`<ScRiPt>alert("<b>")</sCrIpT>`, `&lt;ScRiPt&gt;alert(&quot;&lt;b&gt;&quot;)&lt;/sCrIpT&gt;`},
		{`<img src=x onerror=alert(1)>`, `&lt;img src=x onerror=alert(1)&gt;`},
		{`<b onclick="evil()" style="color:red">x</b>`, `<b style="color:red">x</b>`},
		{`<font color=red face='A"><script>' size=2>x</font>`, `<font color="red" size="2">x</font>`},
		{`<font color="#FF0000" face="Arial, 'Times New Roman'" size="+1">x</font>`, `<font color="#FF0000" face="Arial, 'Times New Roman'" size="+1">x</font>`},
		{`<font color="url(x)" face="a\b" size="9999">x</font>`, `<font>x</font>`},
		{`<a href="https://x/?a=1&amp;b=2">x</a>`, `<a href="https://x/?a=1&amp;b=2">x</a>`},
		{`<a href="java&Tab;script&colon;alert(1)">x</a>`, `<a>x</a>`},
		{`<a href="&#106;avascript:alert(1)">x</a>`, `<a>x</a>`},
		{`<b href="https://x">x</b>`, `<b>x</b>`},
		{`<!-- <script> -->`, `&lt;!-- &lt;script&gt; --&gt;`},
		{`<img src=x onerror=alert(1) `, `&lt;img src=x onerror=alert(1) `},
		// Markup must not leak out of, or close, the object's own element.
		{`</div><b><i>x`, `&lt;/div&gt;<b><i>x</i></b>`},
		{`</b>x<b><i>y</b>z</i>`, `x<b><i>y</i></b>z`},
	} {
		want := ">" + tc.want + "</div>"
		for _, obj := range []preview.PreparedObject{
			{Kind: preview.ObjectTypeHtml, Width: 100, Height: 20, Text: tc.in},
			{Kind: preview.ObjectTypeText, TextRenderType: 1, Width: 100, Height: 20, Text: tc.in},
			{Kind: preview.ObjectTypeText, TextRenderType: 2, Width: 100, Height: 20, Text: tc.in},
		} {
			pp := buildPage([]preview.PreparedObject{obj})
			if out := exportSanitized(t, pp, true); !strings.Contains(out, want) {
				t.Errorf("kind %v: %q: want %q in\n%s", obj.Kind, tc.in, want, out)
			}
			// Default: written as is, like C#.
			if out := exportSanitized(t, pp, false); !strings.Contains(out, ">"+tc.in+"</div>") {
				t.Errorf("kind %v: %q: default output is not raw", obj.Kind, tc.in)
			}
		}
	}
}

func TestSanitizeHTML_RTF(t *testing.T) {
	pp := buildPage([]preview.PreparedObject{{
		Kind: preview.ObjectTypeRTF, Width: 100, Height: 20, Text: `{\rtf1 {\b ok}\'3cscript\'3ealert(1)}`,
	}})
	out := exportSanitized(t, pp, true)
	if strings.Contains(out, "<script") || !strings.Contains(out, "<b>ok</b>") {
		t.Errorf("unexpected output: %s", out)
	}
}

func TestSanitizeHTML_SVG(t *testing.T) {
	const svg = `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`
	pp := preview.New()
	pp.AddPage(800, 600, 1)
	idx := pp.BlobStore.Add("svg", []byte(svg))
	if err := pp.AddBand(&preview.PreparedBand{Height: 50, Objects: []preview.PreparedObject{
		{Kind: preview.ObjectTypeSVG, Width: 50, Height: 50, BlobIdx: idx},
	}}); err != nil {
		t.Fatal(err)
	}
	if out := exportSanitized(t, pp, true); strings.Contains(out, "<svg") || !strings.Contains(out, `<img src="data:image/svg+xml;base64,PHN2Zy`) {
		t.Errorf("SVG should be an <img>: %s", out)
	}
	if out := exportSanitized(t, pp, false); !strings.Contains(out, ">"+svg+"</div>") {
		t.Errorf("default: SVG should be inline: %s", out)
	}
}

func TestFontName_CannotBreakOutOfCSS(t *testing.T) {
	pp := buildPage([]preview.PreparedObject{{
		Kind: preview.ObjectTypeText, Width: 100, Height: 20, Text: "x",
		Font: style.Font{Name: `Ari\al";}--></style><script>'x'{`, Size: 10},
	}})
	for _, inline := range []bool{false, true} {
		exp := html.NewExporter()
		exp.InlineStyles = inline
		var buf bytes.Buffer
		if err := exp.Export(pp, &buf); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(buf.String(), "font-family:Arial--stylescriptx;") {
			t.Errorf("inline=%v: font name not cleaned: %s", inline, buf.String())
		}
	}
}

func TestSanitizeHTML_Style(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"color:red", "color:red"},
		{" COLOR : #F00 ; Background-Color: rgba(1, 2, 3, 0.5);", "color:#F00;background-color:rgba(1, 2, 3, 0.5)"},
		{"color:rgb(1,2,3)", "color:rgb(1,2,3)"},
		{"font-family:'Times New Roman', \"ＭＳ ゴシック\", serif", "font-family:'Times New Roman', &quot;ＭＳ ゴシック&quot;, serif"},
		{"font-size:12.5pt;font-weight:700;font-style:italic", "font-size:12.5pt;font-weight:700;font-style:italic"},
		{"font-size:120%;font-weight:bold", "font-size:120%;font-weight:bold"},
		{"text-decoration:underline line-through;text-align:right", "text-decoration:underline line-through;text-align:right"},
		// Everything that is not on the list goes.
		{"position:fixed;z-index:9;top:0;transform:scale(9);display:none;color:red", "color:red"},
		{"background:url(https://evil)", ""},
		{"background-image:url(https://evil)", ""},
		{"background-color:url(https://evil)", ""},
		{"color:u\\72l(https://evil)", ""},
		{"color:var(--x)", ""},
		{"color:expression(alert(1))", ""},
		{"width:expression(alert(1))", ""},
		{"color:red/**/", ""},
		{"/**/color:red", ""},
		{"co\\6cor:red", ""},
		{"color:re\x01d", ""},
		{"color:a\nb", ""},
		{"font-family:url(x)", ""},
		{"font-family:'a;position:fixed", ""},
		{"font-family:'a\";position:fixed", ""},
		{"font-size:calc(1px)", ""},
		{"color:&quot;", ""},
		{"color:red&#59;position:fixed", "color:red"},
		{"color", ""},
		{"color:", ""},
	} {
		in := `<b style="` + strings.ReplaceAll(tc.in, `"`, "&quot;") + `">x</b>`
		want := `<b>x</b></div>`
		if tc.want != "" {
			want = `<b style="` + tc.want + `">x</b></div>`
		}
		out := exportSanitized(t, buildPage([]preview.PreparedObject{
			{Kind: preview.ObjectTypeHtml, Width: 100, Height: 20, Text: in},
		}), true)
		if !strings.Contains(out, want) {
			t.Errorf("%q: want %q in\n%s", tc.in, want, out[strings.LastIndex(out, "<b"):])
		}
	}
}
