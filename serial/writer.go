// Package serial provides FRX serialization and deserialization utilities for go-fastreport.
package serial

import (
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"

	"github.com/andrewloable/go-fastreport/report"
)

// TypeNamer is an optional interface that report objects may implement to
// provide their FRX element name during serialization.  If an object does not
// implement TypeNamer, WriteObject falls back to the Go type name (without the
// package prefix).
type TypeNamer interface {
	TypeName() string
}

// Writer implements report.Writer and encodes objects as FRX XML.
//
// FRX format: each object is an XML element whose tag is the object's type
// name; properties are XML attributes on that element; child objects are
// nested elements.
//
// Example output:
//
//	<?xml version="1.0" encoding="utf-8"?>
//	<Report>
//	  <ReportPage Name="Page1" Width="850" Height="1169">
//	    <DataBand Name="Data1" Height="50">
//	      <TextObject Name="Text1" Left="0" Top="0" Width="200" Height="30" Text="Hello"/>
//	    </DataBand>
//	  </ReportPage>
//	</Report>
//
// The writer satisfies report.Writer.
type Writer struct {
	enc   *xml.Encoder
	w     io.Writer
	stack []*node // open elements
}

// node is an element that is still being built. Like the XmlItem tree of the C#
// FRWriter, it is written when it is complete, so an object may write
// attributes after its children.
type node struct {
	name     string
	attrs    []xml.Attr
	children []*node
	text     string
}

// NewWriter creates a Writer that writes FRX XML to w.
func NewWriter(w io.Writer) *Writer {
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	return &Writer{enc: enc, w: w}
}

// WriteHeader writes the XML processing instruction header.
// Call this once before the first WriteObject / BeginObject.
func (w *Writer) WriteHeader() error {
	_, err := io.WriteString(w.w, `<?xml version="1.0" encoding="utf-8"?>`)
	return err
}

// BeginObject opens a new XML element with the given type name.
// All subsequent WriteStr/WriteInt/WriteBool/WriteFloat calls set attributes
// of this element until EndObject or a nested BeginObject is called.
func (w *Writer) BeginObject(name string) error {
	n := &node{name: name}
	if len(w.stack) > 0 {
		top := w.stack[len(w.stack)-1]
		top.children = append(top.children, n)
	}
	w.stack = append(w.stack, n)
	return nil
}

// EndObject closes the innermost open element. Closing the outermost one
// writes it with all its content.
func (w *Writer) EndObject() error {
	if len(w.stack) == 0 {
		return fmt.Errorf("serial: EndObject called with empty stack")
	}
	top := w.stack[len(w.stack)-1]
	w.stack = w.stack[:len(w.stack)-1]
	if len(w.stack) > 0 {
		return nil
	}
	return w.encode(top)
}

func (w *Writer) encode(n *node) error {
	start := xml.StartElement{Name: xml.Name{Local: n.name}, Attr: n.attrs}
	if err := w.enc.EncodeToken(start); err != nil {
		return err
	}
	if n.text != "" {
		if err := w.enc.EncodeToken(xml.CharData(n.text)); err != nil {
			return err
		}
	}
	for _, child := range n.children {
		if err := w.encode(child); err != nil {
			return err
		}
	}
	return w.enc.EncodeToken(start.End())
}

// WriteObject writes obj as a child XML element.
// The element name is determined by:
//  1. obj implementing TypeNamer, or
//  2. the bare Go type name (last component after any ".").
//
// WriteObject satisfies report.Writer.
func (w *Writer) WriteObject(obj report.Serializable) error {
	return w.WriteObjectNamed(typeNameOf(obj), obj)
}

// WriteObjectNamed writes obj as a child element with an explicit element name.
// Use this when the caller knows the element name independently of the object
// (e.g., the top-level "Report" element).
func (w *Writer) WriteObjectNamed(name string, obj report.Serializable) error {
	if err := w.BeginObject(name); err != nil {
		return err
	}
	if err := obj.Serialize(w); err != nil {
		return err
	}
	if u, ok := obj.(unsupportedHolder); ok {
		if err := w.writeUnsupported(u.Unsupported()); err != nil {
			return err
		}
	}
	return w.EndObject()
}

// unsupportedHolder is implemented by report.BaseObject.
type unsupportedHolder interface {
	Unsupported() *report.Unsupported
}

// writeUnsupported adds what the reader did not understand to the current
// element. What the object wrote itself wins.
func (w *Writer) writeUnsupported(u *report.Unsupported) error {
	if u == nil {
		return nil
	}
	top := w.stack[len(w.stack)-1]
	for _, name := range slices.Sorted(maps.Keys(u.Attrs)) {
		if !slices.ContainsFunc(top.attrs, func(a xml.Attr) bool { return a.Name.Local == name }) {
			w.addAttr(name, u.Attrs[name])
		}
	}
	for _, child := range u.Children {
		if err := w.WriteObject(child); err != nil {
			return err
		}
	}
	return nil
}

// WriteElementText writes a child element whose content is text, e.g.
// <ScriptText>…</ScriptText>. Read it back with Reader.ReadInnerText.
func (w *Writer) WriteElementText(name, text string) error {
	if err := w.BeginObject(name); err != nil {
		return err
	}
	w.stack[len(w.stack)-1].text = text
	return w.EndObject()
}

// WriteStr writes a named string attribute on the current element.
func (w *Writer) WriteStr(name, value string) {
	w.addAttr(name, value)
}

// WriteInt writes a named int attribute on the current element.
func (w *Writer) WriteInt(name string, value int) {
	w.addAttr(name, strconv.Itoa(value))
}

// WriteBool writes a named bool attribute on the current element.
func (w *Writer) WriteBool(name string, value bool) {
	if value {
		w.addAttr(name, "true")
	} else {
		w.addAttr(name, "false")
	}
}

// WriteFloat writes a named float32 attribute on the current element.
// The value is formatted with the invariant (English) decimal point, matching
// the C# CultureInfo.InvariantCulture formatting used in FRWriter.
func (w *Writer) WriteFloat(name string, value float32) {
	w.addAttr(name, strconv.FormatFloat(float64(value), 'f', -1, 32))
}

// Flush flushes any buffered XML output to the underlying writer.
func (w *Writer) Flush() error {
	return w.enc.Flush()
}

// ── internal helpers ──────────────────────────────────────────────────────────

// addAttr sets an attribute of the current open element. Setting it again
// replaces the value, like C# XmlItem.SetProp: an element with the same
// attribute twice is not valid XML.
// If there is no open element the call is a no-op (defensive).
func (w *Writer) addAttr(name, value string) {
	if len(w.stack) == 0 {
		return
	}
	top := w.stack[len(w.stack)-1]
	for i := range top.attrs {
		if top.attrs[i].Name.Local == name {
			top.attrs[i].Value = value
			return
		}
	}
	top.attrs = append(top.attrs, xml.Attr{
		Name:  xml.Name{Local: name},
		Value: value,
	})
}

// typeNameOf returns the FRX element name for obj.
func typeNameOf(obj report.Serializable) string {
	if tn, ok := obj.(TypeNamer); ok {
		return tn.TypeName()
	}
	// Fall back to bare Go type name.
	name := fmt.Sprintf("%T", obj)
	// Strip pointer and package prefix: "*mypkg.Foo" → "Foo".
	for i := len(name) - 1; i >= 0; i-- {
		if name[i] == '.' {
			return name[i+1:]
		}
	}
	return name
}
