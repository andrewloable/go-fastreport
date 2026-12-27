package xml

import (
	"encoding/xml"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// element is an XML element in memory.
type element struct {
	XMLName  xml.Name
	Attrs    []xml.Attr `xml:",any,attr"`
	Children []*element `xml:",any"`
	Text     string     `xml:",chardata"`
}

// attrs returns the attributes that are data: no namespaces and no xsi:nil.
func (e *element) attrs() []xml.Attr {
	return slices.DeleteFunc(slices.Clone(e.Attrs), func(a xml.Attr) bool {
		return a.Name.Local == "xmlns" || a.Name.Space == "xmlns" || a.Name.Space == "http://www.w3.org/2001/XMLSchema-instance"
	})
}

// simple reports whether e is a column of its parent rather than a table.
func (e *element) simple() bool { return len(e.attrs()) == 0 && len(e.Children) == 0 }

// parseTable returns the rows and columns of the table that a DataSet, which C#
// XmlDataConnection reads the file into, calls name: every element with that
// name is a row, at any depth. Attributes and simple child elements are its
// columns; other child elements are tables of their own.
//
// Reports written for the older meaning of TableName here, the slash-separated
// path of the container element, are recognized by a table that could not have
// a column in C#: the name has a slash, or the elements hold only other tables.
//
// ponytail: without the hidden Parent_Id columns that a DataSet adds to nested
// tables; needed once a report relates nested XML tables.
func parseTable(raw []byte, name string) ([]map[string]any, []string, error) {
	if strings.Contains(name, "/") {
		return parseXML(raw, name, "")
	}
	var root element
	if err := xml.Unmarshal(raw, &root); err != nil {
		return nil, nil, err
	}
	// Like DataTableCollection, prefer the exact name over other casing.
	found := collectRows(&root, func(n string) bool { return n == name })
	if len(found) == 0 {
		found = collectRows(&root, func(n string) bool { return strings.EqualFold(n, name) })
	}

	var cols []string
	seen := map[string]bool{}
	add := func(col string) {
		if !seen[col] {
			seen[col] = true
			cols = append(cols, col)
		}
	}
	for _, col := range extractXSDColumnOrder(raw, name) {
		add(decodeName(col))
	}

	tables := map[string]bool{}
	for _, e := range found {
		for _, c := range e.Children {
			if !c.simple() {
				tables[c.XMLName.Local] = true
			}
		}
	}
	var rows []map[string]any
	for _, e := range found {
		row := map[string]any{}
		for _, a := range e.attrs() {
			col := decodeName(a.Name.Local)
			add(col)
			row[col] = a.Value
		}
		for _, c := range e.Children {
			if !tables[c.XMLName.Local] {
				col := decodeName(c.XMLName.Local)
				add(col)
				row[col] = strings.TrimSpace(c.Text)
			}
		}
		rows = append(rows, row)
	}
	if len(cols) > 0 {
		return rows, cols, nil
	}
	rows, cols, err := parseXML(raw, name, "")
	if err != nil && len(found) == 0 {
		return nil, nil, fmt.Errorf("table %q not found", name)
	}
	return rows, cols, err
}

// collectRows returns the elements below and including e whose decoded name
// matches, in document order, without those of an embedded schema.
func collectRows(e *element, match func(string) bool) []*element {
	if e.XMLName.Space == "http://www.w3.org/2001/XMLSchema" {
		return nil
	}
	var rows []*element
	if match(decodeName(e.XMLName.Local)) {
		rows = append(rows, e)
	}
	for _, c := range e.Children {
		rows = append(rows, collectRows(c, match)...)
	}
	return rows
}

var encodedChar = regexp.MustCompile(`_x[0-9A-Fa-f]{4}_`)

// decodeName is .NET XmlConvert.DecodeName: "Order_x0020_Details" is the name
// "Order Details".
func decodeName(name string) string {
	return encodedChar.ReplaceAllStringFunc(name, func(s string) string {
		code, _ := strconv.ParseUint(s[2:6], 16, 16)
		return string(rune(code))
	})
}
