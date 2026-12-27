package serial

import (
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/andrewloable/go-fastreport/report"
	"github.com/andrewloable/go-fastreport/utils"
)

// Reader implements report.Reader and decodes objects from FRX XML.
//
// Usage pattern:
//
//	r := serial.NewReader(src)
//	typeName, ok := r.ReadObjectHeader()
//	// typeName is the XML element name (e.g. "Report")
//	// r.ReadStr / r.ReadInt / … read attributes of that element
//	// r.NextChild() advances to each nested child element
type Reader struct {
	dec *xml.Decoder

	// current element name (set by ReadObjectHeader / NextChild)
	curName string

	// attrs holds the attributes of the current element
	attrs map[string]string

	// read holds the names of the attributes in attrs that were asked for.
	read map[string]bool

	// depth tracks the nesting level of the element whose attributes are
	// in attrs.  When NextChild is called we scan forward at depth+1.
	depth int

	// childDepth is the depth of children we are currently iterating over.
	childDepth int

	// done signals that NextChild found an end element before any child start.
	done bool

	// skipped is set to true by SkipElement so that FinishChild knows it
	// does not need to call skipRemainingContent again.
	skipped bool

	// stack of saved states for nested NextChild calls (not needed for the
	// basic interface, but kept for correctness when readers are composed).
	stateStack []readerState

	// seenFirstChild tracks whether NextChild has been called at least once
	// for the current element.
	seenFirstChild bool

	// err is the first XML error met while reading inside an element.
	err error

	// warnings lists the elements that the caller could not load. It is shared
	// with the readers created by ElementReader.
	warnings *[]string
}

type readerState struct {
	curName        string
	attrs          map[string]string
	read           map[string]bool
	depth          int
	childDepth     int
	done           bool
	skipped        bool
	seenFirstChild bool
}

// NewReader creates a Reader that reads FRX XML from r.
func NewReader(r io.Reader) *Reader {
	return &Reader{
		dec:      xml.NewDecoder(r),
		attrs:    make(map[string]string),
		warnings: new([]string),
	}
}

// NewReaderWithPassword creates a Reader that transparently decrypts the
// stream if it begins with the FastReport "rij" encryption signature.
// If the stream is not encrypted the password is ignored.
// Returns an error only if the stream cannot be read or decryption fails.
func NewReaderWithPassword(r io.Reader, password string) (*Reader, bool, error) {
	plain, encrypted, err := utils.PeekAndDecrypt(r, password)
	if err != nil {
		return nil, false, err
	}
	return NewReader(plain), encrypted, nil
}

// Err returns the first XML error met by NextChild, ReadInnerText, SkipElement
// or FinishChild, or nil. NextChild returns ("", false) both at the end of the
// element and on malformed input; callers use Err to tell the two apart.
func (r *Reader) Err() error { return r.err }

// AddWarning records that the current element could not be loaded. The entry
// holds the element's type, its Name attribute if present, and reason.
func (r *Reader) AddWarning(reason string) {
	what := r.curName
	if name := r.ReadStr("Name", ""); name != "" {
		what += fmt.Sprintf(" %q", name)
	}
	*r.warnings = append(*r.warnings, what+": "+reason)
}

// Warnings returns the entries added with AddWarning.
func (r *Reader) Warnings() []string { return *r.warnings }

// setErr records err unless an earlier error is already recorded. The document
// ending inside an open element is an unexpected EOF.
func (r *Reader) setErr(err error) error {
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	if r.err == nil {
		r.err = err
	}
	return err
}

// ReadObjectHeader reads the next XML start element and returns its type name.
// It populates the internal attribute map so that ReadStr/ReadInt/… work.
// Returns ("", false) at EOF or on error.
func (r *Reader) ReadObjectHeader() (typeName string, ok bool) {
	for {
		tok, err := r.dec.Token()
		if err != nil {
			return "", false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			r.curName = t.Name.Local
			r.attrs = attrsToMap(t.Attr)
			r.read = nil
			r.depth = int(r.dec.InputOffset()) // not the real depth; use a counter instead
			// We track depth via a separate counter maintained in the struct.
			// Reset child tracking.
			r.seenFirstChild = false
			r.done = false
			return r.curName, true
		case xml.EndElement:
			return "", false
		}
		// Skip other tokens (ProcInst, CharData, etc.)
	}
}

// attr returns the named attribute and notes that it was asked for.
func (r *Reader) attr(name string) (string, bool) {
	v, ok := r.attrs[name]
	if ok {
		if r.read == nil {
			r.read = make(map[string]bool, len(r.attrs))
		}
		r.read[name] = true
	}
	return v, ok
}

// KeepUnsupported stores the attributes of the current element that nobody
// asked for, and child elements that could not be loaded, on obj. Saving obj
// writes them again, so a report does not lose what this library does not
// implement. Call it after obj.Deserialize.
func (r *Reader) KeepUnsupported(obj any, children ...*Element) {
	h, ok := obj.(interface {
		unsupportedHolder
		SetUnsupported(*report.Unsupported)
	})
	if !ok {
		return
	}
	u := h.Unsupported()
	add := func() *report.Unsupported {
		if u == nil {
			u = &report.Unsupported{Attrs: make(map[string]string)}
			h.SetUnsupported(u)
		}
		return u
	}
	for name, value := range r.attrs {
		if !r.read[name] {
			add().Attrs[name] = value
		}
	}
	for _, c := range children {
		add().Children = append(u.Children, c)
	}
}

// KeepChild moves past the current element and keeps its source on parent,
// which writes it again when the report is saved.
func (r *Reader) KeepChild(parent any) {
	el := r.ReadElement()
	_ = r.FinishChild()
	r.KeepUnsupported(parent, el)
}

// KeepUnknownChild does the same as KeepChild for an element whose type is not
// supported, and adds a warning.
func (r *Reader) KeepUnknownChild(parent any) {
	r.AddWarning("unsupported type, skipped")
	r.KeepChild(parent)
}

// ReadChildren reads the child elements of obj with everything they contain.
func (r *Reader) ReadChildren(parent report.Base) {
	type hasObjects interface {
		Objects() *report.ObjectCollection
	}
	container, isContainer := parent.(hasObjects)
	// Prefer AddChild (from report.Parent) when available. AddChild is aware of
	// special children like ChildBand (sets b.child) vs regular objects
	// (appended to b.objects).  Direct Objects().Add() would bypass this
	// routing and always append to the objects slice.
	parentAdder, hasAddChild := parent.(report.Parent)

	for {
		childType, ok := r.NextChild()
		if !ok {
			break
		}
		// Give the parent object a chance to handle the child itself (e.g.
		// TextObject handles its own <Highlight> children this way).
		if cd, isCD := parent.(report.ChildDeserializer); isCD {
			if cd.DeserializeChild(childType, r) {
				_ = r.FinishChild()
				continue
			}
		}
		child, err := DefaultRegistry.Create(childType)
		if err != nil || !hasAddChild && !isContainer {
			r.KeepUnknownChild(parent)
			continue
		}
		if err := child.Deserialize(r); err != nil {
			r.AddWarning(err.Error())
		}
		r.KeepUnsupported(child)
		r.ReadChildren(child)
		_ = r.FinishChild()

		if hasAddChild {
			parentAdder.AddChild(child)
		} else if isContainer {
			container.Objects().Add(child)
		}
	}
}

// ReadStr reads the named attribute, returning def if absent.
func (r *Reader) ReadStr(name, def string) string {
	v, ok := r.attr(name)
	if !ok {
		return def
	}
	return v
}

// ReadInt reads the named attribute as an int, returning def if absent or
// unparseable.
func (r *Reader) ReadInt(name string, def int) int {
	v, ok := r.attr(name)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

// ReadBool reads the named attribute as a bool, returning def if absent.
// Accepts "true" / "1" as true; anything else as false.
func (r *Reader) ReadBool(name string, def bool) bool {
	v, ok := r.attr(name)
	if !ok {
		return def
	}
	return v == "1" || strings.EqualFold(v, "true")
}

// ReadFloat reads the named attribute as a float32, returning def if absent or
// unparseable.
func (r *Reader) ReadFloat(name string, def float32) float32 {
	v, ok := r.attr(name)
	if !ok {
		return def
	}
	f, err := strconv.ParseFloat(v, 32)
	if err != nil {
		return def
	}
	return float32(f)
}

// ReadDouble reads the named attribute as a float64, returning def if absent or
// unparseable. Mirrors C# FRReader.ReadDouble.
func (r *Reader) ReadDouble(name string, def float64) float64 {
	v, ok := r.attr(name)
	if !ok {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return def
	}
	return f
}

// HasProperty reports whether the named attribute exists in the current element.
// Mirrors C# FRReader.HasProperty (used to distinguish absent from zero-value).
func (r *Reader) HasProperty(name string) bool {
	_, ok := r.attr(name)
	return ok
}

// NextChild advances to the next immediate child element of the current object.
// It returns the child's type name and true, or ("", false) when there are no
// more children (or if the end tag of the parent is reached).
//
// After NextChild returns (typeName, true) the caller should read the child's
// attributes via ReadStr/ReadInt/… and recurse into its own children via
// another NextChild loop.  Call FinishChild when done with a child.
//
// NextChild satisfies report.Reader.
func (r *Reader) NextChild() (typeName string, ok bool) {
	for {
		tok, err := r.dec.Token()
		if err != nil {
			_ = r.setErr(err)
			r.done = true
			return "", false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			// Save state so FinishChild (or a nested call) can restore it.
			r.stateStack = append(r.stateStack, readerState{
				curName:        r.curName,
				attrs:          r.attrs,
				read:           r.read,
				depth:          r.depth,
				childDepth:     r.childDepth,
				done:           r.done,
				skipped:        r.skipped,
				seenFirstChild: r.seenFirstChild,
			})
			r.curName = t.Name.Local
			r.attrs = attrsToMap(t.Attr)
			r.read = nil
			r.seenFirstChild = false
			r.done = false
			r.skipped = false
			return r.curName, true
		case xml.EndElement:
			// End of parent element — no more children.
			r.done = true
			return "", false
		}
		// Skip whitespace / comments.
	}
}

// FinishChild must be called after processing a child returned by NextChild.
// It skips any remaining content of the child element and restores the parent
// reader state so that NextChild can continue to the next sibling.
func (r *Reader) FinishChild() error {
	if len(r.stateStack) == 0 {
		return fmt.Errorf("serial: FinishChild called without matching NextChild")
	}
	// Skip any unread content inside the child, unless:
	//   - SkipElement already consumed the entire element (skipped=true), or
	//   - NextChild already consumed the parent's end element (done=true).
	// In the done=true case the end tag was consumed by the last NextChild
	// call that returned ("", false), so there is nothing left to skip.
	if !r.skipped && !r.done {
		if err := r.skipRemainingContent(); err != nil {
			return err
		}
	}
	// Restore parent state.
	top := r.stateStack[len(r.stateStack)-1]
	r.stateStack = r.stateStack[:len(r.stateStack)-1]
	r.curName = top.curName
	r.attrs = top.attrs
	r.read = top.read
	r.depth = top.depth
	r.childDepth = top.childDepth
	r.done = top.done
	r.skipped = top.skipped
	r.seenFirstChild = top.seenFirstChild
	return nil
}

// SkipElement skips all remaining tokens until the matching end element for
// the element that was most recently started.  Used when the caller does not
// want to process a child.  After SkipElement, call FinishChild to restore
// the parent state.
func (r *Reader) SkipElement() error {
	if err := r.skipRemainingContent(); err != nil {
		return err
	}
	r.skipped = true
	return nil
}

// ReadInnerText reads and returns the text content of the current element,
// consuming all tokens up to and including the end element. After calling this,
// the caller should call FinishChild. Sets skipped=true so FinishChild won't
// try to skip again.
// This is used for elements like <ScriptText> that contain CDATA/text content
// rather than attributes or child elements.
func (r *Reader) ReadInnerText() string {
	var buf strings.Builder
	depth := 1
	for depth > 0 {
		tok, err := r.dec.Token()
		if err != nil {
			_ = r.setErr(err)
			break
		}
		switch t := tok.(type) {
		case xml.CharData:
			buf.Write(t)
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
		}
	}
	r.skipped = true
	return buf.String()
}

// CurrentName returns the element name of the most recently read element.
func (r *Reader) CurrentName() string {
	return r.curName
}

// ── internal helpers ──────────────────────────────────────────────────────────

func attrsToMap(attrs []xml.Attr) map[string]string {
	m := make(map[string]string, len(attrs))
	for _, a := range attrs {
		m[a.Name.Local] = a.Value
	}
	return m
}

// skipRemainingContent reads and discards tokens until the end element that
// closes the current element depth is consumed.
func (r *Reader) skipRemainingContent() error {
	depth := 1
	for depth > 0 {
		tok, err := r.dec.Token()
		if err != nil {
			return r.setErr(err)
		}
		switch tok.(type) {
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
		}
	}
	return nil
}
