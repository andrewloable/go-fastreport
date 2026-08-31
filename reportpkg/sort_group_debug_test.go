package reportpkg_test

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/data"
	xmldata "github.com/andrewloable/go-fastreport/data/xml"
	"github.com/andrewloable/go-fastreport/engine"
	"github.com/andrewloable/go-fastreport/reportpkg"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// sortGroupTestCollator matches the culture-aware collation the production
// sort uses (data.BaseDataSource.compareAny), so this test's ordering checks
// don't false-positive on accented characters (â, ø, ö, ...) that byte-wise
// strings.Compare would order differently than a locale-aware sort does.
var sortGroupTestCollator = collate.New(language.Und)

func TestXMLDataSourceImplementsMultiSortable(t *testing.T) {
	ds := xmldata.New("Products")
	_, ok := interface{}(ds).(data.MultiSortable)
	if !ok {
		t.Error("*XMLDataSource does NOT implement data.MultiSortable")
	} else {
		t.Log("*XMLDataSource implements data.MultiSortable OK")
	}
}

// go-fastreport-tdwsq: "Sort Group By Total.frx" sorts groups by the private
// script method GroupRank(), which on the report's second pass looks up each
// group's precomputed product count and returns it descending, with
// [Products.ProductName] as the ascending tiebreak within/across groups.
// Groups must therefore render in descending product-count order (not
// alphabetically), and products within each group must render alphabetically.
func TestSortGroupByTotalWithNorthWindData(t *testing.T) {
	r := loadFRXSmoke(t, "Sort Group By Total.frx")
	if !r.DoublePass {
		t.Fatal("expected DoublePass=true")
	}
	if r.CompiledScript == nil {
		t.Fatal("no compiled script")
	}

	nwindPath := testReportsDir() + "/nwind.xml"
	nwindRaw, err := os.ReadFile(nwindPath)
	if err != nil {
		t.Skipf("cannot read nwind.xml: %v", err)
	}
	loadNorthWindForReport(r, nwindRaw)

	e := engine.New(r)
	if err := e.Run(engine.DefaultRunOptions()); err != nil {
		t.Fatalf("run: %v", err)
	}

	pp := e.PreparedPages()
	if pp.Count() == 0 {
		t.Fatal("no prepared pages")
	}

	type groupInfo struct {
		letter   string
		count    int
		products []string
	}
	var groups []*groupInfo
	totalsRE := regexp.MustCompile(`^Total products: (\d+)$`)

	for pi := 0; pi < pp.Count(); pi++ {
		pg := pp.GetPage(pi)
		for _, b := range pg.Bands {
			switch b.Name {
			case "GroupHeader1":
				if len(b.Objects) > 0 {
					groups = append(groups, &groupInfo{letter: b.Objects[0].Text})
				}
			case "Data1":
				if len(groups) == 0 || len(b.Objects) == 0 {
					continue
				}
				g := groups[len(groups)-1]
				g.products = append(g.products, b.Objects[0].Text)
			case "GroupFooter1":
				if len(groups) == 0 || len(b.Objects) == 0 {
					continue
				}
				m := totalsRE.FindStringSubmatch(b.Objects[0].Text)
				if m == nil {
					continue
				}
				n, err := strconv.Atoi(m[1])
				if err != nil {
					continue
				}
				groups[len(groups)-1].count = n
			}
		}
	}

	if len(groups) == 0 {
		t.Fatal("no groups rendered")
	}
	const wantGroupCount = 22 // one per distinct ProductName first letter in nwind.xml
	if len(groups) != wantGroupCount {
		t.Errorf("expected %d groups, got %d", wantGroupCount, len(groups))
	}

	// Groups must be in non-increasing order of their product count — this is
	// the actual bug: before the fix, GroupRank() always evaluated to 0 (an
	// early "return" inside an if-block was clobbered by a later top-level
	// "return 0;"), so groups rendered in plain alphabetical order instead.
	for i := 1; i < len(groups); i++ {
		if groups[i].count > groups[i-1].count {
			t.Errorf("groups not sorted by descending total: group[%d]=%q(%d) > group[%d]=%q(%d)",
				i, groups[i].letter, groups[i].count, i-1, groups[i-1].letter, groups[i-1].count)
		}
	}

	// The single largest group ("G", 11 products in nwind.xml) must come first.
	if groups[0].letter != "G" || groups[0].count != 11 {
		t.Errorf("expected first group to be \"G\" with count 11, got %q with count %d", groups[0].letter, groups[0].count)
	}

	// Within each group, products must be in ascending alphabetical order
	// (the DataBand's secondary sort key, [Products.ProductName]).
	for _, g := range groups {
		if len(g.products) == 0 {
			continue
		}
		for i := 1; i < len(g.products); i++ {
			if sortGroupTestCollator.CompareString(g.products[i], g.products[i-1]) < 0 {
				t.Errorf("group %q: products not alphabetically sorted: %q before %q", g.letter, g.products[i-1], g.products[i])
			}
		}
		if len(g.products) != g.count {
			t.Errorf("group %q: rendered %d products but footer says %d", g.letter, len(g.products), g.count)
		}
	}
}

// loadNorthWindForReport registers NorthWind XML tables into the report dictionary,
// mirroring the approach in examples/frx_to_html/main.go.
func loadNorthWindForReport(r *reportpkg.Report, raw []byte) {
	xmlStr := string(raw)
	dict := r.Dictionary()

	// Find top-level element names (table names) in the XML. Every element
	// name repeats once per row (and once per field), so dedupe before
	// parsing — re-parsing the whole document per occurrence turned this
	// helper into minutes of work.
	seen := make(map[string]bool)

	for _, line := range strings.Split(xmlStr, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "<") || strings.HasPrefix(line, "<?") ||
			strings.HasPrefix(line, "<!") || strings.HasPrefix(line, "</") {
			continue
		}
		end := strings.IndexAny(line[1:], " \t\n\r>") + 1
		if end <= 1 {
			continue
		}
		name := line[1:end]
		if name == "" || strings.Contains(name, "/") ||
			name == "NewDataSet" || strings.HasPrefix(name, "xs:") || seen[name] {
			continue
		}
		seen[name] = true

		ds := xmldata.New(name)
		ds.SetXML(xmlStr)
		ds.SetRowElement(name)
		if err := ds.Init(); err != nil {
			continue
		}
		ds.SetAlias(name)

		// Remove any stub data source with matching name/alias.
		var toRemove []data.DataSource
		for _, existing := range dict.DataSources() {
			if strings.EqualFold(existing.Name(), name) || strings.EqualFold(existing.Alias(), name) {
				toRemove = append(toRemove, existing)
			}
		}
		for _, existing := range toRemove {
			dict.RemoveDataSource(existing)
		}
		dict.AddDataSource(ds)
	}
}
