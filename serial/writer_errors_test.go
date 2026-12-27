package serial

// writer_errors_test.go — internal tests for the remaining uncovered error branches
// in writer.go. Uses package serial (not serial_test) to access unexported types.

import (
	"errors"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/report"
)

// ── alwaysFailWriter: io.Writer that always fails ─────────────────────────────

type alwaysFailWriter struct {
	err error
}

func (f *alwaysFailWriter) Write(p []byte) (int, error) {
	return 0, f.err
}

// ── EndObject: empty stack → error ────────────────────────────────────────────

func TestEndObject_EmptyStack_ReturnsError(t *testing.T) {
	var buf strings.Builder
	w := NewWriter(&buf)
	err := w.EndObject() // no preceding BeginObject
	if err == nil {
		t.Fatal("EndObject on empty stack: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "empty stack") {
		t.Errorf("error should mention empty stack: %v", err)
	}
}

// ── EndObject: write errors ───────────────────────────────────────────────────
//
// The document is written when its root element is closed. A value larger than
// the buffer of xml.Encoder reaches the failing io.Writer at once.

func TestEndObject_WriteError(t *testing.T) {
	big := strings.Repeat("X", 8000)
	for name, build := range map[string]func(w *Writer) error{
		"attribute of the root":  func(w *Writer) error { w.WriteStr("Data", big); return nil },
		"text of a child":        func(w *Writer) error { return w.WriteElementText("Child", big) },
		"object with attributes": func(w *Writer) error { return w.WriteObject(&bigSerializable{big}) },
		"named object":           func(w *Writer) error { return w.WriteObjectNamed("Child", &bigSerializable{big}) },
	} {
		w := NewWriter(&alwaysFailWriter{err: errors.New("forced write failure")})
		if err := w.BeginObject("Root"); err != nil {
			t.Fatal(err)
		}
		if err := build(w); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := w.EndObject(); err == nil {
			t.Errorf("%s: expected the write error, got nil", name)
		}
	}
}

type bigSerializable struct{ data string }

func (s *bigSerializable) TypeName() string                  { return "Big" }
func (s *bigSerializable) Serialize(w report.Writer) error   { w.WriteStr("Data", s.data); return nil }
func (s *bigSerializable) Deserialize(r report.Reader) error { return nil }

// ── attributes after children, repeated attributes ────────────────────────────

func TestWriter_AttributesAfterChildrenAndRepeated(t *testing.T) {
	var buf strings.Builder
	w := NewWriter(&buf)
	_ = w.BeginObject("Parent")
	w.WriteStr("A", "1")
	_ = w.BeginObject("Child")
	_ = w.EndObject()
	w.WriteStr("B", "2")
	w.WriteStr("A", "3")
	if err := w.EndObject(); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `<Parent A="3" B="2">`) {
		t.Errorf("got %s", buf.String())
	}
}

// ── parts that the library does not implement ─────────────────────────────────

func TestKeepUnsupported_RoundTrip(t *testing.T) {
	r := NewReader(strings.NewReader(`<Obj Name="n" Known="old" Other="x"><Odd A="1">text</Odd></Obj>`))
	r.ReadObjectHeader()
	obj := &knownObject{BaseObject: *report.NewBaseObject()}
	if err := obj.Deserialize(r); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.NextChild(); !ok {
		t.Fatal("no child")
	}
	odd := r.ReadElement()
	_ = r.FinishChild()
	r.KeepUnsupported(obj, odd)
	obj.known = "new"

	var buf strings.Builder
	w := NewWriter(&buf)
	if err := w.WriteObjectNamed("Obj", obj); err != nil {
		t.Fatal(err)
	}
	_ = w.Flush()
	for _, want := range []string{`<Obj Name="n" Known="new" Other="x">`, `<Odd A="1">text</Odd>`} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("missing %s in %s", want, buf.String())
		}
	}
}

type knownObject struct {
	report.BaseObject
	known string
}

func (o *knownObject) Serialize(w report.Writer) error {
	err := o.BaseObject.Serialize(w)
	w.WriteStr("Known", o.known)
	return err
}

func (o *knownObject) Deserialize(r report.Reader) error {
	o.known = r.ReadStr("Known", "")
	return o.BaseObject.Deserialize(r)
}
