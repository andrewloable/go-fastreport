package pdf

// go-fastreport-5ele0: the CIDFont dict must embed a real per-glyph /W width
// array (not just a hardcoded /DW default), or PDF readers space every glyph
// as if it were the same width.

import (
	"bytes"
	"strings"
	"testing"
)

func TestPDFFontManager_BuildGlyphWidths_VariesPerGlyph(t *testing.T) {
	w := NewWriter()
	fm := NewPDFFontManager(w)

	alias := fm.RegisterFont("Arial", false, false)
	// "Wi " mixes a wide capital, a narrow lowercase letter, and a space so
	// their advance widths must differ if per-glyph metrics are used.
	fm.EncodeText(alias, "Wi ")

	ef := fm.lookupFont(alias)
	if ef == nil {
		t.Fatal("lookupFont returned nil for registered alias")
	}

	arr := fm.buildGlyphWidths(ef)
	if arr == nil {
		t.Fatal("buildGlyphWidths returned nil; expected a populated /W array")
	}
	if arr.Len() < 2 {
		t.Fatalf("expected at least 2 glyph width entries (CID+width pairs), got array len %d", arr.Len())
	}

	var buf bytes.Buffer
	if _, err := arr.WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	rendered := buf.String()

	fields := strings.Fields(strings.Trim(rendered, "[]"))
	// fields alternate: CID [ width ] CID [ width ] ...
	var widths []string
	for i := 0; i < len(fields); i++ {
		if fields[i] == "[" && i+1 < len(fields) {
			widths = append(widths, fields[i+1])
		}
	}
	if len(widths) < 2 {
		t.Fatalf("could not parse at least 2 widths out of rendered array: %q", rendered)
	}
	allSame := true
	for _, w := range widths[1:] {
		if w != widths[0] {
			allSame = false
			break
		}
	}
	if allSame {
		t.Errorf("all glyph widths are identical (%q); expected per-glyph metrics to vary across %q", widths[0], "Wi ")
	}
}

func TestPDFFontManager_FinalizeFont_UsesFullEmDefaultWidth(t *testing.T) {
	w := NewWriter()
	fm := NewPDFFontManager(w)
	alias := fm.RegisterFont("Arial", false, false)
	fm.EncodeText(alias, "A")
	fm.Finalize()

	ef := fm.lookupFont(alias)
	if ef == nil || ef.fontObj == nil {
		t.Fatal("Finalize did not populate fontObj")
	}

	var buf bytes.Buffer
	if err := w.Write(&buf); err != nil {
		t.Fatalf("Write: %v", err)
	}
	body := buf.String()

	if strings.Contains(body, "/DW 500") {
		t.Error("found hardcoded /DW 500 in output; expected the 1000-unit em default, not the old broken default")
	}
	if !strings.Contains(body, "/DW 1000") {
		t.Error("expected /DW 1000 (full em default width) in CIDFont dict")
	}
	if !strings.Contains(body, "/W [") {
		t.Error("expected a /W per-glyph width array in the CIDFont dict")
	}
}
