package reportpkg

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/andrewloable/go-fastreport/serial"
)

// ReportLoader loads a Report from a path.
// It is supplied by the caller so the engine is not tied to disk I/O.
type ReportLoader interface {
	Load(path string) (*Report, error)
}

// ReportLoaderFunc allows using a plain function as a ReportLoader.
type ReportLoaderFunc func(path string) (*Report, error)

// Load implements ReportLoader.
func (f ReportLoaderFunc) Load(path string) (*Report, error) { return f(path) }

// ApplyBase merges properties and pages from base into r (the child report).
//
// Merge rules (mirrors FastReport .NET behaviour):
//   - Scalar properties (Info, flags, etc.) in the child keep their values;
//     unset (zero) values fall back to base values.
//   - Dictionary entries and styles of the base are added unless the child
//     defines one with the same name.
//   - The base script is used when the child has none.
//   - Pages keep the order of the base; pages that only the child has follow.
//   - Pages from the base that are NOT present in the child (matched by Name)
//     are added.
//   - Pages present in both base and child are merged: bands from the base page
//     that are NOT present in the child page (matched by Name) are added.
func (r *Report) ApplyBase(base *Report) {
	// Merge scalar Info fields — child wins if non-zero.
	if r.Info.Name == "" {
		r.Info.Name = base.Info.Name
	}
	if r.Info.Author == "" {
		r.Info.Author = base.Info.Author
	}
	if r.Info.Description == "" {
		r.Info.Description = base.Info.Description
	}
	if r.Info.Version == "" {
		r.Info.Version = base.Info.Version
	}

	// Merge flags — child keeps true if set; otherwise inherits base.
	if !r.Compressed {
		r.Compressed = base.Compressed
	}
	if !r.ConvertNulls {
		r.ConvertNulls = base.ConvertNulls
	}
	if !r.DoublePass {
		r.DoublePass = base.DoublePass
	}
	if r.InitialPageNumber == 1 && base.InitialPageNumber != 1 {
		r.InitialPageNumber = base.InitialPageNumber
	}
	if r.MaxPages == 0 {
		r.MaxPages = base.MaxPages
	}
	if r.StartReportEvent == "" {
		r.StartReportEvent = base.StartReportEvent
	}
	if r.FinishReportEvent == "" {
		r.FinishReportEvent = base.FinishReportEvent
	}

	if r.dictionary != nil && base.dictionary != nil {
		r.dictionary.Merge(base.dictionary)
	}
	if r.styles != nil && base.styles != nil {
		for _, e := range base.styles.All() {
			if r.styles.Find(e.Name) == nil {
				r.styles.Add(e)
			}
		}
	}
	if r.ScriptText == "" && base.ScriptText != "" {
		r.ScriptText = base.ScriptText
		r.CompileScripts()
	}

	// Build lookup of child pages by name.
	childPageByName := make(map[string]*ReportPage, len(r.pages))
	for _, p := range r.pages {
		childPageByName[p.Name()] = p
	}

	// For each base page: merge into the matching child page, or add a clone.
	merged := make([]*ReportPage, 0, len(base.pages)+len(r.pages))
	for _, bp := range base.pages {
		if cp, ok := childPageByName[bp.Name()]; ok {
			// Merge: add base bands that the child page doesn't have.
			cp.mergeFromBase(bp)
			if !slices.Contains(merged, cp) {
				merged = append(merged, cp)
			}
		} else {
			// Child has no page with this name → clone base page.
			clone := bp.Clone()
			clone.SetInherited(true)
			merged = append(merged, clone)
		}
	}
	for _, p := range r.pages {
		if !slices.Contains(merged, p) {
			merged = append(merged, p)
		}
	}
	r.pages = merged
}

// mergeInheritedPage returns a copy of the FRX source of a base page with the
// changes of the <inherited> element child applied. Working on the source keeps
// every base attribute that the child does not mention, also for nested objects
// such as table cells. The result matches C# FRReader.Read (FRReader.cs), which
// finds the existing object by name and sets only the attributes present.
func mergeInheritedPage(base, child *serial.Element, rdr *serial.Reader) *serial.Element {
	page := base.Clone()
	byName := make(map[string]*serial.Element)
	var index func(e *serial.Element)
	index = func(e *serial.Element) {
		if name := e.Attrs["Name"]; name != "" && byName[name] == nil {
			byName[name] = e
		}
		for _, c := range e.Children {
			index(c)
		}
	}
	index(page)

	var apply func(dst, src *serial.Element)
	apply = func(dst, src *serial.Element) {
		for k, v := range src.Attrs {
			dst.Attrs[k] = v
		}
		replaced := make(map[string]bool)
		for _, c := range src.Children {
			name := c.Attrs["Name"]
			existing := byName[name]
			switch {
			case name != "" && existing != nil:
				apply(existing, c)
			case c.Name == "inherited":
				rdr.ElementReader(c).AddWarning("not found in the base report, skipped")
			case name == "":
				// A collection such as <Highlight> or <Sort> replaces the base's.
				if !replaced[c.Name] {
					replaced[c.Name] = true
					dst.Children = slices.DeleteFunc(dst.Children, func(e *serial.Element) bool {
						return e.Name == c.Name && e.Attrs["Name"] == ""
					})
				}
				dst.Children = append(dst.Children, c)
			default:
				insertByZOrder(dst, c)
			}
		}
	}
	apply(page, child)
	return page
}

// insertByZOrder adds a new object to an inherited parent at the position that
// its ZOrder attribute gives among the siblings of the same kind (bands or
// objects). C# ref: Base.DeserializeSubItems and Base.ZOrder (Base.cs).
func insertByZOrder(parent, el *serial.Element) {
	kind := zOrderKind(el)
	order, err := strconv.Atoi(el.Attrs["ZOrder"])
	if err == nil && order >= 0 && kind != 0 {
		for i, sibling := range parent.Children {
			if zOrderKind(sibling) != kind {
				continue
			}
			if order == 0 {
				parent.Children = slices.Insert(parent.Children, i, el)
				return
			}
			order--
		}
	}
	parent.Children = append(parent.Children, el)
}

// zOrderKind returns 1 for a band kept in an ordered list, 2 for an object and
// 0 for elements without a z-order: single bands and collections.
func zOrderKind(e *serial.Element) int {
	switch {
	case e.Name == "DataBand" || e.Name == "GroupHeaderBand":
		return 1
	case e.Attrs["Name"] == "" || strings.HasSuffix(e.Name, "Band"):
		return 0
	}
	return 2
}

// diffFromBase returns the <inherited> element that turns the report base into
// full, or nil when there is none. mergeInheritedPage and ApplyBase are the
// inverse. C# compares with the base while it serializes (Report.GetDiff,
// Base.Serialize); here both reports are complete FRX trees.
func diffFromBase(base, full *serial.Element) *serial.Element {
	diff := &serial.Element{Name: "inherited", Attrs: maps.Clone(full.Attrs)}
	for name := range base.Attrs {
		_, ok := full.Attrs[name]
		// The other ReportInfo attributes are not inherited.
		if !ok && (!strings.HasPrefix(name, "ReportInfo.") || name == "ReportInfo.Name" || name == "ReportInfo.Author" ||
			name == "ReportInfo.Description" || name == "ReportInfo.Version") {
			return nil
		}
	}
	find := func(list []*serial.Element, e *serial.Element) *serial.Element {
		for _, b := range list {
			if b.Name == e.Name && b.Attrs["Name"] == e.Attrs["Name"] {
				return b
			}
		}
		return nil
	}
	for _, e := range base.Children {
		switch e.Name {
		case "Dictionary", "Styles":
			// Items are inherited as a whole, by name.
			own := find(full.Children, e)
			if own == nil {
				return nil
			}
			for _, item := range e.Children {
				if find(own.Children, item) == nil {
					return nil
				}
			}
		case "ScriptText":
			if find(full.Children, e) == nil {
				return nil
			}
		}
	}
	var pages, basePages []*serial.Element
	for _, e := range base.Children {
		if e.Name == "ReportPage" {
			basePages = append(basePages, e)
		}
	}
	for _, e := range full.Children {
		b := find(base.Children, e)
		switch {
		case e.Name == "ReportPage":
			pages = append(pages, e)
		case b == nil:
			diff.Children = append(diff.Children, e)
		case e.Name == "Dictionary" || e.Name == "Styles":
			own := &serial.Element{Name: e.Name}
			for _, item := range e.Children {
				if bi := find(b.Children, item); bi == nil || !equalElements(bi, item) {
					own.Children = append(own.Children, item)
				}
			}
			if len(own.Children) > 0 || e.Name == "Dictionary" {
				diff.Children = append(diff.Children, own)
			}
		case !equalElements(b, e):
			diff.Children = append(diff.Children, e)
		}
	}
	// ApplyBase puts the pages of the base first.
	if len(pages) < len(basePages) {
		return nil
	}
	for i, p := range pages {
		if i < len(basePages) {
			if p = diffObject(basePages[i], p); p == nil {
				return nil
			}
		}
		diff.Children = append(diff.Children, p)
	}
	return diff
}

// diffObject returns the <inherited> element that turns the page or object
// base into full, or nil when there is none.
func diffObject(base, full *serial.Element) *serial.Element {
	name := full.Attrs["Name"]
	if name == "" || base.Attrs["Name"] != name || base.Name != full.Name || strings.TrimSpace(base.Text) != strings.TrimSpace(full.Text) {
		return nil
	}
	diff := &serial.Element{Name: "inherited", Attrs: map[string]string{"Name": name}}
	for k, v := range full.Attrs {
		if b, ok := base.Attrs[k]; !ok || b != v {
			diff.Attrs[k] = v
		}
	}
	for k := range base.Attrs {
		if _, ok := full.Attrs[k]; !ok {
			// ponytail: C# would write the default value here, which only the
			// Serialize methods know; the complete report is saved instead.
			return nil
		}
	}

	// Collections without a name are replaced as a whole.
	unnamed := func(e *serial.Element, tag string) []*serial.Element {
		var list []*serial.Element
		for _, c := range e.Children {
			if c.Attrs["Name"] == "" && c.Name == tag {
				list = append(list, c)
			}
		}
		return list
	}
	var inherited []*serial.Element
	for _, b := range base.Children {
		if b.Attrs["Name"] != "" {
			inherited = append(inherited, b)
		} else if len(unnamed(full, b.Name)) == 0 {
			return nil
		}
	}
	order := map[int]int{}
	for _, c := range full.Children {
		kind := zOrderKind(c)
		switch {
		case c.Attrs["Name"] == "":
			if !slices.EqualFunc(unnamed(base, c.Name), unnamed(full, c.Name), equalElements) {
				diff.Children = append(diff.Children, c)
			}
		case len(inherited) > 0 && inherited[0].Attrs["Name"] == c.Attrs["Name"]:
			d := diffObject(inherited[0], c)
			if d == nil {
				return nil
			}
			inherited = inherited[1:]
			diff.Children = append(diff.Children, d)
		default:
			own := &serial.Element{Name: c.Name, Attrs: maps.Clone(c.Attrs), Children: c.Children, Text: c.Text}
			own.Attrs["ZOrder"] = "-1"
			if kind != 0 {
				own.Attrs["ZOrder"] = strconv.Itoa(order[kind])
			}
			diff.Children = append(diff.Children, own)
		}
		order[kind]++
	}
	if len(inherited) > 0 {
		return nil // removed or moved
	}
	return diff
}

func equalElements(a, b *serial.Element) bool {
	return a.Name == b.Name && maps.Equal(a.Attrs, b.Attrs) && strings.TrimSpace(a.Text) == strings.TrimSpace(b.Text) &&
		slices.EqualFunc(a.Children, b.Children, equalElements)
}

// LoadBase loads the base report via loader and applies it to r.
// It is a convenience wrapper around ApplyBase.
func (r *Report) LoadBase(loader ReportLoader) error {
	if r.BaseReportPath == "" {
		return nil // nothing to do
	}
	base, err := loader.Load(r.BaseReportPath)
	if err != nil {
		return err
	}
	r.ApplyBase(base)
	return nil
}
