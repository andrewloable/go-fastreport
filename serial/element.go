package serial

import (
	"encoding/xml"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/andrewloable/go-fastreport/report"
)

// Element is an XML element read into memory with everything it contains.
type Element struct {
	Name     string
	Attrs    map[string]string
	Children []*Element
	Text     string
}

// TypeName returns the element name.
func (e *Element) TypeName() string { return e.Name }

// Serialize writes e with everything it contains.
func (e *Element) Serialize(w report.Writer) error {
	for _, name := range slices.Sorted(maps.Keys(e.Attrs)) {
		w.WriteStr(name, e.Attrs[name])
	}
	if sw, ok := w.(*Writer); ok && strings.TrimSpace(e.Text) != "" {
		sw.stack[len(sw.stack)-1].text = e.Text
	}
	for _, child := range e.Children {
		if err := w.WriteObject(child); err != nil {
			return err
		}
	}
	return nil
}

// Deserialize does nothing: an Element is read with Reader.ReadElement.
func (e *Element) Deserialize(report.Reader) error { return nil }

// Clone returns a deep copy of e.
func (e *Element) Clone() *Element {
	c := &Element{Name: e.Name, Attrs: maps.Clone(e.Attrs), Text: e.Text}
	for _, child := range e.Children {
		c.Children = append(c.Children, child.Clone())
	}
	return c
}

// ReadElement reads the current element with all its content. Like
// ReadInnerText it consumes the element; the caller then calls FinishChild.
// On malformed XML it returns what was read so far and Err reports the error.
func (r *Reader) ReadElement() *Element {
	root := &Element{Name: r.curName, Attrs: r.attrs}
	open := []*Element{root}
	for len(open) > 0 {
		tok, err := r.dec.Token()
		if err != nil {
			_ = r.setErr(err)
			break
		}
		top := open[len(open)-1]
		switch t := tok.(type) {
		case xml.StartElement:
			child := &Element{Name: t.Name.Local, Attrs: attrsToMap(t.Attr)}
			top.Children = append(top.Children, child)
			open = append(open, child)
		case xml.CharData:
			top.Text += string(t)
		case xml.EndElement:
			open = open[:len(open)-1]
		}
	}
	r.skipped = true
	return root
}

// ElementReader returns a Reader positioned on e, as if e had just been
// returned by NextChild. Warnings added to it are added to r as well.
func (r *Reader) ElementReader(e *Element) *Reader {
	tokens := elementTokens(nil, e)
	er := &Reader{dec: xml.NewTokenDecoder(&tokens), warnings: r.warnings}
	er.ReadObjectHeader()
	return er
}

// tokenList implements xml.TokenReader.
type tokenList []xml.Token

func (l *tokenList) Token() (xml.Token, error) {
	if len(*l) == 0 {
		return nil, io.EOF
	}
	tok := (*l)[0]
	*l = (*l)[1:]
	return tok, nil
}

func elementTokens(list tokenList, e *Element) tokenList {
	start := xml.StartElement{Name: xml.Name{Local: e.Name}}
	for name, value := range e.Attrs {
		start.Attr = append(start.Attr, xml.Attr{Name: xml.Name{Local: name}, Value: value})
	}
	list = append(list, start)
	if e.Text != "" {
		list = append(list, xml.CharData(e.Text))
	}
	for _, child := range e.Children {
		list = elementTokens(list, child)
	}
	return append(list, start.End())
}
