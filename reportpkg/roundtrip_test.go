package reportpkg_test

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/data"
	xmldata "github.com/andrewloable/go-fastreport/data/xml"
	"github.com/andrewloable/go-fastreport/engine"
	"github.com/andrewloable/go-fastreport/export/html"
	"github.com/andrewloable/go-fastreport/reportpkg"
	"github.com/andrewloable/go-fastreport/utils"
)

// frxNode is one element of an FRX file.
type frxNode struct {
	tag      string
	attrs    map[string]string
	children []*frxNode
	text     string
}

// parseFRX reads an FRX document. It fails on malformed XML and on an element
// that has the same attribute twice, which encoding/xml accepts.
func parseFRX(src string) (*frxNode, error) {
	dec := xml.NewDecoder(strings.NewReader(src))
	doc := &frxNode{}
	open := []*frxNode{doc}
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		top := open[len(open)-1]
		switch t := tok.(type) {
		case xml.StartElement:
			n := &frxNode{tag: t.Name.Local, attrs: map[string]string{}}
			for _, a := range t.Attr {
				if _, dup := n.attrs[a.Name.Local]; dup {
					return nil, fmt.Errorf("<%s Name=%q>: duplicate attribute %s", n.tag, n.attrs["Name"], a.Name.Local)
				}
				n.attrs[a.Name.Local] = a.Value
			}
			top.children = append(top.children, n)
			open = append(open, n)
		case xml.CharData:
			top.text += string(t)
		case xml.EndElement:
			open = open[:len(open)-1]
		}
	}
	if len(doc.children) != 1 {
		return nil, fmt.Errorf("%d root elements", len(doc.children))
	}
	return doc.children[0], nil
}

// modernise rewrites the old notation that C# and Go read but no longer write.
func modernise(n *frxNode) {
	rename := func(from, to string, conv func(string) string) {
		if v, ok := n.attrs[from]; ok {
			delete(n.attrs, from)
			n.attrs[to] = conv(v)
		}
	}
	same := func(v string) string { return v }
	switch n.tag {
	case "Report":
		rename("ReportName", "ReportInfo.Name", same)
		rename("ReportAuthor", "ReportInfo.Author", same)
	case "PolygonObject", "PolyLineObject":
		// PolyLineObject.cs:155 and 796: "x\y\type" became "x/y", rounded to three
		// decimals; the type is not used.
		rename("PolyPoints", "PolyPoints_v2", func(v string) string {
			points := strings.Split(v, "|")
			for i, p := range points {
				if f := strings.Split(p, `\`); len(f) == 3 {
					for j, s := range f {
						v, _ := strconv.ParseFloat(s, 32)
						f[j] = strconv.FormatFloat(math.Round(v*1000)/1000, 'f', -1, 64)
					}
					points[i] = f[0] + "/" + f[1]
				}
			}
			return strings.Join(points, "|")
		})
	case "ReportTitle", "ReportSummary", "PageHeader", "PageFooter", "ColumnHeader", "ColumnFooter", "Data", "GroupHeader", "GroupFooter":
		n.tag += "Band"
	}
	for _, c := range n.children {
		modernise(c)
	}
}

// sameValue compares two attribute values by meaning: C# itself writes a color
// as a name, as "r, g, b" or as "#AARRGGBB", depending on how it was set.
func sameValue(attr, a, b string) bool {
	if a == b {
		return true
	}
	if strings.HasSuffix(attr, "Color") {
		ca, errA := utils.ParseColor(a)
		cb, errB := utils.ParseColor(b)
		return errA == nil && errB == nil && ca == cb
	}
	if strings.EqualFold(a, b) && (b == "true" || b == "false") {
		return true
	}
	fa, errA := strconv.ParseFloat(a, 32)
	fb, errB := strconv.ParseFloat(b, 32)
	return errA == nil && errB == nil && fa == fb
}

// redundant lists attributes that a sample states although the value is the C#
// default, which C# leaves out as well when it saves.
var redundant = map[string]string{
	"ReportPage.PaperWidth":  "210", // ReportPage.cs, the constructor
	"ReportPage.PaperHeight": "297",
	"DataBand.DataSource":    "", // no data source
	"TextObject.Left":        "0",
	"TextObject.Top":         "0",
}

// added lists what saving adds, with the only value that is accepted. "*" stands
// for any value.
var added = map[string]string{
	// C# writes these also when they are the default, because the default font
	// depends on the machine or on the Config: TextObject.cs, Watermark.cs, Style.cs.
	"TextObject.Font":           "Arial, 10pt",
	"TableCell.Font":            "Arial, 10pt",
	"Style.Font":                "Arial, 10pt",
	"ReportPage.Watermark.Font": "Arial, 60pt",
	// C# compares the format with GeneralFormat, which has no such property.
	"TextObject.Format.DecimalDigits": "2",
	"TableCell.Format.DecimalDigits":  "2",
	// C# compares the barcode with Barcode39, so every property that Barcode39
	// lacks is written (BarcodeObject.cs, Barcode*.cs: "c == null || ...").
	"BarcodeObject.Barcode.Angle":          "0",
	"BarcodeObject.Barcode.Shape":          "Rectangle",
	"BarcodeObject.Barcode.ShowMarker":     "false",
	"BarcodeObject.Barcode.UseThinModules": "false",
	"BarcodeObject.Barcode.StartChar":      "A",
	"BarcodeObject.Barcode.StopChar":       "B",
	// The default text of the barcode type, which differs from that of Barcode39.
	"BarcodeObject.Text": "*",
	// The property that C# writes OtherPagesSource as; the C# reader only knows
	// the latter, so both are written (ReportPage.cs).
	"ReportPage.OtherPageSource": "*",
	// Report.cs:1918 always writes the dictionary.
	"Report>Dictionary": "*",
}

// moved lists children that are written in the C# order, which some samples
// from old versions do not have. The order means nothing between these kinds.
var moved = map[string]bool{
	"DataBand>ChildBand": true, // BandBase.cs writes the child band before nested bands
	"Report>ReportPage":  true, // relative to a DialogPage
}

// diffFRX calls report for every element, attribute and text that differs
// between want and got. Children match by tag and Name, or by order without one.
func diffFRX(want, got *frxNode, path string, report func(key, detail string)) {
	path += "/" + want.tag
	if n := want.attrs["Name"]; n != "" {
		path += "[" + n + "]"
	}
	accept := func(table map[string]string, key, value string) bool {
		v, ok := table[key]
		return ok && (v == "*" || v == value)
	}
	for a, w := range want.attrs {
		key := want.tag + "." + a
		if g, ok := got.attrs[a]; !ok {
			if !accept(redundant, key, w) {
				report(key+" lost", fmt.Sprintf("%s: %.80q", path, w))
			}
		} else if !sameValue(a, w, g) {
			report(key+" changed", fmt.Sprintf("%s: %.80q -> %.80q", path, w, g))
		}
	}
	for a, g := range got.attrs {
		if _, ok := want.attrs[a]; !ok && !accept(added, want.tag+"."+a, g) {
			report(want.tag+"."+a+" added", fmt.Sprintf("%s: %.80q", path, g))
		}
	}
	if strings.TrimSpace(want.text) != strings.TrimSpace(got.text) {
		report(want.tag+" text changed", path)
	}
	used := make([]bool, len(got.children))
	order := -1
	for _, w := range want.children {
		key := want.tag + ">" + w.tag
		found := slices.IndexFunc(got.children, func(g *frxNode) bool {
			return g.tag == w.tag && g.attrs["Name"] == w.attrs["Name"] && !used[slices.Index(got.children, g)]
		})
		if found < 0 {
			report(key+" lost", path+"/"+w.tag+"["+w.attrs["Name"]+"]")
			continue
		}
		used[found] = true
		if found < order && !moved[key] {
			report(key+" moved", path+"/"+w.tag+"["+w.attrs["Name"]+"]")
		}
		order = found
		diffFRX(w, got.children[found], path, report)
	}
	for i, g := range got.children {
		if key := want.tag + ">" + g.tag; !used[i] && !accept(added, key, "") {
			report(key+" added", path+"/"+g.tag+"["+g.attrs["Name"]+"]")
		}
	}
}

func sampleReports(t *testing.T) []string {
	t.Helper()
	files, _ := filepath.Glob("../test-reports/*.frx")
	if len(files) < 100 {
		t.Fatalf("found %d reports", len(files))
	}
	return files
}

// TestFRXRoundTrip_NoLoss loads and saves every sample report and requires that
// the saved file is valid XML and holds everything the original does.
func TestFRXRoundTrip_NoLoss(t *testing.T) {
	diffs := map[string][]string{}
	for _, f := range sampleReports(t) {
		name := filepath.Base(f)
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		want, err := parseFRX(string(src))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		modernise(want)
		r := reportpkg.NewReport()
		if err := r.Load(f); err != nil {
			t.Errorf("%s: load: %v", name, err)
			continue
		}
		saved, err := r.SaveToString()
		if err != nil {
			t.Errorf("%s: save: %v", name, err)
			continue
		}
		got, err := parseFRX(saved)
		if err != nil {
			t.Errorf("%s: saved file is not valid XML: %v", name, err)
			continue
		}
		diffFRX(want, got, name+":", func(key, detail string) {
			diffs[key] = append(diffs[key], detail)
		})
	}
	for k, d := range diffs {
		t.Errorf("%s (%d), e.g. %s", k, len(d), d[0])
	}
}

// TestFRXRoundTrip_SameHTML renders every sample report and its saved copy.
func TestFRXRoundTrip_SameHTML(t *testing.T) {
	// Some reports print the current time, which may pass a second between the two renders.
	clock := regexp.MustCompile(`\d{1,2}/\d{1,2}/\d{4} \d{1,2}:\d{2}:\d{2} [AP]M`)
	if testing.Short() {
		t.Skip("renders all sample reports twice")
	}
	nwind, err := os.ReadFile("../test-reports/nwind.xml")
	if err != nil {
		t.Fatal(err)
	}
	root, err := parseFRX(string(nwind))
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for _, c := range root.children {
		if !slices.Contains(tables, c.tag) {
			tables = append(tables, c.tag)
		}
	}
	// Parsed once: that takes longer than rendering.
	var sources []*xmldata.XMLDataSource
	for _, table := range tables {
		name := strings.ReplaceAll(table, "_x0020_", " ")
		ds := xmldata.New(name)
		ds.SetXML(string(nwind))
		ds.SetRowElement(table)
		if err := ds.Init(); err != nil {
			t.Fatal(err)
		}
		ds.SetAlias(name)
		sources = append(sources, ds)
	}
	render := func(r *reportpkg.Report) (string, error) {
		d := r.Dictionary()
		for _, ds := range sources {
			name := ds.Name()
			for _, old := range slices.Clone(d.DataSources()) {
				if old.Name() == name || old.Alias() == name {
					d.RemoveDataSource(old)
				}
			}
			d.AddDataSource(ds)
			d.AddParameter(&data.Parameter{Name: name, Value: name})
		}
		e := engine.New(r)
		if err := e.Run(engine.DefaultRunOptions()); err != nil {
			return "", err
		}
		var buf strings.Builder
		exp := html.NewExporter()
		exp.EmbedCSS = true
		err := exp.Export(e.PreparedPages(), &buf)
		return clock.ReplaceAllString(buf.String(), "NOW"), err
	}
	// Relative data paths of the copies are resolved against their directory.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "nwind.xml"), nwind, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, f := range sampleReports(t) {
		t.Run(filepath.Base(f), func(t *testing.T) {
			original, copied := reportpkg.NewReport(), reportpkg.NewReport()
			if err := original.Load(f); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, filepath.Base(f))
			if err := original.Save(file); err != nil {
				t.Fatal(err)
			}
			if err := copied.Load(file); err != nil {
				t.Fatal(err)
			}
			want, err := render(original)
			if err != nil {
				t.Fatal(err)
			}
			got, err := render(copied)
			if err != nil {
				t.Fatal(err)
			}
			if want == got {
				return
			}
			w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
			for i := range min(len(w), len(g)) {
				if w[i] != g[i] {
					t.Fatalf("line %d:\nwant %.300s\n got %.300s", i+1, w[i], g[i])
				}
			}
			t.Fatalf("%d lines, want %d", len(g), len(w))
		})
	}
}
