package engine

import (
	"testing"

	"github.com/andrewloable/go-fastreport/object"
	"github.com/andrewloable/go-fastreport/reportpkg"
)

// Large whole numbers must not print with an exponent, as with C# ToString().
func TestGaugeAndBarcodeText_LargeNumber(t *testing.T) {
	e := New(reportpkg.NewReport())
	if got := e.evalGaugeText("", 1234567890); got != "1234567890" {
		t.Errorf("default: %q", got)
	}
	if got := e.evalGaugeText("1234567.0 * 10", 0); got != "12345670" {
		t.Errorf("expression: %q", got)
	}
	b := object.NewBarcodeObject()
	b.SetExpression("x")
	b.GetData(func(string) (any, error) { return 4006381333931.0, nil })
	if b.Text() != "4006381333931" {
		t.Errorf("barcode: %q", b.Text())
	}
}
