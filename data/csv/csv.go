// Package csv provides a CSV data source for go-fastreport.
// It is the Go equivalent of FastReport.Data.CsvDataConnection.
package csv

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"os"

	"github.com/andrewloable/go-fastreport/data"
)

// CSVDataSource is a DataSource backed by a CSV file or string.
// The first row is treated as a header row by default (HasHeader = true).
type CSVDataSource struct {
	data.BaseDataSource

	// sourcePath is the file path to read CSV from.
	sourcePath string
	// sourceString is a raw CSV string.
	sourceString string
	// sourceStringSet indicates SetCSV was called (allows empty string).
	sourceStringSet bool
	// separator is the column delimiter (default: comma ',').
	separator rune
	// hasHeader indicates the first row contains column names (default: true).
	hasHeader bool
	// comment is the character that starts a comment line (0 = disabled).
	comment rune
	// lazyQuotes enables relaxed quote parsing.
	lazyQuotes bool
	// convertFieldTypes enables automatic type inference per column.
	// Mirrors C# CsvConnectionStringBuilder.ConvertFieldTypes / CsvUtils.DetermineTypes.
	convertFieldTypes bool
}

// New creates a CSVDataSource with the given name.
func New(name string) *CSVDataSource {
	return &CSVDataSource{
		BaseDataSource: *data.NewBaseDataSource(name),
		separator:      ',',
		hasHeader:      true,
	}
}

// SetFilePath sets the CSV file path.
func (c *CSVDataSource) SetFilePath(path string) { c.sourcePath = path }

// FilePath returns the CSV file path.
func (c *CSVDataSource) FilePath() string { return c.sourcePath }

// SetCSV sets a raw CSV string as the data source.
func (c *CSVDataSource) SetCSV(s string) { c.sourceString = s; c.sourceStringSet = true }

// CSV returns the raw CSV string.
func (c *CSVDataSource) CSV() string { return c.sourceString }

// SetSeparator sets the column delimiter rune (default: ',').
func (c *CSVDataSource) SetSeparator(r rune) { c.separator = r }

// Separator returns the column delimiter.
func (c *CSVDataSource) Separator() rune { return c.separator }

// SetHasHeader sets whether the first row is a header row (default: true).
func (c *CSVDataSource) SetHasHeader(v bool) { c.hasHeader = v }

// HasHeader returns whether the first row is treated as a header.
func (c *CSVDataSource) HasHeader() bool { return c.hasHeader }

// SetComment sets the comment character (0 = disabled).
func (c *CSVDataSource) SetComment(r rune) { c.comment = r }

// Comment returns the comment character.
func (c *CSVDataSource) Comment() rune { return c.comment }

// SetLazyQuotes enables relaxed quote parsing.
func (c *CSVDataSource) SetLazyQuotes(v bool) { c.lazyQuotes = v }

// LazyQuotes returns whether relaxed quote parsing is enabled.
func (c *CSVDataSource) LazyQuotes() bool { return c.lazyQuotes }

// Init loads and parses the CSV, populating the in-memory row store.
func (c *CSVDataSource) Init() error {
	raw, err := c.readSource()
	if err != nil {
		return fmt.Errorf("CSVDataSource %q: %w", c.Name(), err)
	}
	// Files saved by Excel as "CSV UTF-8" start with a byte order mark.
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))

	// Leading spaces are data, as in C# (CsvUtils.CreateDataTable splits the line
	// and trims only quotes). A space before a quoted field (1, "x") is an error
	// for encoding/csv, though not in C#: only then read the file without them.
	allRecords, err := c.parse(raw, false)
	if errors.Is(err, csv.ErrBareQuote) {
		allRecords, err = c.parse(raw, true)
	}
	if err != nil {
		return fmt.Errorf("CSVDataSource %q: parse error: %w", c.Name(), err)
	}

	// Reset base.
	alias := c.Alias()
	c.BaseDataSource = *data.NewBaseDataSource(c.Name())
	c.SetAlias(alias)

	if len(allRecords) == 0 {
		return c.BaseDataSource.Init()
	}

	var headers []string
	dataStart := 0
	if c.hasHeader {
		headers = allRecords[0]
		dataStart = 1
	} else {
		// Generate column names: Field0, Field1, … (C# CsvUtils.cs:235).
		if len(allRecords) > 0 {
			for i := range allRecords[0] {
				headers = append(headers, fmt.Sprintf("Field%d", i))
			}
		}
	}

	// Infer column types from data rows when ConvertFieldTypes is enabled.
	// Mirrors C# CsvUtils.DetermineTypes: int > float64 > time.Time > string.
	dataRecords := allRecords[dataStart:]
	colTypes := make([]string, len(headers))
	for i := range colTypes {
		colTypes[i] = "string"
	}
	if c.convertFieldTypes {
		colTypes = determineColumnTypes(headers, dataRecords)
	}

	for i, h := range headers {
		c.AddColumn(data.Column{Name: h, Alias: h, DataType: colTypes[i]})
	}

	for _, record := range dataRecords {
		row := make(map[string]any, len(headers))
		for i, h := range headers {
			var raw string
			if i < len(record) {
				raw = record[i]
			}
			row[h] = convertValue(raw, colTypes[i])
		}
		c.AddRow(row)
	}

	return c.BaseDataSource.Init()
}

// ─── helpers ──────────────────────────────────────────────────────────────────

func (c *CSVDataSource) parse(raw []byte, trimLeadingSpace bool) ([][]string, error) {
	cr := csv.NewReader(bytes.NewReader(raw))
	cr.Comma = c.separator
	cr.Comment = c.comment
	cr.LazyQuotes = c.lazyQuotes
	cr.TrimLeadingSpace = trimLeadingSpace
	cr.FieldsPerRecord = -1 // allow variable field counts per row
	return cr.ReadAll()
}

func (c *CSVDataSource) readSource() ([]byte, error) {
	if c.sourceStringSet {
		return []byte(c.sourceString), nil
	}
	if c.sourcePath != "" {
		return os.ReadFile(c.sourcePath)
	}
	return nil, fmt.Errorf("no source configured (set FilePath or CSV)")
}
