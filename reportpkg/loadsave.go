package reportpkg

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/andrewloable/go-fastreport/data"
	csvdata "github.com/andrewloable/go-fastreport/data/csv"
	jsondata "github.com/andrewloable/go-fastreport/data/json"
	xmldata "github.com/andrewloable/go-fastreport/data/xml"
	"github.com/andrewloable/go-fastreport/report"
	"github.com/andrewloable/go-fastreport/serial"
	"github.com/andrewloable/go-fastreport/style"
	"github.com/andrewloable/go-fastreport/utils"
)

// ── Load ──────────────────────────────────────────────────────────────────────

// Load reads a FRX report file from filename and populates this Report.
// If the file uses an <inherited> root element, the base report is loaded
// from the same directory before overlaying the inherited changes.
func (r *Report) Load(filename string) error {
	f, err := os.Open(filename)
	if err != nil {
		return fmt.Errorf("report.Load: %w", err)
	}
	defer f.Close()

	// Buffer enough bytes to detect gzip magic without consuming the stream.
	var peek [2]byte
	buf := &bytes.Buffer{}
	if _, err2 := io.ReadFull(f, peek[:]); err2 != nil {
		return fmt.Errorf("report.Load: read header: %w", err2)
	}
	buf.Write(peek[:])

	var src io.Reader = io.MultiReader(buf, f)
	if peek[0] == 0x1f && peek[1] == 0x8b {
		gz, err2 := gzip.NewReader(src)
		if err2 != nil {
			return fmt.Errorf("report.Load: gzip open: %w", err2)
		}
		defer gz.Close()
		src = gz
	}

	rdr := serial.NewReader(src)
	return r.loadFromSerialReader(rdr, filepath.Dir(filename))
}

// LoadWithPassword reads a password-protected FRX report file from filename.
// If the file is not encrypted the password is ignored.
func (r *Report) LoadWithPassword(filename, password string) error {
	f, err := os.Open(filename)
	if err != nil {
		return fmt.Errorf("report.LoadWithPassword: %w", err)
	}
	defer f.Close()
	return r.LoadFromWithPassword(f, password)
}

// LoadFromString deserializes a Report from an FRX XML string.
func (r *Report) LoadFromString(xml string) error {
	return r.LoadFrom(strings.NewReader(xml))
}

// LoadFromStringWithPassword deserializes a password-protected FRX XML string.
// If the content is not encrypted the password is ignored.
func (r *Report) LoadFromStringWithPassword(xml, password string) error {
	return r.LoadFromWithPassword(strings.NewReader(xml), password)
}

// LoadFromWithPassword deserializes a Report from an io.Reader that may contain
// a FastReport-encrypted or gzip-compressed FRX stream. If the stream is
// encrypted the password is used to decrypt it; if not encrypted the password
// is silently ignored. Gzip decompression is applied after decryption.
// Note: inherited reports loaded via this method will not resolve relative
// base-report paths; use Load(filename) for full inheritance support.
func (r *Report) LoadFromWithPassword(rd io.Reader, password string) error {
	xmlRdr, _, err := serial.NewReaderWithPassword(rd, password)
	if err != nil {
		return fmt.Errorf("report.LoadFromWithPassword: %w", err)
	}
	return r.loadFromSerialReader(xmlRdr, "")
}

// LoadFrom deserializes a Report from an io.Reader containing FRX XML.
// If the stream starts with the gzip magic bytes (0x1f 0x8b), it is
// transparently decompressed before parsing.
// Note: inherited reports loaded via this method will not resolve relative
// base-report paths; use Load(filename) for full inheritance support.
func (r *Report) LoadFrom(rd io.Reader) error {
	// Buffer enough bytes to detect gzip magic without consuming the stream.
	var peek [2]byte
	buf := &bytes.Buffer{}
	if _, err := io.ReadFull(rd, peek[:]); err != nil {
		return fmt.Errorf("report.LoadFrom: read header: %w", err)
	}
	buf.Write(peek[:])

	var src io.Reader = io.MultiReader(buf, rd)
	if peek[0] == 0x1f && peek[1] == 0x8b {
		// Gzip-compressed FRX.
		gz, err := gzip.NewReader(src)
		if err != nil {
			return fmt.Errorf("report.LoadFrom: gzip open: %w", err)
		}
		defer gz.Close()
		src = gz
	}

	rdr := serial.NewReader(src)
	return r.loadFromSerialReader(rdr, "")
}

// clearForLoad removes the previous report, as C# Report.Load does
// (Report.cs:2059). Data sources registered by the application are kept, like
// C# Dictionary.ReRegisterData (Dictionary.cs:461); they stay in front of the
// loaded ones, so they win over an FRX data source with the same alias.
func (r *Report) clearForLoad() {
	var keep []data.DataSource
	if r.dictionary != nil {
		for _, ds := range r.dictionary.DataSources() {
			if !r.loadedSources[ds] {
				keep = append(keep, ds)
			}
		}
	}
	r.Clear()
	for _, ds := range keep {
		r.dictionary.AddDataSource(ds)
	}
}

// loadFromSerialReader is the internal shared deserializer.
// baseDir is the directory of the FRX file being loaded; it is used to resolve
// the base-report path when the root element is <inherited>. Pass "" when
// loading from an io.Reader without a known file path.
func (r *Report) loadFromSerialReader(rdr *serial.Reader, baseDir string) error {
	r.clearForLoad()
	registered := len(r.dictionary.DataSources())
	defer func() {
		r.loadedSources = make(map[data.DataSource]bool)
		for i, ds := range r.dictionary.DataSources() {
			if i >= registered {
				r.loadedSources[ds] = true
				r.blockRemoteData(ds)
			}
		}
		r.loadWarnings = append(r.loadWarnings, rdr.Warnings()...)
	}()

	// Read the root element — may be "Report" or "inherited".
	typeName, ok := rdr.ReadObjectHeader()
	if !ok {
		return fmt.Errorf("report.LoadFrom: empty or invalid FRX document")
	}

	var err error
	switch typeName {
	case "Report":
		err = r.deserializeReportBody(rdr, baseDir)
	case "inherited":
		err = r.loadInherited(rdr, baseDir)
	default:
		return fmt.Errorf("report.LoadFrom: expected root element 'Report' or 'inherited', got %q", typeName)
	}
	if err != nil {
		return err
	}
	// NextChild cannot report malformed XML itself, so check it here.
	if rdr.Err() != nil {
		return fmt.Errorf("report.LoadFrom: %w", rdr.Err())
	}
	return nil
}

// skipUnknown skips the current element, whose type is not supported, and
// records it for Report.LoadWarnings.
func skipUnknown(rdr *serial.Reader) {
	rdr.AddWarning("unsupported type, skipped")
	_ = rdr.SkipElement()
}

// deserializeReportBody reads the attributes and child elements of a <Report>
// root after the element header has already been consumed by loadFromSerialReader.
// baseDir is the directory of the FRX file (may be empty when loading from an
// io.Reader without a known file path).
func (r *Report) deserializeReportBody(rdr *serial.Reader, baseDir string) error {
	// Deserialize top-level Report properties (Name, Author, etc.)
	if err := r.Deserialize(rdr); err != nil {
		return fmt.Errorf("report.LoadFrom: deserialize root: %w", err)
	}
	rdr.KeepUnsupported(r)

	// Iterate child elements (pages, styles, dictionary, etc.)
	for {
		childType, ok := rdr.NextChild()
		if !ok {
			break
		}
		switch childType {
		case "ReportPage":
			pg, err := r.loadPage(rdr, rdr.ReadElement())
			if err != nil {
				_ = rdr.FinishChild()
				return fmt.Errorf("report.LoadFrom: deserialize page: %w", err)
			}
			r.AddPage(pg)
		case "DialogPage":
			// The engine never shows dialog pages, but saving must not lose them.
			rdr.KeepChild(r)
			continue
		case "Styles":
			deserializeStyles(rdr, r.Styles())
		case "Dictionary":
			r.dictXML = deserializeDictionary(rdr, r.Dictionary(), baseDir)
		case "ScriptText":
			r.ScriptText = rdr.ReadInnerText()
		default:
			rdr.KeepUnknownChild(r)
			continue
		}
		_ = rdr.FinishChild()
	}
	// Compile any C# script methods found in ScriptText into executable closures.
	r.CompileScripts()
	return nil
}

// loadInherited handles an <inherited> root element. It reads the BaseReport
// attribute to locate the base FRX file, loads it, then deserializes the
// inherited overlay on top via ApplyBase.
func (r *Report) loadInherited(rdr *serial.Reader, baseDir string) error {
	// Read BaseReport attribute from the <inherited> root element.
	baseReportAttr := rdr.ReadStr("BaseReport", "")

	// Also read any other top-level report attributes present on the root.
	_ = r.Deserialize(rdr)
	rdr.KeepUnsupported(r)

	if baseReportAttr == "" {
		return fmt.Errorf("report.LoadFrom: <inherited> root element has no BaseReport attribute")
	}

	// Resolve the base report path relative to the directory of the current file.
	// C# accepts both separators on every system (Report.cs:1099).
	basePath := filepath.FromSlash(strings.ReplaceAll(baseReportAttr, `\`, "/"))
	if baseDir != "" && !filepath.IsAbs(basePath) {
		basePath = filepath.Join(baseDir, basePath)
	}
	if basePath == "" || baseDir == "" {
		return fmt.Errorf("report.LoadFrom: cannot resolve base report path %q (no directory context; use Load(filename) instead of LoadFrom)", baseReportAttr)
	}

	// Load the base report. If the caller registered an OnLoadBaseReport hook,
	// delegate to it — this mirrors the C# Report.LoadBaseReport event which
	// allows the host application to intercept inherited-report loading.
	// C# ref: FastReport.Base/Report.cs, set_FileName → LoadBaseReport event.
	var base *Report
	if r.OnLoadBaseReport != nil {
		loaded, err := r.OnLoadBaseReport(basePath, r)
		if err != nil {
			return fmt.Errorf("report.LoadFrom: load base report %q: %w", basePath, err)
		}
		base = loaded
	} else {
		absPath, err := filepath.Abs(basePath)
		if err != nil {
			return fmt.Errorf("report.LoadFrom: base report %q: %w", basePath, err)
		}
		if slices.Contains(r.baseChain, absPath) {
			return fmt.Errorf("report.LoadFrom: base report %q inherits from itself", basePath)
		}
		base = NewReport()
		base.AllowRemoteData = r.AllowRemoteData
		base.baseChain = append(slices.Clone(r.baseChain), absPath)
		if err := base.Load(basePath); err != nil {
			return fmt.Errorf("report.LoadFrom: load base report %q: %w", basePath, err)
		}
	}
	r.loadWarnings = append(r.loadWarnings, base.LoadWarnings()...)
	// Before the merge, after which both reports share dictionary items.
	baseXML, err := base.saveToElement()
	if err != nil {
		return fmt.Errorf("report.LoadFrom: base report %q: %w", basePath, err)
	}
	r.baseXML = baseXML
	r.BaseReportPath = baseReportAttr
	if r.baseFile, err = filepath.Abs(basePath); err != nil {
		return fmt.Errorf("report.LoadFrom: base report %q: %w", basePath, err)
	}

	// Deserialize the inherited file's child elements (pages, dictionary, etc.)
	for {
		childType, ok := rdr.NextChild()
		if !ok {
			break
		}
		switch childType {
		case "inherited":
			// An <inherited Name="PageName"> child represents an overlay of a base page.
			// Apply it to the source of the base page. A base built in code has no
			// source: then only the new bands are read and ApplyBase adds the rest.
			var pg *ReportPage
			var err error
			if basePage := base.pageXML[rdr.ReadStr("Name", "")]; basePage != nil {
				pg, err = r.loadPage(rdr, mergeInheritedPage(basePage, rdr.ReadElement(), rdr))
				if pg != nil {
					pg.SetInherited(true)
				}
			} else {
				pg, err = deserializeInheritedPage(rdr)
			}
			if err != nil {
				_ = rdr.FinishChild()
				return fmt.Errorf("report.LoadFrom: deserialize inherited page: %w", err)
			}
			r.AddPage(pg)
		case "ReportPage":
			pg, err := r.loadPage(rdr, rdr.ReadElement())
			if err != nil {
				_ = rdr.FinishChild()
				return fmt.Errorf("report.LoadFrom: deserialize page: %w", err)
			}
			r.AddPage(pg)
		case "DialogPage":
			rdr.KeepChild(r)
			continue
		case "Styles":
			deserializeStyles(rdr, r.Styles())
		case "Dictionary":
			r.dictXML = deserializeDictionary(rdr, r.Dictionary(), baseDir)
		case "ScriptText":
			r.ScriptText = rdr.ReadInnerText()
		default:
			rdr.KeepUnknownChild(r)
			continue
		}
		_ = rdr.FinishChild()
	}
	r.CompileScripts()

	// Merge base report into this (child) report.
	r.ApplyBase(base)
	r.dictXML = append(r.dictXML, base.dictXML...)
	// C# loads the base first and then sets the attributes that the child has.
	r.ConvertNulls = rdr.ReadBool("ConvertNulls", base.ConvertNulls)
	r.DoublePass = rdr.ReadBool("DoublePass", base.DoublePass)
	// Keep the source of the base pages for a report that inherits from this one.
	for name, el := range base.pageXML {
		if r.pageXML[name] == nil {
			r.keepPageXML(name, el)
		}
	}
	return nil
}

// deserializeInheritedPage reads an <inherited Name="…"> child element that
// represents a page overlay in an inherited report. It captures any new bands
// added in the inherited page; <inherited> sub-elements (references to base
// objects) are skipped since the merge is handled by ApplyBase at report level.
func deserializeInheritedPage(rdr *serial.Reader) (*ReportPage, error) {
	pg := NewReportPage()
	if err := pg.Deserialize(rdr); err != nil {
		return nil, err
	}
	rdr.KeepUnsupported(pg)
	pg.SetInherited(true)

	for {
		childType, ok := rdr.NextChild()
		if !ok {
			break
		}
		// "inherited" sub-elements reference base objects; skip their sub-tree.
		if childType == "inherited" {
			_ = rdr.SkipElement()
			_ = rdr.FinishChild()
			continue
		}
		obj, err := serial.DefaultRegistry.Create(childType)
		if err != nil {
			rdr.KeepUnknownChild(pg)
			continue
		}
		if err2 := obj.Deserialize(rdr); err2 != nil {
			_ = rdr.FinishChild()
			return nil, fmt.Errorf("deserialize %s: %w", childType, err2)
		}
		rdr.KeepUnsupported(obj)
		rdr.ReadChildren(obj)
		_ = rdr.FinishChild()
		pg.AddBandByTypeName(childType, obj)
	}
	return pg, nil
}

// loadPage deserializes the page el, read from rdr, and keeps its source.
func (r *Report) loadPage(rdr *serial.Reader, el *serial.Element) (*ReportPage, error) {
	pg, err := deserializePage(rdr.ElementReader(el))
	if err != nil {
		return nil, err
	}
	r.keepPageXML(pg.Name(), el)
	return pg, nil
}

func (r *Report) keepPageXML(name string, el *serial.Element) {
	if r.pageXML == nil {
		r.pageXML = make(map[string]*serial.Element)
	}
	r.pageXML[name] = el
}

// deserializePage deserializes a ReportPage from the current reader position.
func deserializePage(rdr *serial.Reader) (*ReportPage, error) {
	pg := NewReportPage()
	if err := pg.Deserialize(rdr); err != nil {
		return nil, err
	}
	rdr.KeepUnsupported(pg)

	// Iterate bands and objects inside the page.
	for {
		childType, ok := rdr.NextChild()
		if !ok {
			break
		}
		obj, err := serial.DefaultRegistry.Create(childType)
		if err != nil {
			rdr.KeepUnknownChild(pg)
			continue
		}
		if err2 := obj.Deserialize(rdr); err2 != nil {
			_ = rdr.FinishChild()
			return nil, fmt.Errorf("deserialize %s: %w", childType, err2)
		}
		rdr.KeepUnsupported(obj)
		// Walk children of this band/object too.
		rdr.ReadChildren(obj)
		_ = rdr.FinishChild()

		// Attach band to page using the FRX type name.
		pg.AddBandByTypeName(childType, obj)
	}
	return pg, nil
}

// deserializeDictionary reads the <Dictionary> element and populates the
// report dictionary with Parameters, Relations, Totals, and data connections.
// baseDir is the directory of the FRX file; it is used to resolve relative
// file paths for CSV (and similar) data connections.
// It returns the source of the elements for saving.
func deserializeDictionary(parent *serial.Reader, dict *data.Dictionary, baseDir string) (saved []dictElement) {
	for {
		childType, ok := parent.NextChild()
		if !ok {
			break
		}
		el := parent.ReadElement()
		_ = parent.FinishChild()
		rdr := parent.ElementReader(el)
		switch childType {
		case "Parameter":
			p := deserializeParameter(rdr)
			dict.AddParameter(p)
		case "Relation":
			r := deserializeRelation(rdr)
			dict.AddRelation(r)
			saved = append(saved, dictElement{el: el, obj: r})
		case "Total":
			t := deserializeTotal(rdr)
			dict.AddTotal(t)
			// Also register as an AggregateTotal so the engine accumulates per-row.
			at := &data.AggregateTotal{
				Name:                 t.Name,
				TotalType:            t.TotalType,
				Expression:           t.Expression,
				Evaluator:            t.Evaluator,
				PrintOn:              t.PrintOn,
				ResetAfterPrint:      t.ResetAfterPrint,
				ResetOnReprint:       t.ResetOnReprint,
				EvaluateCondition:    t.EvaluateCondition,
				IncludeInvisibleRows: t.IncludeInvisibleRows,
			}
			dict.AddAggregateTotal(at)
		case "JsonDataConnection":
			conn, sources := deserializeJsonConnection(rdr, baseDir)
			dict.AddConnection(conn)
			for _, ds := range sources {
				dict.AddDataSource(ds)
			}
			saved = append(saved, connectionElements(el, conn, sources)...)
		case "CsvDataConnection":
			conn, sources := deserializeCsvConnection(rdr, baseDir)
			dict.AddConnection(conn)
			for _, ds := range sources {
				dict.AddDataSource(ds)
			}
			saved = append(saved, connectionElements(el, conn, sources)...)
		case "XmlDataConnection":
			conn, sources := deserializeXmlConnection(rdr, baseDir)
			dict.AddConnection(conn)
			for _, ds := range sources {
				dict.AddDataSource(ds)
			}
			saved = append(saved, connectionElements(el, conn, sources)...)
		case "TableDataSource":
			// Top-level TableDataSource without a connection — load as a standalone source.
			ts := deserializeTableDataSource(rdr, nil)
			dict.AddDataSource(ts)
			saved = append(saved, dictElement{el: el, obj: ts})
		case "BusinessObjectDataSource":
			// BusinessObjectDataSource elements declare data shapes for Go business
			// objects. Register each one as an uninitialised BusinessObjectDataSource
			// so the engine can resolve the alias at run time. Actual data must be
			// bound via report.Dictionary().RegisterData (or equivalent) before running.
			sources := deserializeBusinessObjectDataSource(rdr)
			for i, ds := range sources {
				dict.AddDataSource(ds)
				saved = append(saved, dictElement{el: el, obj: ds, nested: i > 0})
			}
		default:
			skipUnknown(rdr)
			saved = append(saved, dictElement{el: el})
		}
	}
	return saved
}

// connectionElements returns the sources of a connection element and of the
// data sources in it, which were created in the order of its children.
func connectionElements(el *serial.Element, conn *data.DataConnectionBase, sources []data.DataSource) []dictElement {
	saved := []dictElement{{el: el, obj: conn}}
	for _, c := range el.Children {
		e := dictElement{el: c, parent: conn}
		if c.Name == "TableDataSource" && len(sources) > 0 {
			e.obj, sources = sources[0], sources[1:]
		}
		saved = append(saved, e)
	}
	return saved
}

// isURL reports whether s is an http(s) address rather than a file path.
func isURL(s string) bool {
	s = strings.ToLower(s)
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// blockRemoteData removes the address of a loaded data source that would fetch
// its data from a URL, unless AllowRemoteData is set.
func (r *Report) blockRemoteData(ds data.DataSource) {
	if js, ok := ds.(*jsondata.JSONDataSource); ok && isURL(js.JSON()) && !r.AllowRemoteData {
		js.SetJSON("")
		r.loadWarnings = append(r.loadWarnings,
			fmt.Sprintf("JSON data source %q: remote address blocked, see Report.AllowRemoteData", ds.Name()))
	}
}

// resolveDataPath makes a relative data file path relative to baseDir, the
// directory of the FRX file. URLs and absolute paths are returned unchanged.
func resolveDataPath(path, baseDir string) string {
	if path == "" || baseDir == "" || filepath.IsAbs(path) || isURL(path) {
		return path
	}
	return filepath.Join(baseDir, path)
}

// deserializeJsonConnection reads a <JsonDataConnection> element and returns
// the connection stub plus any nested data sources it exposes. baseDir is the
// FRX directory, used to resolve a relative file path.
func deserializeJsonConnection(rdr *serial.Reader, baseDir string) (*data.DataConnectionBase, []data.DataSource) {
	name := rdr.ReadStr("Name", "JsonConnection")
	connStr := rdr.ReadStr("ConnectionString", "")
	enabled := rdr.ReadBool("Enabled", true)

	conn := data.NewDataConnectionBase("json")
	conn.SetName(name)
	conn.SetEnabled(enabled)
	conn.ConnectionString = connStr


	var sources []data.DataSource
	for {
		ct, ok := rdr.NextChild()
		if !ok {
			break
		}
		if ct == "TableDataSource" {
			ds := deserializeJsonTableDataSource(rdr, connStr, baseDir)
			sources = append(sources, ds)
		} else {
			skipUnknown(rdr)
		}
		_ = rdr.FinishChild()
	}
	return conn, sources
}

// deserializeJsonTableDataSource reads a <TableDataSource> nested inside a
// JsonDataConnection and returns a JSONDataSource configured from the
// connection string: a plain file path, or a key list whose Json value is
// inline JSON, a URL (C# JsonDataSourceConnection.InitConnection) or a file path.
func deserializeJsonTableDataSource(rdr *serial.Reader, connStr, baseDir string) data.DataSource {
	name := rdr.ReadStr("Name", "")
	alias := rdr.ReadStr("Alias", name)
	rootPath := rdr.ReadStr("TableName", "")
	// Drain children.
	for {
		_, ok := rdr.NextChild()
		if !ok {
			break
		}
		_ = rdr.FinishChild()
	}
	ds := jsondata.New(name)
	ds.SetAlias(alias)
	source := connStr
	if strings.Contains(connStr, "=") && !isURL(connStr) {
		cs := jsondata.NewConnectionStringBuilder(connStr)
		source = strings.TrimSpace(cs.Json())
		ds.SimpleStructure = cs.SimpleStructure()
		ds.SetHTTPHeaders(cs.Headers())
	}
	if isURL(source) || strings.HasPrefix(source, "{") || strings.HasPrefix(source, "[") {
		ds.SetJSON(source)
	} else {
		ds.SetFilePath(resolveDataPath(source, baseDir))
	}
	ds.SetRootPath(rootPath)
	return ds
}

// deserializeCsvConnection reads a <CsvDataConnection> element and returns
// the connection stub plus any nested CSVDataSource instances it exposes.
//
// FRX format for CsvDataConnection:
//
//	<CsvDataConnection Name="Connection">
//	  <TableDataSource Name="ds_name" TableName="file.csv" StoreData="true"
//	                   TableData="<base64 .NET DataSet XML>" ...>
//	    <Column Name="col1" DataType="..."/>
//	    ...
//	  </TableDataSource>
//	</CsvDataConnection>
//
// When StoreData is true and TableData is non-empty the data is loaded from
// the inline base64-encoded .NET DataSet XML. Otherwise the TableName is
// treated as a CSV file path relative to baseDir (the FRX file directory).
func deserializeCsvConnection(rdr *serial.Reader, baseDir string) (*data.DataConnectionBase, []data.DataSource) {
	name := rdr.ReadStr("Name", "CsvConnection")
	connStr := rdr.ReadStr("ConnectionString", "")
	enabled := rdr.ReadBool("Enabled", true)

	conn := data.NewDataConnectionBase("csv")
	conn.SetName(name)
	conn.SetEnabled(enabled)
	conn.ConnectionString = connStr

	var sources []data.DataSource
	for {
		ct, ok := rdr.NextChild()
		if !ok {
			break
		}
		if ct == "TableDataSource" {
			dsName := rdr.ReadStr("Name", "")
			alias := rdr.ReadStr("Alias", dsName)
			csvFileName := rdr.ReadStr("TableName", "")
			storeData := rdr.ReadBool("StoreData", false)
			tableDataB64 := rdr.ReadStr("TableData", "")

			// Drain child elements (Column entries, etc.).
			for {
				_, ok2 := rdr.NextChild()
				if !ok2 {
					break
				}
				_ = rdr.FinishChild()
			}

			// Prefer inline data when StoreData is true and TableData is present.
			if storeData && tableDataB64 != "" {
				if ds := parseCsvInlineDataSet(dsName, alias, csvFileName, tableDataB64); ds != nil {
					sources = append(sources, ds)
					_ = rdr.FinishChild()
					continue
				}
			}

			// Fall back to file-based CSV.
			// csvFileName is relative to the FRX directory when baseDir is set.
			ds := csvdata.New(dsName)
			ds.SetAlias(alias)
			ds.SetFilePath(resolveDataPath(csvFileName, baseDir))
			sources = append(sources, ds)
		} else {
			skipUnknown(rdr)
		}
		_ = rdr.FinishChild()
	}
	return conn, sources
}

// parseCsvInlineDataSet decodes a base64-encoded .NET XML DataSet embedded in
// the TableData attribute and returns a populated BaseDataSource.
//
// The .NET DataSet XML has the form:
//
//	<NewDataSet>
//	  <xs:schema>...</xs:schema>
//	  <tableName><col1>val</col1><col2>val</col2></tableName>
//	  ...
//	</NewDataSet>
//
// where tableName matches the TableName attribute of the enclosing
// TableDataSource (e.g. "state_table.csv").
func parseCsvInlineDataSet(dsName, alias, tableName, tableDataB64 string) data.DataSource {
	rawXML, err := base64.StdEncoding.DecodeString(tableDataB64)
	if err != nil {
		return nil
	}

	dec := xml.NewDecoder(bytes.NewReader(rawXML))

	// Skip to root element (<NewDataSet> or similar).
	var root xml.StartElement
	for {
		tok, e := dec.Token()
		if e != nil {
			return nil
		}
		if se, ok := tok.(xml.StartElement); ok {
			root = se
			_ = root
			break
		}
	}

	// Read row elements whose local name matches tableName.
	// Skip any xs:schema or other non-row elements.
	rowElemName := tableName

	var colOrder []string
	colSet := make(map[string]bool)
	var rows []map[string]any

	for {
		tok, e := dec.Token()
		if e != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		// Skip xs:* or other namespace-qualified elements (e.g. xs:schema).
		if se.Name.Space != "" {
			if skipErr := dec.Skip(); skipErr != nil {
				break
			}
			continue
		}
		if se.Name.Local != rowElemName {
			// Unexpected sibling — skip.
			if skipErr := dec.Skip(); skipErr != nil {
				break
			}
			continue
		}

		// Parse one row: each immediate child element's text is a column value.
		row := make(map[string]any)
		for {
			inner, e2 := dec.Token()
			if e2 != nil {
				break
			}
			switch it := inner.(type) {
			case xml.StartElement:
				col := it.Name.Local
				var textBuf strings.Builder
				for {
					t2, e3 := dec.Token()
					if e3 != nil {
						break
					}
					switch tv := t2.(type) {
					case xml.CharData:
						textBuf.Write(tv)
					case xml.EndElement:
						goto colDone
					}
				}
			colDone:
				val := strings.TrimSpace(textBuf.String())
				row[col] = val
				if !colSet[col] {
					colSet[col] = true
					colOrder = append(colOrder, col)
				}
			case xml.EndElement:
				// End of row element.
				goto rowDone
			}
		}
	rowDone:
		rows = append(rows, row)
	}

	// Build a BaseDataSource from the parsed rows.
	bs := data.NewBaseDataSource(dsName)
	bs.SetAlias(alias)
	for _, col := range colOrder {
		bs.AddColumn(data.Column{Name: col, Alias: col, DataType: "string"})
	}
	for _, row := range rows {
		bs.AddRow(row)
	}
	if err2 := bs.Init(); err2 != nil {
		return nil
	}
	return bs
}

// deserializeXmlConnection reads an <XmlDataConnection> element. Its connection
// string is a plain file path or a key list with an XmlFile value. baseDir is
// the FRX directory, used to resolve a relative path.
func deserializeXmlConnection(rdr *serial.Reader, baseDir string) (*data.DataConnectionBase, []data.DataSource) {
	name := rdr.ReadStr("Name", "XmlConnection")
	connStr := rdr.ReadStr("ConnectionString", "")
	enabled := rdr.ReadBool("Enabled", true)

	conn := data.NewDataConnectionBase("xml")
	conn.SetName(name)
	conn.SetEnabled(enabled)
	conn.ConnectionString = connStr

	filePath := connStr
	if strings.Contains(connStr, "=") && !isURL(connStr) {
		filePath = xmldata.NewConnectionStringBuilder(connStr).XmlFile()
	}
	filePath = resolveDataPath(filePath, baseDir)

	var sources []data.DataSource
	for {
		ct, ok := rdr.NextChild()
		if !ok {
			break
		}
		if ct == "TableDataSource" {
			tableName := rdr.ReadStr("Name", "")
			alias := rdr.ReadStr("Alias", tableName)
			xmlTable := rdr.ReadStr("TableName", "")
			// Drain children.
			for {
				_, ok2 := rdr.NextChild()
				if !ok2 {
					break
				}
				_ = rdr.FinishChild()
			}
			ds := xmldata.New(tableName)
			ds.SetFilePath(filePath)
			ds.SetAlias(alias)
			ds.SetTableName(xmlTable)
			sources = append(sources, ds)
		} else {
			skipUnknown(rdr)
		}
		_ = rdr.FinishChild()
	}
	return conn, sources
}

// deserializeTableDataSource reads a standalone <TableDataSource> element.
func deserializeTableDataSource(rdr *serial.Reader, conn *data.DataConnectionBase) *data.TableDataSource {
	name := rdr.ReadStr("Name", "")
	alias := rdr.ReadStr("Alias", name)
	tableName := rdr.ReadStr("TableName", "")
	selectCmd := rdr.ReadStr("SelectCommand", "")
	// Drain children (CommandParameter etc.).
	for {
		_, ok := rdr.NextChild()
		if !ok {
			break
		}
		_ = rdr.FinishChild()
	}
	ts := data.NewTableDataSource(name)
	ts.SetAlias(alias)
	ts.SetTableName(tableName)
	ts.SetSelectCommand(selectCmd)
	return ts
}

// deserializeBusinessObjectDataSource reads a <BusinessObjectDataSource> element
// and recursively collects all nested <BusinessObjectDataSource> elements.
// Each data source is created with nil data — the caller must bind actual Go
// data via report.Dictionary().RegisterData before running the report.
// Returns a flat list of all data sources (parent first, then nested children).
func deserializeBusinessObjectDataSource(rdr *serial.Reader) []data.DataSource {
	name := rdr.ReadStr("Name", "")
	alias := rdr.ReadStr("Alias", name)

	// Create a BusinessObjectDataSource stub with no data.
	// Init() is NOT called here — it will be called by the engine (or the user
	// can call RegisterData which replaces the entry with a populated source).
	ds := data.NewBusinessObjectDataSource(name, nil)
	ds.SetAlias(alias)
	_ = ds.Init() // Initialise with nil data so RowCount() == 0 and First() returns ErrEOF.

	sources := []data.DataSource{ds}

	// Read child elements: Column entries (metadata only, ignored at runtime since
	// Go reflection is used to derive columns) and nested BusinessObjectDataSources.
	for {
		ct, ok := rdr.NextChild()
		if !ok {
			break
		}
		if ct == "BusinessObjectDataSource" {
			nested := deserializeBusinessObjectDataSource(rdr)
			sources = append(sources, nested...)
			_ = rdr.FinishChild()
			continue
		}
		// Column, or any other unknown child — drain and skip.
		for {
			_, ok2 := rdr.NextChild()
			if !ok2 {
				break
			}
			_ = rdr.FinishChild()
		}
		_ = rdr.FinishChild()
	}
	return sources
}

// deserializeParameter reads a single <Parameter> element (and nested children).
func deserializeParameter(rdr *serial.Reader) *data.Parameter {
	p := &data.Parameter{
		Name:        rdr.ReadStr("Name", ""),
		DataType:    rdr.ReadStr("DataType", ""),
		Expression:  rdr.ReadStr("Expression", ""),
		Description: rdr.ReadStr("Description", ""),
	}
	// AsString is the persistent string value when Expression is empty.
	// C# ref: FastReport.Data.Parameter.Serialize (Parameter.cs:192-193)
	if asStr := rdr.ReadStr("AsString", ""); asStr != "" && p.Expression == "" {
		p.Value = asStr
	}
	// Read nested Parameter children.
	for {
		ct, ok := rdr.NextChild()
		if !ok {
			break
		}
		if ct == "Parameter" {
			child := deserializeParameter(rdr)
			p.AddParameter(child)
		} else {
			skipUnknown(rdr)
		}
		_ = rdr.FinishChild()
	}
	return p
}

// deserializeRelation reads a single <Relation> element.
// Data source references are stored by name only; the engine resolves them
// at prepare time via Dictionary.FindDataSourceByAlias.
func deserializeRelation(rdr *serial.Reader) *data.Relation {
	r := &data.Relation{
		Name:              rdr.ReadStr("Name", ""),
		ParentSourceName:  rdr.ReadStr("ParentDataSource", ""),
		ChildSourceName:   rdr.ReadStr("ChildDataSource", ""),
		ParentColumnNames: splitComma(rdr.ReadStr("ParentColumns", "")),
		ChildColumnNames:  splitComma(rdr.ReadStr("ChildColumns", "")),
		Enabled:           rdr.ReadBool("Enabled", true),
	}
	// Drain children (none expected).
	for {
		_, ok := rdr.NextChild()
		if !ok {
			break
		}
		_ = rdr.FinishChild()
	}
	return r
}

// deserializeTotal reads a single <Total> element.
func deserializeTotal(rdr *serial.Reader) *data.Total {
	// C# Total constructor: resetAfterPrint = true (Total.cs constructor).
	// C# Serialize only writes "ResetAfterPrint" when it differs from the default (true).
	// Therefore: absent attribute → true; "ResetAfterPrint=false" → false.
	// The constructor leaves resetOnReprint false; it is only written when true.
	t := &data.Total{
		Name:                 rdr.ReadStr("Name", ""),
		Expression:           rdr.ReadStr("Expression", ""),
		TotalType:            parseTotalType(rdr.ReadStr("TotalType", "Sum")),
		Evaluator:            rdr.ReadStr("Evaluator", ""),
		PrintOn:              rdr.ReadStr("PrintOn", ""),
		ResetAfterPrint:      rdr.ReadBool("ResetAfterPrint", true),  // C# default is true
		ResetOnReprint:       rdr.ReadBool("ResetOnReprint", false),
		EvaluateCondition:    rdr.ReadStr("EvaluateCondition", ""),
		IncludeInvisibleRows: rdr.ReadBool("IncludeInvisibleRows", false),
	}
	// Drain children (none expected).
	for {
		_, ok := rdr.NextChild()
		if !ok {
			break
		}
		_ = rdr.FinishChild()
	}
	return t
}

// parseTotalType maps a FastReport TotalType string to a data.TotalType constant.
func parseTotalType(s string) data.TotalType {
	switch strings.ToLower(s) {
	case "sum":
		return data.TotalTypeSum
	case "min":
		return data.TotalTypeMin
	case "max":
		return data.TotalTypeMax
	case "avg":
		return data.TotalTypeAvg
	case "count":
		return data.TotalTypeCount
	case "countdistinct":
		return data.TotalTypeCountDistinct
	default:
		return data.TotalTypeSum
	}
}

// deserializeStyles reads the <Styles> element and populates the report's
// StyleSheet with named Style entries.
func deserializeStyles(rdr *serial.Reader, ss *style.StyleSheet) {
	ss.Name = rdr.ReadStr("Name", "")
	for {
		childType, ok := rdr.NextChild()
		if !ok {
			break
		}
		if childType == "Style" {
			entry := deserializeStyleEntry(rdr)
			if entry.Name != "" {
				ss.Add(entry)
			}
		} else {
			skipUnknown(rdr)
		}
		_ = rdr.FinishChild()
	}
}

// deserializeStyleEntry reads a single <Style> element into a StyleEntry.
func deserializeStyleEntry(rdr *serial.Reader) *style.StyleEntry {
	e := &style.StyleEntry{
		Name:          rdr.ReadStr("Name", ""),
		ApplyBorder:   rdr.ReadBool("ApplyBorder", true),
		ApplyFill:     rdr.ReadBool("ApplyFill", true),
		ApplyTextFill: rdr.ReadBool("ApplyTextFill", true),
		ApplyFont:     rdr.ReadBool("ApplyFont", true),
	}
	// Set legacy flags from Apply* flags.
	e.FillColorChanged = e.ApplyFill
	e.FontChanged = e.ApplyFont
	e.TextColorChanged = e.ApplyTextFill
	e.BorderColorChanged = e.ApplyBorder

	// Fill: use DeserializeFill so gradient/hatch fills in <Style> elements
	// are loaded correctly, matching C# StyleBase.Deserialize (StyleBase.cs
	// line 143). For SolidFill results we also populate the legacy FillColor
	// scalar for backward compatibility.
	e.Fill = report.DeserializeFill(rdr, "Fill", &style.SolidFill{})
	if sf, ok := e.Fill.(*style.SolidFill); ok {
		e.FillColor = sf.Color
		e.Fill = nil // keep legacy path for solid fills
	}
	// TextFill: same pattern for text colour.
	// C# StyleBase constructor initialises TextFill to SolidFill(Color.Black),
	// so an absent TextFill.Color in the FRX means "apply black" (not transparent).
	// Ref: StyleBase.cs line 109 — TextFill = new SolidFill(Color.Black).
	e.TextFill = report.DeserializeFill(rdr, "TextFill", style.NewSolidFill(style.ColorBlack))
	if sf, ok := e.TextFill.(*style.SolidFill); ok {
		e.TextColor = sf.Color
		e.TextFill = nil // keep legacy path for solid text fills
	}
	// C# StyleBase.Border and Font always have a value: a style without these
	// attributes applies an empty border and the default font.
	e.Border = *style.NewBorder()
	report.DeserializeBorderInto(rdr, &e.Border)
	if c, err := utils.ParseColor(rdr.ReadStr("Border.Color", "")); err == nil {
		e.BorderColor = c
	}
	e.Font = style.DefaultFont()
	if s := rdr.ReadStr("Font", ""); s != "" {
		e.Font = style.FontFromStr(s)
	}

	// Drain children (none expected for Style).
	for {
		_, ok := rdr.NextChild()
		if !ok {
			break
		}
		_ = rdr.FinishChild()
	}
	return e
}

// splitComma splits a comma-separated string into a trimmed slice.
func splitComma(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	for i, p := range parts {
		parts[i] = strings.TrimSpace(p)
	}
	return parts
}

// ── Save ──────────────────────────────────────────────────────────────────────

// Save serializes the Report to a FRX file at filename. The path of the base
// report is written relative to that file, as in C# (Report.cs:1015).
func (r *Report) Save(filename string) error {
	basePath := r.BaseReportPath
	if r.baseFile != "" {
		if abs, err := filepath.Abs(filename); err == nil {
			basePath = r.baseFile // stays absolute on another drive
			if rel, err := filepath.Rel(filepath.Dir(abs), r.baseFile); err == nil {
				basePath = filepath.ToSlash(rel)
			}
		}
	}
	f, err := os.Create(filename)
	if err != nil {
		return fmt.Errorf("report.Save: %w", err)
	}
	defer f.Close()
	return r.saveTo(f, basePath)
}

// SaveToString serializes the Report to an FRX XML string.
func (r *Report) SaveToString() (string, error) {
	var buf bytes.Buffer
	if err := r.SaveTo(&buf); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// SaveTo serializes the Report to an io.Writer as FRX XML.
// If r.Compressed is true, the output is gzip-compressed.
// Pages and their bands/objects are written as nested children via Report.Serialize().
//
// A report that was loaded with a base report is written as an <inherited>
// element with the differences from it, as in C#. When it cannot be expressed
// that way, e.g. because an object of the base was removed, the complete report
// is written instead.
func (r *Report) SaveTo(w io.Writer) error {
	return r.saveTo(w, r.BaseReportPath)
}

func (r *Report) saveTo(w io.Writer, basePath string) error {
	name, obj := "Report", report.Serializable(r)
	if r.baseXML != nil {
		full, err := r.saveToElement()
		if err != nil {
			return fmt.Errorf("report.SaveTo: %w", err)
		}
		if diff := diffFromBase(r.baseXML, full); diff != nil {
			diff.Attrs["BaseReport"] = basePath
			name, obj = diff.Name, diff
		}
	}
	dst := w
	if r.Compressed {
		gz := gzip.NewWriter(w)
		defer gz.Close()
		dst = gz
	}
	sw := serial.NewWriter(dst)
	if err := sw.WriteHeader(); err != nil {
		return fmt.Errorf("report.SaveTo: write header: %w", err)
	}
	if err := sw.WriteObjectNamed(name, obj); err != nil {
		return fmt.Errorf("report.SaveTo: write report: %w", err)
	}
	return sw.Flush()
}

// saveToElement returns the complete report, with everything it inherits.
func (r *Report) saveToElement() (*serial.Element, error) {
	var buf bytes.Buffer
	sw := serial.NewWriter(&buf)
	if err := sw.WriteObjectNamed("Report", r); err != nil {
		return nil, err
	}
	if err := sw.Flush(); err != nil {
		return nil, err
	}
	rdr := serial.NewReader(&buf)
	rdr.ReadObjectHeader()
	return rdr.ReadElement(), rdr.Err()
}
