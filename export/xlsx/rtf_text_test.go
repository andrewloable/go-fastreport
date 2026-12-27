package xlsx

import (
	"testing"

	"github.com/andrewloable/go-fastreport/preview"
)

func TestObjectText_RTF(t *testing.T) {
	obj := preview.PreparedObject{Kind: preview.ObjectTypeRTF, Text: `{\rtf1\ansi {\b caf\'e9}\par two\par}`}
	if got, want := objectText(obj), "café\ntwo"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
