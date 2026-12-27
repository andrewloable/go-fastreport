package preview_test

import (
	"bytes"
	"reflect"
	"testing"
	"time"

	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/style"
)

// engineBackgroundCSS has the form that engine/objects.go writes.
const engineBackgroundCSS = "background: url('data:image/Png;base64,aGk=') no-repeat !important;-webkit-print-color-adjust:exact;"

// fill sets v and everything below it to non-zero values.
func fill(t *testing.T, v reflect.Value) {
	t.Helper()
	switch v.Kind() {
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int:
		v.SetInt(3)
	case reflect.Uint8:
		v.SetUint(7)
	case reflect.Float32:
		v.SetFloat(1.5)
	case reflect.String:
		v.SetString("s")
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(t, v.Elem())
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 2, 2))
		fallthrough
	case reflect.Array:
		for i := range v.Len() {
			fill(t, v.Index(i))
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if !v.Type().Field(i).IsExported() {
				t.Fatalf("%s.%s is not exported", v.Type(), v.Type().Field(i).Name)
			}
			fill(t, v.Field(i))
			if v.Type().Field(i).Name == "BackgroundCSS" {
				v.Field(i).SetString(engineBackgroundCSS)
			}
		}
	case reflect.Interface:
		if v.NumMethod() == 0 { // Value any
			v.Set(reflect.ValueOf(1.5))
			return
		}
		var f style.Fill = &style.LinearGradientFill{Angle: 45}
		v.Set(reflect.ValueOf(f))
	default:
		t.Fatalf("no value for %s", v.Type())
	}
}

func saveLoad(t *testing.T, pp *preview.PreparedPages) *preview.PreparedPages {
	t.Helper()
	var buf bytes.Buffer
	if err := pp.Save(&buf); err != nil {
		t.Fatal(err)
	}
	loaded, err := preview.Load(&buf)
	if err != nil {
		t.Fatal(err)
	}
	return loaded
}

// Every exported field of a page, its bands, objects and watermark must survive
// Save and Load. A field added to these structs but not to fpx.go fails here.
func TestFPX_KeepsAllFields(t *testing.T) {
	pp := preview.New()
	pp.AddPage(1, 1, 1)
	fill(t, reflect.ValueOf(pp.GetPage(0)).Elem())
	want := pp.GetPage(0)
	got := saveLoad(t, pp).GetPage(0)
	if reflect.DeepEqual(got, want) {
		return
	}
	diff := func(name string, g, w any) {
		gv, wv := reflect.ValueOf(g), reflect.ValueOf(w)
		for i := range wv.NumField() {
			if !reflect.DeepEqual(gv.Field(i).Interface(), wv.Field(i).Interface()) {
				t.Errorf("%s.%s is lost or changed", name, wv.Type().Field(i).Name)
			}
		}
	}
	diff("PreparedPage", *got, *want)
	diff("PreparedBand", *got.Bands[0], *want.Bands[0])
	diff("PreparedObject", got.Bands[0].Objects[0], want.Bands[0].Objects[0])
}

func TestFPX_KeepsValueTypes(t *testing.T) {
	values := []any{nil, int64(5), 2.5, time.Date(2024, 3, 5, 14, 7, 9, 0, time.UTC)}
	pp := preview.New()
	pp.AddPage(1, 1, 1)
	band := &preview.PreparedBand{Name: "b"}
	for _, v := range values {
		band.Objects = append(band.Objects, preview.PreparedObject{Value: v})
	}
	_ = pp.AddBand(band)
	for i, o := range saveLoad(t, pp).GetPage(0).Bands[0].Objects {
		if o.Value != values[i] {
			t.Errorf("got %#v, want %#v", o.Value, values[i])
		}
	}
}

func TestFPX_FillTypesAndMissingBorderLines(t *testing.T) {
	fills := []style.Fill{
		nil, &style.SolidFill{}, &style.LinearGradientFill{Angle: 1}, &style.GlassFill{Blend: 1},
		&style.HatchFill{Style: 2}, &style.PathGradientFill{Style: 1}, &style.TextureFill{ImageData: []byte{1}},
	}
	pp := preview.New()
	pp.AddPage(1, 1, 1)
	band := &preview.PreparedBand{Name: "b"}
	for _, f := range append(fills, &style.NoneFill{}) {
		band.Objects = append(band.Objects, preview.PreparedObject{PolyFill: f})
	}
	_ = pp.AddBand(band)
	objs := saveLoad(t, pp).GetPage(0).Bands[0].Objects
	for i, f := range fills {
		if !reflect.DeepEqual(objs[i].PolyFill, f) {
			t.Errorf("fill %T: got %#v", f, objs[i].PolyFill)
		}
	}
	if f := objs[len(fills)].PolyFill; f == nil || !f.IsTransparent() {
		t.Errorf("NoneFill: got %#v, want a transparent fill", f)
	}
	if objs[0].Border != (style.Border{}) {
		t.Errorf("empty border: got %#v", objs[0].Border)
	}
}

// The HTML exporter writes BackgroundCSS into a <style> element unescaped.
func TestFPX_DropsForeignBackgroundCSS(t *testing.T) {
	for _, css := range []string{
		"</style><script>alert(1)</script>",
		engineBackgroundCSS + "}</style><script>alert(1)</script>",
		"background: url('data:image/Png;base64,') no-repeat;position:fixed",
		engineBackgroundCSS + "\n",
	} {
		pp := preview.New()
		pp.AddPage(1, 1, 1)
		_ = pp.AddBand(&preview.PreparedBand{BackgroundCSS: css, Objects: []preview.PreparedObject{{BackgroundCSS: css}}})
		b := saveLoad(t, pp).GetPage(0).Bands[0]
		if b.BackgroundCSS != "" || b.Objects[0].BackgroundCSS != "" {
			t.Errorf("kept %q", css)
		}
	}
}
