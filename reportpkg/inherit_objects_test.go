package reportpkg

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/object"
	"github.com/andrewloable/go-fastreport/report"
	"github.com/andrewloable/go-fastreport/serial"
	"github.com/andrewloable/go-fastreport/table"
)

const inheritObjectsBase = `<Report ConvertNulls="false"><ReportPage Name="P1" LeftMargin="5" TopMargin="6">` +
	`<PageHeaderBand Name="H" Height="12"/>` +
	`<DataBand Name="D" Height="10" CanGrow="true"><Sort><Sort Expression="[a]"/></Sort>` +
	`<TextObject Name="t" Left="7" Top="3" Width="40" Height="9" Text="base" Font="Tahoma, 14pt, style=Bold" TextFill.Color="Blue" BeforePrintEvent="ev"><Highlight><Condition Expression="base"/></Highlight></TextObject>` +
	`<TextObject Name="t2" Text="second"/>` +
	`<TableObject Name="tab"><TableColumn Name="c1" Width="50"/><TableRow Name="r1" Height="20"><TableCell Name="cell" Text="old" Font="Tahoma, 9pt"/></TableRow></TableObject>` +
	`</DataBand></ReportPage><ReportPage Name="P2"/></Report>`

const inheritObjectsChild = `<inherited BaseReport="base.frx"><inherited Name="P1" TopMargin="1">` +
	`<DataBand Name="First" ZOrder="0" Height="1"/>` +
	`<inherited Name="D" Height="33"><Sort><Sort Expression="[b]"/></Sort>` +
	`<inherited Name="t" Text="child"><Highlight><Condition Expression="child"/></Highlight></inherited>` +
	`<TextObject Name="new" ZOrder="1" Text="added"/><TextObject Name="last" Text="added"/>` +
	`<inherited Name="tab"><inherited Name="r1"><inherited Name="cell" Text="changed"/></inherited></inherited>` +
	`<inherited Name="gone" Text="x"/>` +
	`</inherited></inherited><ReportPage Name="P3"/></inherited>`

func names(objs []report.Base) (out []string) {
	for _, o := range objs {
		out = append(out, o.Name())
	}
	return out
}

// checkInheritedObjects verifies inheritObjectsChild applied to inheritObjectsBase.
func checkInheritedObjects(t *testing.T, r *Report) {
	t.Helper()
	var pages []string
	for _, p := range r.Pages() {
		pages = append(pages, p.Name())
	}
	if !slices.Equal(pages, []string{"P1", "P2", "P3"}) {
		t.Fatalf("pages = %v, want P1 P2 P3", pages)
	}
	p := r.Page(0)
	if p.TopMargin != 1 || p.LeftMargin != 5 || !p.Inherited() {
		t.Errorf("TopMargin %v LeftMargin %v Inherited %v", p.TopMargin, p.LeftMargin, p.Inherited())
	}
	if p.PageHeader() == nil || p.PageHeader().Height() != 12 {
		t.Error("untouched page header was lost")
	}
	if got := names(p.Bands()); !slices.Equal(got, []string{"First", "D"}) {
		t.Fatalf("bands = %v, want First D", got)
	}
	d := p.Bands()[1].(*band.DataBand)
	if d.Height() != 33 || !d.CanGrow() || d.Parent() != report.Parent(p) {
		t.Errorf("D: Height %v CanGrow %v", d.Height(), d.CanGrow())
	}
	if s := d.Sort(); len(s) != 1 || s[0].Column != "[b]" {
		t.Errorf("D: Sort = %v, want the child's only", s)
	}
	var objs []report.Base
	for i := 0; i < d.Objects().Len(); i++ {
		objs = append(objs, d.Objects().Get(i))
	}
	if got := names(objs); !slices.Equal(got, []string{"t", "new", "t2", "tab", "last"}) {
		t.Fatalf("objects of D = %v", got)
	}
	txt := objs[0].(*object.TextObject)
	if txt.Text() != "child" {
		t.Errorf("Text = %q, want child", txt.Text())
	}
	// Attributes that the child does not mention keep the base values.
	if txt.Left() != 7 || txt.Top() != 3 || txt.Font().Name != "Tahoma" || txt.Font().Size != 14 || txt.TextColor().B != 255 || txt.BeforePrintEventName != "ev" {
		t.Errorf("base values lost: Left %v Top %v Font %+v TextColor %v event %q", txt.Left(), txt.Top(), txt.Font(), txt.TextColor(), txt.BeforePrintEventName)
	}
	if h := txt.Highlights(); len(h) != 1 || h[0].Expression != "child" {
		t.Errorf("Highlights = %+v, want the child's only", h)
	}
	cell := objs[3].(*table.TableObject).Rows()[0].Cells()[0]
	if cell.Text() != "changed" || cell.Font().Size != 9 {
		t.Errorf("cell: Text %q Font %+v", cell.Text(), cell.Font())
	}
	if len(r.LoadWarnings()) != 1 {
		t.Errorf("LoadWarnings = %q, want one for the missing object", r.LoadWarnings())
	}
	if r.ConvertNulls {
		t.Error("ConvertNulls=false of the base was lost")
	}
}

func TestLoadInherited_AppliesObjectChanges(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"base.frx":       inheritObjectsBase,
		"child.frx":      inheritObjectsChild,
		"grandchild.frx": `<inherited BaseReport="child.frx" ConvertNulls="true"><inherited Name="P1"><inherited Name="D"><inherited Name="new" Text="again"/></inherited></inherited></inherited>`,
	})
	r := NewReport()
	if err := r.Load(filepath.Join(dir, "child.frx")); err != nil {
		t.Fatal(err)
	}
	checkInheritedObjects(t, r)

	if err := r.Load(filepath.Join(dir, "grandchild.frx")); err != nil {
		t.Fatal(err)
	}
	if got := r.FindObject("new").(*object.TextObject).Text(); got != "again" {
		t.Errorf("new.Text = %q, want again", got)
	}
	if got := r.FindObject("t").(*object.TextObject).Text(); got != "child" {
		t.Errorf("t.Text = %q, want child", got)
	}
	if !r.ConvertNulls {
		t.Error("ConvertNulls=true of the child was ignored")
	}
}

func TestLoadInherited_BaseFromCallbackIsNotChanged(t *testing.T) {
	base := NewReport()
	if err := base.LoadFromString(inheritObjectsBase); err != nil {
		t.Fatal(err)
	}
	dir := writeFiles(t, map[string]string{"child.frx": inheritObjectsChild})
	for range 2 { // a host may return the same base every time
		r := NewReport()
		r.OnLoadBaseReport = func(string, *Report) (*Report, error) { return base, nil }
		if err := r.Load(filepath.Join(dir, "child.frx")); err != nil {
			t.Fatal(err)
		}
		checkInheritedObjects(t, r)
	}
	if got := base.FindObject("t").(*object.TextObject).Text(); got != "base" {
		t.Errorf("base object was changed to %q", got)
	}
}

// A saved inherited report keeps the link to its base and holds only the
// differences, which give the same report when it is loaded again.
func TestSaveInherited(t *testing.T) {
	load := func(t *testing.T) (*Report, string) {
		t.Helper()
		dir := writeFiles(t, map[string]string{"base.frx": inheritObjectsBase, "child.frx": strings.Replace(inheritObjectsChild, `"base.frx"`, `".\base.frx"`, 1)})
		r := NewReport()
		if err := r.Load(filepath.Join(dir, "child.frx")); err != nil {
			t.Fatal(err)
		}
		return r, dir
	}
	complete := func(t *testing.T, r *Report) *serial.Element {
		t.Helper()
		el, err := r.saveToElement()
		if err != nil {
			t.Fatal(err)
		}
		return el
	}

	r, dir := load(t)
	text := object.NewTextObject()
	text.SetName("added")
	r.FindObject("D").(report.Parent).AddChild(text)
	r.FindObject("t2").(*object.TextObject).SetText("changed")
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "sub", "copy.frx")
	if err := r.Save(file); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<inherited BaseReport="../base.frx"`, `<inherited Name="t2" Text="changed">`, `<inherited Name="P2">`} {
		if !strings.Contains(string(saved), want) {
			t.Errorf("saved file lacks %s:\n%s", want, saved)
		}
	}
	again := NewReport()
	if err := again.Load(file); err != nil {
		t.Fatal(err)
	}
	// ZOrder only positions a new object of an inherited parent.
	var strip func(e *serial.Element)
	strip = func(e *serial.Element) {
		delete(e.Attrs, "ZOrder")
		for _, c := range e.Children {
			strip(c)
		}
	}
	want, got := complete(t, r), complete(t, again)
	strip(want)
	strip(got)
	if !equalElements(want, got) {
		t.Errorf("reloaded report differs:\n%s", saved)
	}

	// An inherited report cannot say that an object of the base is gone.
	r, _ = load(t)
	r.RemovePage(r.FindPage("P2"))
	s, err := r.SaveToString()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s, "<Report ") || strings.Contains(s, "P2") {
		t.Errorf("want a complete report without P2:\n%s", s)
	}
}
