package reportpkg

// dictionary_serial.go — serialization of the report Dictionary to FRX XML.
//
// The C# counterpart is FastReport.Data.Dictionary.Serialize (Dictionary.cs:649-661):
//
//	foreach (Base c in childObjects)
//	{
//	    if (c is Parameter || c is Total || c is CubeSourceBase ||
//	        (c is DataComponentBase && (c as DataComponentBase).Enabled))
//	        writer.Write(c);
//	}
//
// We write: Parameters (always), Totals (always), enabled Connections (with nested
// TableDataSources), enabled standalone DataSources (BusinessObjectDataSource,
// TableDataSource without a connection), and Relations.

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/andrewloable/go-fastreport/data"
	"github.com/andrewloable/go-fastreport/report"
	"github.com/andrewloable/go-fastreport/serial"
)

// dictionarySerializer wraps a data.Dictionary for writing as a <Dictionary>
// child element via report.Writer.WriteObject. It follows the same adapter
// pattern as stylesSerializer in styles_serial.go.
type dictionarySerializer struct {
	dict  *data.Dictionary
	saved []dictElement
}

// dictElement is the FRX source of a dictionary item. The data source types
// keep only what is needed to read data, so saving starts from the source and
// updates what the item can change.
type dictElement struct {
	el     *serial.Element
	obj    any  // *data.DataConnectionBase, data.DataSource, *data.Relation; nil when not supported
	parent any  // the connection or data source that contains obj
	nested bool // el is written as a child of another data source
}

// find returns the source of the given data source. A source that the
// application registered under the name of a loaded one replaces it, like
// C# Dictionary.RegisterData, and keeps the declaration.
func (d *dictionarySerializer) find(ds data.DataSource) *dictElement {
	for i := range d.saved {
		if d.saved[i].obj == any(ds) {
			return &d.saved[i]
		}
	}
	for i := range d.saved {
		if s, ok := d.saved[i].obj.(data.DataSource); ok &&
			(strings.EqualFold(s.Name(), ds.Name()) || strings.EqualFold(s.Alias(), ds.Alias())) {
			return &d.saved[i]
		}
	}
	return nil
}

// elementSerializer writes an item over its FRX source: the attributes in known
// come from the item alone, all others and the children from the source.
type elementSerializer struct {
	report.Serializable
	name  string
	el    *serial.Element
	known []string
}

func (s *elementSerializer) TypeName() string { return s.name }

func (s *elementSerializer) Serialize(w report.Writer) error {
	for _, a := range slices.Sorted(maps.Keys(s.el.Attrs)) {
		if !slices.Contains(s.known, a) {
			w.WriteStr(a, s.el.Attrs[a])
		}
	}
	if err := s.Serializable.Serialize(w); err != nil {
		return err
	}
	for _, c := range s.el.Children {
		if err := w.WriteObject(c); err != nil {
			return err
		}
	}
	return nil
}

// TypeName implements serial.TypeNamer; returns "Dictionary" as the XML element name.
func (d *dictionarySerializer) TypeName() string { return "Dictionary" }

// Serialize writes dictionary child elements. The order mirrors C#:
// connections first (with their table data sources), then standalone data
// sources, relations, parameters, and totals.
//
// C# ref: FastReport.Data.Dictionary.Serialize (Dictionary.cs:649-661) and
//
//	FastReport.Data.Dictionary.GetChildObjects (Dictionary.cs:791-817)
func (d *dictionarySerializer) Serialize(w report.Writer) error {
	dict := d.dict

	for _, e := range d.saved {
		if e.obj == nil && e.parent == nil {
			if err := w.WriteObject(e.el); err != nil {
				return err
			}
		}
	}

	written := make(map[*dictElement]bool)
	writeSource := func(ds data.DataSource) error {
		e := d.find(ds)
		if e == nil {
			if s := dataSourceSerializer(ds); s != nil {
				return w.WriteObject(s)
			}
			return nil
		}
		if e.nested || written[e] {
			return nil
		}
		written[e] = true
		s := &elementSerializer{&componentSerializer{ds}, e.el.Name, e.el, []string{"Name", "Alias"}}
		if ts, ok := ds.(*data.TableDataSource); ok {
			s.Serializable = &tableDataSourceSerializer{ts: ts}
			s.known = append(s.known, "TableName", "SelectCommand", "StoreData")
		}
		return w.WriteObject(s)
	}

	// 1. Connections (DataComponentBase, written only when Enabled).
	for _, conn := range dict.Connections() {
		if !conn.Enabled() {
			continue
		}
		s := &connectionSerializer{conn: conn}
		for i := range d.saved {
			if d.saved[i].obj == any(conn) {
				s.el = d.saved[i].el
			} else if d.saved[i].obj == nil && d.saved[i].parent == any(conn) {
				s.unknown = append(s.unknown, d.saved[i].el)
			}
		}
		s.writeTables = func() error {
			for _, ds := range dict.DataSources() {
				if e := d.find(ds); e != nil && e.parent == any(conn) {
					if err := writeSource(ds); err != nil {
						return err
					}
				}
			}
			return nil
		}
		if err := w.WriteObject(s); err != nil {
			return err
		}
	}

	// 2. Standalone data sources (not associated with a connection).
	// These are DataSources that the Dictionary tracks directly (e.g. from
	// RegisterData, or standalone TableDataSource / BusinessObjectDataSource).
	// Skip data sources that belong to a connection (they are serialized above).
	connSet := make(map[string]struct{}, len(dict.Connections()))
	for _, conn := range dict.Connections() {
		for _, t := range conn.Tables() {
			connSet[t.Name()] = struct{}{}
		}
	}
	for _, ds := range dict.DataSources() {
		if _, owned := connSet[ds.Name()]; owned {
			continue
		}
		// Only serialize enabled data components. BusinessObjectDataSource and
		// other Go-native sources implement Enabled() via DataComponentBase.
		if ec, ok := ds.(interface{ Enabled() bool }); ok && !ec.Enabled() {
			continue
		}
		if err := writeSource(ds); err != nil {
			return err
		}
	}

	// 3. Relations.
	for _, rel := range dict.Relations() {
		var s report.Serializable = &relationSerializer{rel: rel}
		for _, e := range d.saved {
			if e.obj == any(rel) {
				s = &elementSerializer{s, "Relation", e.el, []string{
					"Name", "ParentDataSource", "ChildDataSource", "ParentColumns", "ChildColumns"}}
			}
		}
		if err := w.WriteObject(s); err != nil {
			return err
		}
	}

	// 4. Parameters (always written).
	for _, p := range dict.Parameters() {
		s := &parameterSerializer{param: p}
		if err := w.WriteObject(s); err != nil {
			return err
		}
	}

	// 5. Totals (always written).
	for _, t := range dict.Totals() {
		s := &totalSerializer{total: t}
		if err := w.WriteObject(s); err != nil {
			return err
		}
	}

	return nil
}

// Deserialize is a no-op (loading is handled separately in loadsave.go).
func (d *dictionarySerializer) Deserialize(_ report.Reader) error { return nil }

// ── connectionSerializer ─────────────────────────────────────────────────────

// connectionSerializer serializes a DataConnectionBase as the appropriate
// connection element (e.g. <JsonDataConnection>, <CsvDataConnection>, etc.).
type connectionSerializer struct {
	conn        *data.DataConnectionBase
	el          *serial.Element // attributes of the FRX source, or nil
	unknown     []*serial.Element
	writeTables func() error // writes the loaded data sources of conn
}

// TypeName returns the FRX element name for the connection based on its driver.
// C# mapping: driver "json" → "JsonDataConnection", "csv" → "CsvDataConnection",
// "xml" → "XmlDataConnection", "sql" → "TableDataSource", etc.
func (s *connectionSerializer) TypeName() string {
	switch strings.ToLower(s.conn.DriverName()) {
	case "json":
		return "JsonDataConnection"
	case "csv":
		return "CsvDataConnection"
	case "xml":
		return "XmlDataConnection"
	default:
		return "DataConnection"
	}
}

// Serialize writes the connection attributes and nested TableDataSources.
func (s *connectionSerializer) Serialize(w report.Writer) error {
	conn := s.conn
	if s.el != nil {
		for _, a := range slices.Sorted(maps.Keys(s.el.Attrs)) {
			if a != "Name" && a != "ConnectionString" && a != "Enabled" {
				w.WriteStr(a, s.el.Attrs[a])
			}
		}
	}
	if conn.Name() != "" {
		w.WriteStr("Name", conn.Name())
	}
	if conn.ConnectionString != "" {
		w.WriteStr("ConnectionString", conn.ConnectionString)
	}
	if !conn.Enabled() {
		w.WriteBool("Enabled", false)
	}
	// Nested table data sources.
	for _, t := range conn.Tables() {
		ts := &tableDataSourceSerializer{ts: t}
		if err := w.WriteObject(ts); err != nil {
			return err
		}
	}
	for _, el := range s.unknown {
		if err := w.WriteObject(el); err != nil {
			return err
		}
	}
	if s.writeTables != nil {
		return s.writeTables()
	}
	return nil
}

// Deserialize is a no-op.
func (s *connectionSerializer) Deserialize(_ report.Reader) error { return nil }

// componentSerializer writes the properties that every data source has.
type componentSerializer struct {
	ds data.DataSource
}

func (s *componentSerializer) Serialize(w report.Writer) error {
	if s.ds.Name() != "" {
		w.WriteStr("Name", s.ds.Name())
	}
	if s.ds.Alias() != s.ds.Name() && s.ds.Alias() != "" {
		w.WriteStr("Alias", s.ds.Alias())
	}
	return nil
}

func (s *componentSerializer) Deserialize(_ report.Reader) error { return nil }

// ── tableDataSourceSerializer ─────────────────────────────────────────────────

type tableDataSourceSerializer struct {
	ts *data.TableDataSource
}

func (s *tableDataSourceSerializer) TypeName() string { return "TableDataSource" }

func (s *tableDataSourceSerializer) Serialize(w report.Writer) error {
	ts := s.ts
	if ts.Name() != "" {
		w.WriteStr("Name", ts.Name())
	}
	if ts.Alias() != ts.Name() && ts.Alias() != "" {
		w.WriteStr("Alias", ts.Alias())
	}
	if ts.TableName() != "" {
		w.WriteStr("TableName", ts.TableName())
	}
	if ts.SelectCommand() != "" {
		w.WriteStr("SelectCommand", ts.SelectCommand())
	}
	if ts.StoreData() {
		w.WriteBool("StoreData", true)
	}
	return nil
}

func (s *tableDataSourceSerializer) Deserialize(_ report.Reader) error { return nil }

// ── businessObjectDataSourceSerializer ──────────────────────────────────────

type businessObjectDataSourceSerializer struct {
	ds *data.BusinessObjectDataSource
}

func (s *businessObjectDataSourceSerializer) TypeName() string {
	return "BusinessObjectDataSource"
}

func (s *businessObjectDataSourceSerializer) Serialize(w report.Writer) error {
	ds := s.ds
	if ds.Name() != "" {
		w.WriteStr("Name", ds.Name())
	}
	if ds.Alias() != ds.Name() && ds.Alias() != "" {
		w.WriteStr("Alias", ds.Alias())
	}
	return nil
}

func (s *businessObjectDataSourceSerializer) Deserialize(_ report.Reader) error { return nil }

// ── dataSourceSerializer factory ─────────────────────────────────────────────

// dataSourceSerializer returns the appropriate serializer for a DataSource,
// or nil when the data source type is not serializable (e.g. system data sources).
func dataSourceSerializer(ds data.DataSource) report.Serializable {
	switch v := ds.(type) {
	case *data.TableDataSource:
		return &tableDataSourceSerializer{ts: v}
	case *data.BusinessObjectDataSource:
		return &businessObjectDataSourceSerializer{ds: v}
	default:
		return nil
	}
}

// ── relationSerializer ────────────────────────────────────────────────────────

type relationSerializer struct {
	rel *data.Relation
}

func (s *relationSerializer) TypeName() string { return "Relation" }

func (s *relationSerializer) Serialize(w report.Writer) error {
	rel := s.rel
	if rel.Name != "" {
		w.WriteStr("Name", rel.Name)
	}
	if !rel.Enabled {
		w.WriteBool("Enabled", false)
	}
	// ParentDataSource and ChildDataSource are written by alias/name.
	// C# ref: FastReport.Data.Relation.Serialize
	parentName := rel.ParentSourceName
	if rel.ParentDataSource != nil {
		parentName = rel.ParentDataSource.Name()
	}
	if parentName != "" {
		w.WriteStr("ParentDataSource", parentName)
	}
	childName := rel.ChildSourceName
	if rel.ChildDataSource != nil {
		childName = rel.ChildDataSource.Name()
	}
	if childName != "" {
		w.WriteStr("ChildDataSource", childName)
	}
	// Column names.
	parentCols := rel.ParentColumns
	if len(parentCols) == 0 {
		parentCols = rel.ParentColumnNames
	}
	if len(parentCols) > 0 {
		w.WriteStr("ParentColumns", strings.Join(parentCols, ","))
	}
	childCols := rel.ChildColumns
	if len(childCols) == 0 {
		childCols = rel.ChildColumnNames
	}
	if len(childCols) > 0 {
		w.WriteStr("ChildColumns", strings.Join(childCols, ","))
	}
	return nil
}

func (s *relationSerializer) Deserialize(_ report.Reader) error { return nil }

// ── parameterSerializer ───────────────────────────────────────────────────────

type parameterSerializer struct {
	param *data.Parameter
}

func (s *parameterSerializer) TypeName() string { return "Parameter" }

func (s *parameterSerializer) Serialize(w report.Writer) error {
	p := s.param
	if p.Name != "" {
		w.WriteStr("Name", p.Name)
	}
	if p.DataType != "" {
		w.WriteStr("DataType", p.DataType)
	}
	// C# writes AsString when Expression is empty; Expression otherwise.
	// C# ref: FastReport.Data.Parameter.Serialize (Parameter.cs:188-198)
	if p.Expression == "" {
		if p.Value != nil {
			w.WriteStr("AsString", fmt.Sprint(p.Value))
		}
	} else {
		w.WriteStr("Expression", p.Expression)
	}
	if p.Description != "" {
		w.WriteStr("Description", p.Description)
	}
	// Nested parameters.
	for _, child := range p.Parameters() {
		cs := &parameterSerializer{param: child}
		if err := w.WriteObject(cs); err != nil {
			return err
		}
	}
	return nil
}

func (s *parameterSerializer) Deserialize(_ report.Reader) error { return nil }

// ── totalSerializer ───────────────────────────────────────────────────────────

type totalSerializer struct {
	total *data.Total
}

func (s *totalSerializer) TypeName() string { return "Total" }

func (s *totalSerializer) Serialize(w report.Writer) error {
	t := s.total
	if t.Name != "" {
		w.WriteStr("Name", t.Name)
	}
	// Write TotalType string. C# ref: FastReport.Data.Total.Serialize
	// Default is Sum; only write when non-default.
	tt := totalTypeToString(t.TotalType)
	if tt != "" && tt != "Sum" {
		w.WriteStr("TotalType", tt)
	}
	if t.Expression != "" {
		w.WriteStr("Expression", t.Expression)
	}
	if t.Evaluator != "" {
		w.WriteStr("Evaluator", t.Evaluator)
	}
	if t.PrintOn != "" {
		w.WriteStr("PrintOn", t.PrintOn)
	}
	// C# defaults: ResetAfterPrint true, ResetOnReprint false.
	if !t.ResetAfterPrint {
		w.WriteBool("ResetAfterPrint", false)
	}
	if t.ResetOnReprint {
		w.WriteBool("ResetOnReprint", true)
	}
	if t.EvaluateCondition != "" {
		w.WriteStr("EvaluateCondition", t.EvaluateCondition)
	}
	if t.IncludeInvisibleRows {
		w.WriteBool("IncludeInvisibleRows", true)
	}
	return nil
}

func (s *totalSerializer) Deserialize(_ report.Reader) error { return nil }

// totalTypeToString converts a TotalType constant to its FRX string representation.
func totalTypeToString(tt data.TotalType) string {
	switch tt {
	case data.TotalTypeSum:
		return "Sum"
	case data.TotalTypeMin:
		return "Min"
	case data.TotalTypeMax:
		return "Max"
	case data.TotalTypeAvg:
		return "Avg"
	case data.TotalTypeCount:
		return "Count"
	case data.TotalTypeCountDistinct:
		return "CountDistinct"
	default:
		return strconv.Itoa(int(tt))
	}
}
