# Using go-fastreport

A task-oriented reference for building Go applications on top of `go-fastreport`.
Every API named here was compile-checked against this repository, and the
recipes were run end to end.

If you are an AI agent: read [Non-obvious rules](#non-obvious-rules) first. Most
failures with this library come from those five rules, not from the API surface.

```bash
go get github.com/andrewloable/go-fastreport
```

---

## Contents

1. [Mental model](#mental-model)
2. [Non-obvious rules](#non-obvious-rules)
3. [Recipe: load a .frx and render it](#recipe-load-a-frx-and-render-it)
4. [Recipe: build a report in code](#recipe-build-a-report-in-code)
5. [Recipe: HTTP handler](#recipe-http-handler)
6. [Data sources](#data-sources)
7. [Parameters and expressions](#parameters-and-expressions)
8. [Bands](#bands)
9. [Objects](#objects)
10. [Units and coordinates](#units-and-coordinates)
11. [Formatting values](#formatting-values)
12. [Totals and aggregates](#totals-and-aggregates)
13. [Exporters](#exporters)
14. [Concurrency](#concurrency)
15. [Errors and troubleshooting](#errors-and-troubleshooting)
16. [Known limitations](#known-limitations)
17. [Package map](#package-map)

---

## Mental model

Four stages. Everything in the library sits in one of them.

```
  definition          binding             render              output
┌──────────────┐   ┌─────────────┐   ┌────────────────┐   ┌──────────────┐
│ reportpkg.   │   │ Dictionary: │   │ Report.        │   │ export/html  │
│ Report       │ → │ data source │ → │ Prepare()      │ → │ export/pdf   │
│ pages, bands │   │ parameters  │   │                │   │ export/xlsx  │
│ objects      │   │ totals      │   │ → PreparedPages│   │ ...          │
└──────────────┘   └─────────────┘   └────────────────┘   └──────────────┘
   .frx file                          engine walks bands   iterate pages
   or Go code                         once per data row    and write bytes
```

The minimal end-to-end program:

```go
r := reportpkg.NewReport()
r.Load("invoice.frx")            // or build pages/bands in code
r.Dictionary().AddDataSource(ds) // ds.Init() must have been called
r.Prepare()                      // runs the engine
html.NewExporter().Export(r.PreparedPages(), w)
```

`PreparedPages` is an immutable snapshot: bands and objects with resolved text,
absolute positions, colours, and image blobs. Exporters only read it, so the
same prepared report can be written to several formats.

---

## Non-obvious rules

These are the five things that will bite you. Each was confirmed by running code.

**1. `Report.Prepare()` needs the engine package imported.**
`reportpkg` does not import `engine` (that would be a cycle); the engine
registers itself via `init()`. Without a blank import you get
`report.Prepare: no engine registered — import the engine package`.

```go
import _ "github.com/andrewloable/go-fastreport/engine"
```

Not needed if you already import `engine` for `engine.New(r)`.

**2. You must call `Init()` on every data source.** The engine does not do it.
Skipping it fails at render time with
`engine phase 2: data source: not initialized`.

**3. A grouped data band goes on the group header, not on the page.**
`gh.AddChild(db)` then `pg.AddBand(gh)`. Calling `pg.AddBand(db)` as well
renders the rows twice — once inside the group, once outside.

**4. Aggregates must be `AddAggregateTotal`, not `AddTotal`.**
`data.Total` is a name/value pair; `data.AggregateTotal` is what the engine
accumulates. `AddTotal` alone renders an empty string.

**5. Object coordinates are pixels; paper size is millimetres.** See
[Units and coordinates](#units-and-coordinates). Mixing them silently produces
a report where everything is crammed into the top-left corner.

---

## Recipe: load a .frx and render it

The usual production flow: a report designed in FastReport .NET, loaded at
runtime and bound to live data.

```go
package main

import (
	"log"
	"os"

	"github.com/andrewloable/go-fastreport/data"
	jsondata "github.com/andrewloable/go-fastreport/data/json"
	_ "github.com/andrewloable/go-fastreport/engine"
	"github.com/andrewloable/go-fastreport/export/pdf"
	"github.com/andrewloable/go-fastreport/reportpkg"
)

func main() {
	r := reportpkg.NewReport()
	if err := r.Load("invoice.frx"); err != nil {
		log.Fatal(err)
	}

	// The alias must match the DataSource="..." attribute on the .frx DataBand.
	ds := jsondata.New("Orders")
	ds.SetFilePath("orders.json")
	if err := ds.Init(); err != nil {
		log.Fatal(err)
	}

	dict := r.Dictionary()
	// Replace the design-time stub data source of the same name.
	if stub := dict.FindDataSourceByAlias("Orders"); stub != nil {
		dict.RemoveDataSource(stub)
	}
	dict.AddDataSource(ds)
	dict.AddParameter(&data.Parameter{Name: "CompanyName", Value: "ACME Ltd"})

	if err := r.Prepare(); err != nil {
		log.Fatal(err)
	}

	f, err := os.Create("invoice.pdf")
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err := pdf.NewExporter().Export(r.PreparedPages(), f); err != nil {
		log.Fatal(err)
	}
}
```

Other loading entry points:

| Call | Source |
|------|--------|
| `r.Load(path)` | file path |
| `r.LoadFrom(io.Reader)` | stream |
| `r.LoadFromString(xml)` | in-memory XML |
| `r.LoadWithPassword(path, pw)` | encrypted .frx |
| `reportpkg.FromFile(path)` | constructor returning `(*Report, error)` |
| `reportpkg.FromReader(rd)` / `FromString(xml)` | same, from stream/string |

Loading replaces the previous report: pages, styles, parameters, totals and
script are cleared first, so set parameters after `Load`. Data sources and
functions you registered yourself are kept.

Introspection helpers useful when wiring a report you did not design:
`r.DataSourceNames()`, `r.ParameterNames()`, `r.ObjectNames()`, `r.BandNames()`,
`r.TextExpressions()`, `r.FindObject(name)`, `r.FindPage(name)`.

---

## Recipe: build a report in code

No `.frx` file — the report is assembled from Go types. Full runnable version:
[`examples/report_from_structs/`](examples/report_from_structs).

```go
import (
	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/data"
	_ "github.com/andrewloable/go-fastreport/engine"
	"github.com/andrewloable/go-fastreport/object"
	"github.com/andrewloable/go-fastreport/reportpkg"
	"github.com/andrewloable/go-fastreport/units"
)

type Order struct {
	Region   string
	Customer string
	Amount   float64
}

func mm(v float32) float32 { return v * units.Millimeters }

func text(name, expr string, left, top, w, h float32) *object.TextObject {
	t := object.NewTextObject()
	t.SetName(name)
	t.SetText(expr)
	t.SetLeft(left)
	t.SetTop(top)
	t.SetWidth(w)
	t.SetHeight(h)
	t.SetVisible(true)
	return t
}

func build(orders []Order) (*reportpkg.Report, error) {
	r := reportpkg.NewReport()
	r.Info.Name = "Orders"

	// Exported struct fields become columns: [Orders.Region], [Orders.Amount], …
	ds := r.Dictionary().RegisterData(orders, "Orders")
	if err := ds.Init(); err != nil {
		return nil, err
	}

	pg := reportpkg.NewReportPage()
	pg.SetName("Page1")
	r.AddPage(pg)

	db := band.NewDataBand()
	db.SetName("Data1")
	db.SetHeight(mm(6))
	db.SetVisible(true)
	db.SetDataSource(ds)
	db.Objects().Add(text("cust", "[Orders.Customer]", 0, 0, mm(60), mm(5)))
	db.Objects().Add(text("amt", "[Orders.Amount]", mm(70), 0, mm(30), mm(5)))
	pg.AddBand(db)

	return r, nil
}
```

Add a group by wrapping the data band — note rule 3:

```go
gf := band.NewGroupFooterBand()
gf.SetName("GroupFooter1")
gf.SetHeight(mm(7))
gf.SetVisible(true)
gf.Objects().Add(text("sub", "Subtotal: [RegionTotal]", 0, 0, mm(95), mm(5)))

gh := band.NewGroupHeaderBand()
gh.SetName("GroupHeader1")
gh.SetHeight(mm(7))
gh.SetVisible(true)
gh.SetCondition("[Orders.Region]")     // group key expression
gh.Objects().Add(text("grp", "Region: [Orders.Region]", 0, 0, mm(100), mm(5)))
gh.AddChild(db)                        // data band belongs to the group
gh.AddChild(gf)
pg.AddBand(gh)                         // add the GROUP, not the data band
```

The engine sorts the rows by the group key first when `SetCondition` is a plain
column. Turn that off with `gh.SetSortOrder(band.SortOrderNone)`. A calculated
key, such as `[Year([Orders.Date])]`, expects rows already in that order.
`db.SetSort` orders the rows within each group.

Nested groups: `outer.SetNestedGroup(inner)` (or `outer.AddChild(inner)`), with
the data band attached to the innermost group.

---

## Recipe: HTTP handler

Rendering is CPU-bound and safe to run concurrently as long as each request owns
its own `Report`. See [Concurrency](#concurrency).

```go
func reportHandler(tmpl []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		r := reportpkg.NewReport()
		if err := r.LoadFromString(string(tmpl)); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		ds := r.Dictionary().RegisterData(loadOrders(req.Context()), "Orders")
		if err := ds.Init(); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		// PrepareWithContext stops with ctx's error when the request is cancelled.
		if err := r.PrepareWithContext(req.Context()); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/pdf")
		exp := pdf.NewExporter()
		exp.Title = "Orders"
		if err := exp.Export(r.PreparedPages(), w); err != nil {
			log.Printf("export: %v", err)
		}
	}
}
```

Load and parse the `.frx` bytes once at startup; construct a fresh `Report` per
request. Do not share a `*Report`, a data source, or `PreparedPages` across
concurrent requests.

---

## Data sources

Every source implements `data.DataSource`:

```go
type DataSource interface {
	Name() string
	Alias() string
	Init() error                       // you must call this
	First() error
	Next() error                       // returns data.ErrEOF at the end
	EOF() bool
	RowCount() int
	CurrentRowNo() int
	GetValue(column string) (any, error)
	Close() error
}
```

Bind a source to a band either by object or by alias:

```go
db.SetDataSource(ds)             // direct
db.SetDataSourceAlias("Orders")  // resolved from the Dictionary at run time
```

Alias binding is what `.frx` files use (`<Data DataSource="Orders">`).

### Go structs and maps — `RegisterData`

The most direct path for a Go application. Accepts a slice of structs, a slice
of maps, or a single struct.

```go
ds := r.Dictionary().RegisterData(orders, "Orders")
err := ds.Init()
```

Exported field names become column names; reference them as `[Orders.Amount]`
or bare `[Amount]`. `RegisterData` also adds the source to the dictionary, so
no separate `AddDataSource` call is needed.

For load-on-demand, construct it directly and set the hook:

```go
ds := data.NewBusinessObjectDataSource("Orders", nil)
ds.LoadBusinessObject = func(b *data.BusinessObjectDataSource) {
	b.SetData(fetchOrders())
}
r.Dictionary().AddDataSource(ds)
ds.Init() // invokes LoadBusinessObject, then reflects columns
```

### JSON

```go
ds := jsondata.New("Orders")   // data/json
ds.SetJSON(jsonString)         // or ds.SetFilePath("orders.json")
ds.SetRootPath("data.items")   // optional: dotted path to the array
ds.SimpleStructure = true      // expose nested objects as "address.city" columns
err := ds.Init()
```

A root array yields one row per element; a root object becomes a single row.
`ds.SetHTTPHeaders(...)` applies when `SetJSON` is given an HTTP URL.

An http(s) address inside a `.frx` file is not fetched unless you set
`r.AllowRemoteData = true` before `Load`; `r.LoadWarnings()` names what was
blocked. Only allow it for report files you trust.

### XML

```go
ds := xmldata.New("Customers")  // data/xml
ds.SetXML(xmlString)            // or ds.SetFilePath("nwind.xml")
ds.SetRootPath("Customers")     // container element
ds.SetRowElement("Customer")    // repeating row element
err := ds.Init()
```

Columns come from element attributes and from child-element text.

In a `.frx` file the `TableName` of an `XmlDataConnection` table is the name of
the row element, as in FastReport .NET (`Customer` above, at any depth). A path
with slashes, or the name of an element that only contains the rows, still
selects the container. In code, `ds.SetTableName(...)` does the same.

### CSV

```go
ds := csvdata.New("Rows")       // data/csv
ds.SetFilePath("rows.csv")      // or ds.SetCSV(csvString)
ds.SetHasHeader(true)           // default
ds.SetSeparator(';')
ds.SetConvertFieldTypes(true)   // parse numbers/dates instead of keeping strings
err := ds.Init()
```

### SQL

```go
import (
	_ "github.com/jackc/pgx/v5/stdlib"  // register the driver yourself
	sqldata "github.com/andrewloable/go-fastreport/data/sql"
)

conn := sqldata.NewPostgresConnection()
conn.Host, conn.Database, conn.User, conn.Password = "localhost", "shop", "app", "secret"
conn.BuildDSN()

ds := sqldata.RegisterSQL(r.Dictionary(), &conn.DataConnectionBase,
	"SELECT region, customer, amount FROM orders ORDER BY region", "Orders")
err := ds.Init()
```

Also available: `NewMySQLConnection`, `NewMSSQLConnection`,
`NewSQLiteConnection(path)` (`":memory:"` for an in-memory database).

Drivers register themselves with `database/sql` via a blank import, and only
SQLite ships as a dependency of this library:

| Connection | Driver name | Blank import |
|------------|-------------|--------------|
| `NewSQLiteConnection` | `sqlite` | `modernc.org/sqlite` — already a dependency |
| `NewPostgresConnection` | `pgx` | `github.com/jackc/pgx/v5/stdlib` — add it yourself |
| `NewMySQLConnection` | `mysql` | `github.com/go-sql-driver/mysql` — add it yourself |
| `NewMSSQLConnection` | `sqlserver` | `github.com/microsoft/go-mssqldb` — add it yourself |

### Custom sources

Implement `data.DataSource` and `Columns`: without it, expressions such as
`[Orders.Region]` print unevaluated. For grouped reports also implement the
cursor-seek methods — the engine uses them to jump to each group's first row:

```go
func (d *MySource) Columns() []data.Column { return []data.Column{{Name: "Region"}} }
func (d *MySource) Prior()                 { d.pos-- }
func (d *MySource) SetCurrentRowNo(n int)  { d.pos = n }
```

Without them only the first group shows its data. Optionally implement
`data.Sortable` to support `SetSort` and `data.MultiSortable` for group ordering.

### Master–detail

```go
dict.AddRelation(&data.Relation{
	Name:             "OrderItems",
	Enabled:          true,
	ParentSourceName: "Orders",  // parent data source name
	ChildSourceName:  "Items",   // detail data source name
	ParentColumns:    []string{"ID"},
	ChildColumns:     []string{"OrderID"},
})
dict.ResolveRelations() // resolves the names to DataSource pointers

detail.SetRelationName("OrderItems") // on the nested DataBand
```

`Enabled: true` is required (`data.NewRelation()` sets it): the detail band prints
all its rows under every master row when the relation is disabled.

---

## Parameters and expressions

Anything in square brackets inside a `TextObject.Text` is an expression.

```go
dict.AddParameter(&data.Parameter{Name: "Title", Value: "Q3 Report"})
r.SetParameterValue("Title", "Q4 Report")   // update later, dotted names supported
v := r.GetParameterValue("Title")
```

What resolves inside brackets:

| Form | Example | Meaning |
|------|---------|---------|
| Column | `[Orders.Amount]`, `[Amount]` | current data row |
| Parameter | `[Title]` | dictionary parameter |
| Total | `[GrandTotal]` | aggregate value |
| System variable | `[Page]`, `[Row#]` | engine state |
| Function call | `[UpperCase("go")]` | built-in or custom function |
| Arithmetic | `[2 * 21]`, `[[Qty] * [Price]]` | evaluated expression |

Evaluate directly if you need a value in Go: `r.Calc("[Orders.Amount]")` returns
`(any, error)`; `r.CalcText("Hi [Name]")` returns the interpolated string.

### System variables

| Name | Value |
|------|-------|
| `Page` / `PageNumber` | current page number (int) |
| `TotalPages` | total pages — requires `r.DoublePass = true` |
| `PageN` | the string `"Page 3"` |
| `PageNofM` | the string `"Page 3 of 7"` |
| `Date`, `Time`, `Now` | report run timestamp |
| `Row#`, `AbsRow#` | row counters (in-group, absolute) |
| `HierarchyLevel`, `HierarchyRow#` | hierarchical band: level (the first is 1), row number like `1.2.1` |

`Page [Page] of [TotalPages]` renders `Page 1 of 1`. `[PageN]` already contains
the word "Page" — do not prefix it.

### Built-in functions

115 functions are registered automatically (`functions.All()`):

```
Math       Abs Acos Asin Atan Atan2 Ceiling Cos Exp Floor Log Log10 Maximum
           MaxFloat MaxInt Minimum MinFloat MinInt Pow Round RoundTo Sign Sin
           Sqrt Tan Truncate
String     Asc Chr Concat Contains EndsWith IndexOf Insert IsNullOrEmpty
           IsNullOrWhiteSpace Join LastIndexOf Length LowerCase PadLeft
           PadLeftChar PadRight PadRightChar Remove RemoveCount Replace Split
           StartsWith Substring SubstringLen TitleCase Trim TrimEnd TrimStart
           UpperCase
Date       AddDays AddHours AddMinutes AddMonths AddSeconds AddYears DateDiff
           DateSerial Day DayOfWeek DayOfYear DaysInMonth Hour IsLeapYear
           Minute Month MonthName Second TimeSerial WeekOfYear Year
Format     Format FormatCurrency FormatDateTime FormatNumber FormatPercent
Logic      Choose IIF IfNull IsNull Switch
Convert    ToBoolean ToByte ToChar ToDateTime ToDecimal ToDouble ToFloat ToInt
           ToInt32 ToInt64 ToSingle ToString
Words      NumToWords Roman ToLetters ToLettersEn ToLettersRu ToRoman ToWords
           ToWordsDe ToWordsEnGb ToWordsEs ToWordsFr ToWordsIn ToWordsNl
           ToWordsPersian ToWordsPl ToWordsRu ToWordsSp ToWordsUkr
```

### Custom functions

```go
r.RegisterFunction("Shout", func(args []any) (any, error) {
	return strings.ToUpper(args[0].(string)), nil
})
// then: [Shout("quiet")]  →  QUIET
```

`r.SetExtraCalcVar(name, value)` injects a plain variable into the expression
environment without going through the dictionary.

---

## Bands

A page renders its bands top to bottom; a `DataBand` repeats once per row.

| Band | Constructor | Attach with | Prints |
|------|-------------|-------------|--------|
| Report title | `band.NewReportTitleBand()` | `pg.SetReportTitle` | once, first page |
| Report summary | `band.NewReportSummaryBand()` | `pg.SetReportSummary` | once, after all data |
| Page header | `band.NewPageHeaderBand()` | `pg.SetPageHeader` | top of every page |
| Page footer | `band.NewPageFooterBand()` | `pg.SetPageFooter` | bottom of every page |
| Column header/footer | `band.NewColumnHeaderBand()` / `…FooterBand()` | `pg.SetColumnHeader` / `…Footer` | per column |
| Data | `band.NewDataBand()` | `pg.AddBand` or `gh.AddChild` | once per row |
| Data header/footer | `band.NewDataHeaderBand()` / `…FooterBand()` | `db.SetHeader` / `db.SetFooter` | around a data band |
| Group header/footer | `band.NewGroupHeaderBand()` / `…FooterBand()` | `pg.AddBand` / `gh.AddChild` | per group |
| Child | `band.NewChildBand()` | `b.SetChild` | after its parent band |
| Overlay | `band.NewOverlayBand()` | `pg.SetOverlay` | behind page content |

Common band properties (all on the embedded `BandBase`): `SetName`,
`SetHeight`, `SetVisible`, `SetCanGrow`, `SetCanShrink`, `SetStartNewPage`,
`SetKeepTogether`, `SetRepeatOnEveryPage`, `SetVisibleExpression`.

Useful `DataBand` properties:

```go
db.SetFilter("[Orders.Amount] > 100")                       // columns, parameters, functions
db.SetMaxRows(50)                                            // cap rows
db.SetSort([]band.SortSpec{{Expression: "[Orders.Amount]",
	Order: band.SortOrderDescending}})
db.SetPrintIfDSEmpty(true)                                   // print once with no data
db.Columns().SetCount(3)                                     // multi-column layout
```

`SetPageBreak(true)` on an object starts a new page at its top, inside data, group,
title and summary bands.

`SetPrintOn` limits a band or object to some pages, for example
`report.PrintOnFirstPage`. A band that is not printed takes no space. Two rules come
from FastReport .NET: `PrintOnLastPage` needs `r.DoublePass = true`, and odd and even
count from page index 0, so the first page of the document is even. Combine them with
the first and last page flags to print there too:
`PrintOnFirstPage | PrintOnLastPage | PrintOnOddPages`.

`SetSort` takes plain columns, not calculated expressions. It does not change the
order of the slice you registered with `RegisterData`.

---

## Objects

Objects live on a band: `someBand.Objects().Add(obj)`. Every object embeds
`report.ReportComponentBase`, which supplies `SetName`, `SetLeft`, `SetTop`,
`SetWidth`, `SetHeight`, `SetVisible`, `SetBorder`, `SetFill`, `SetCanGrow`,
`SetHyperlink`, `SetVisibleExpression`.

### TextObject

```go
t := object.NewTextObject()
t.SetName("amount")
t.SetText("[Orders.Amount]")
t.SetLeft(0); t.SetTop(0); t.SetWidth(120); t.SetHeight(20)
t.SetVisible(true)
t.SetHorzAlign(object.HorzAlignRight)
t.SetVertAlign(object.VertAlignCenter)
t.SetWordWrap(true)
t.SetTextColor(color.RGBA{R: 0x33, G: 0x33, B: 0x33, A: 255})

f := style.DefaultFont()
f.Size = 12
f.Style |= style.FontStyleBold
t.SetFont(f)
```

Conditional styling:

```go
t.AddHighlight(style.HighlightCondition{
	Expression:    "[Orders.Amount] < 0",
	Visible:       true,
	ApplyTextFill: true,                          // only Apply*-flagged fields are used
	TextFillColor: color.RGBA{R: 200, A: 255},
})
```

### PictureObject

```go
p := object.NewPictureObject()
p.SetName("logo")
p.SetImageData(pngBytes) // or SetImageDataWithFormat(b, object.ImageFormatPng)
p.SetLeft(0); p.SetTop(0); p.SetWidth(120); p.SetHeight(60)
p.SetVisible(true)
p.SetSizeMode(object.SizeModeZoom) // Normal, StretchImage, AutoSize, CenterImage, Zoom
```

Bind an image column instead with `p.SetDataColumn("Employees.Photo")`.

### BarcodeObject

```go
bc := barcode.NewBarcodeObject()
bc.SetName("qr")
bc.Barcode = barcode.NewBarcodeByType(barcode.BarcodeTypeQR) // symbology
bc.SetText("https://example.com")                            // or SetExpression / SetDataColumn
bc.SetLeft(0); bc.SetTop(0); bc.SetWidth(100); bc.SetHeight(100)
bc.SetVisible(true)
```

The object auto-sizes to fit the symbology, so give the band enough height (or
call `bc.SetAutoSize(false)`). Types include `Code39`, `Code128`, `EAN8`,
`EAN13`, `UPCA`, `QR`, `PDF417`, `DataMatrix`, `Aztec`, `MaxiCode`, `PostNet`,
`ITF14`, `Codabar`, `MSI`, `Plessey`, `Pharmacode`, `GS1` variants.

### Other objects

`object.NewLineObject()`, `object.NewShapeObject()`,
`object.NewCheckBoxObject()`, `object.NewRichObject()`,
`object.NewHtmlObject()`, `object.NewZipCodeObject()`,
`object.NewCellularTextObject()`, `object.NewMSChartObject()`,
`object.NewAdvMatrixObject()`, `object.NewSubreportObject()`,
`gauge.NewGaugeObject()`, `table.NewTableObject()`, `matrix.New()`,
`crossview.NewCrossViewObject()`.

Note the two that are not in `object`: gauges live in `gauge`, and the matrix
constructor is `matrix.New()`, not `matrix.NewMatrixObject()`.

---

## Units and coordinates

| Value | Unit |
|-------|------|
| `ReportPage.PaperWidth` / `PaperHeight` | millimetres (A4 default: 210 × 297) |
| `ReportPage.LeftMargin` / `Top` / `Right` / `Bottom` | millimetres (default 10) |
| Band `Height`, object `Left` / `Top` / `Width` / `Height` | **screen pixels at 96 DPI** |

`units.Millimeters` is the conversion constant (3.78 px/mm):

```go
func mm(v float32) float32 { return v * units.Millimeters }

t.SetWidth(mm(60))  // 60 mm wide
t.SetWidth(60)      // 60 px ≈ 15.9 mm — usually a mistake
```

`units.ToPixels(v, units.PageUnitsInches)` and `units.FromPixels` convert other
units. Object coordinates are relative to the band, not the page.

The usable width of a default A4 page is `(210 − 10 − 10) × 3.78 ≈ 718 px`.

---

## Formatting values

Attach one `format.Format` to a `TextObject` with `SetFormat`:

```go
t.SetFormat(&format.CurrencyFormat{
	DecimalDigits:    2,
	DecimalSeparator: ".",
	GroupSeparator:   ",",
	CurrencySymbol:   "$",
	PositivePattern:  0, // $n
	NegativePattern:  1, // -$n
})
```

To give each expression in a text its own format, pass a `*format.Collection`
to `SetFormats`: the first format applies to the first expression, and so on.
Expressions without a format of their own use the first one.

Available formats:

| Type | Key fields |
|------|-----------|
| `format.NumberFormat` | `DecimalDigits`, `DecimalSeparator`, `GroupSeparator`, `NegativePattern` |
| `format.CurrencyFormat` | as above plus `CurrencySymbol`, `PositivePattern` |
| `format.PercentFormat` | `DecimalDigits`, `PercentSymbol`, `PositivePattern`, `NegativePattern` — input is a fraction (0.25 → 25%) |
| `format.DateFormat` | `Format` — a Go layout (`"2006-01-02"`) **or** a .NET pattern (`"d"`, `"dd/MM/yyyy"`) |
| `format.TimeFormat` | `Format` — a Go layout (`"15:04:05"`) **or** a .NET pattern (`"t"`, `"HH:mm"`) |
| `format.BooleanFormat` | `TrueText`, `FalseText` |
| `format.CustomFormat` | `Format` — a .NET pattern (`"#,##0.00"`, `"0.0%"`, `"N2"`, `"dd/MM/yyyy"`), or a Go `fmt` verb when it starts with `%` (`"%.2f"`) |
| `format.GeneralFormat` | default `fmt`-style rendering |

The `Format(...)` expression function does the same job inline:
`[Format([Orders.Amount], "0.00")]`. It also takes the C# argument order:
`[Format("{0:N2} of {1:N2}", [Orders.Paid], [Orders.Amount])]`.

`format.SetLocale("de-DE")` changes separators globally.

---

## Totals and aggregates

```go
dict.AddAggregateTotal(&data.AggregateTotal{
	Name:            "RegionTotal",
	Expression:      "[Orders.Amount]",   // evaluated per row
	TotalType:       data.TotalTypeSum,
	Evaluator:       "Data1",             // DataBand name that drives it
	PrintOn:         "GroupFooter1",      // band name it prints on
	ResetAfterPrint: true,                // subtotal rather than running total
})
```

Then reference it as `[RegionTotal]` in any text object.

| `TotalType` | Aggregate |
|-------------|-----------|
| `TotalTypeSum` | sum |
| `TotalTypeMin` / `TotalTypeMax` | extremes |
| `TotalTypeAvg` | average |
| `TotalTypeCount` | non-nil count (leave `Expression` empty) |
| `TotalTypeCountDistinct` | distinct non-nil count |

Optional fields: `EvaluateCondition` (per-row filter expression),
`IncludeInvisibleRows`, `ResetOnReprint`.

A row is added after its data band has been printed, and `ResetAfterPrint` resets
the total after the `PrintOn` band, whichever band that is (a page footer gives a
total per page). A data band that prints the total it drives therefore shows the
total of the rows before it.

An empty `Evaluator` accumulates over every data band — a grand total.

---

## Exporters

Every exporter follows the same shape:

```go
exp := pdf.NewExporter()
exp.Title = "Invoice"
err := exp.Export(r.PreparedPages(), w)   // w is any io.Writer
```

| Package | Constructor | Notable options |
|---------|-------------|-----------------|
| `export/html` | `html.NewExporter()` | `Title`, `EmbedCSS`, `InlineStyles`, `SanitizeHTML`, `Layers`, `Scale`, `Mode` (single file / multi-page / navigator), `OutputDir`, `BaseName` |
| `export/pdf` | `pdf.NewExporter()` | `Title`, `Author`, `Subject`, `Keywords`, `UseCMYK`, `ImageDpi`, `JpegQuality`, `AddFont` |
| `export/image` | `image.NewExporter()` | `Format` (PNG/JPEG/GIF/BMP/TIFF), `ResolutionX/Y`, `Scale`, `SeparateFiles`, `PageWriter`, `MultiFrameTiff`, `BackgroundColor` |
| `export/xlsx` | `xlsx.NewExporter()` | `SheetName` |
| `export/csv` | `csv.NewExporter()` | `Separator`, `HeaderRow`, `EscapeFormulas` (against formulas in cells opened with Excel) |
| `export/rtf` | `rtf.NewExporter()` | WYSIWYG text frames in twips |
| `export/svg` | `svg.NewExporter()` | `Title`, `EmbedFonts` |

The image exporter makes one image per page. To export several pages, give each
page its own file with `PageWriter`, or set `SeparateFiles = false` to combine
the pages into one tall image. With neither, exporting more than one page returns
an error (earlier versions wrote the images one after the other into `w`):

```go
exp := image.NewExporter()
exp.Format = image.ImageFormatPNG
exp.PageWriter = func(page int) (io.WriteCloser, error) {
	return os.Create(fmt.Sprintf("report-%d.png", page))
}
err := exp.Export(r.PreparedPages(), nil)
```

The image handlers of the `web` package return one PNG with all selected pages
combined; `?pages=2` selects a single page. The combined image is limited to
`web.DefaultMaxImagePixels` (50 million pixels, about 55 A4 pages at 96 dpi),
because the server holds it in memory: a request for more pages gets status 400,
also when it has no `?pages=`. A single page is never limited. Set another limit
with the option `web.WithMaxImagePixels(n)` (0 = no limit); for the exporter
itself it is `MaxCombinedPixels`, which has no limit by default.

All `web` handlers reply with status 400 to a malformed `?pages=` value. A
`HandlerOptions.ErrorHandler` recognises both cases with
`errors.Is(err, web.ErrBadRequest)`.

The HTML exporter writes HTML objects, text objects with HTML tags and SVG
objects unchanged, as FastReport .NET does. When such texts can contain data you
do not trust, set `SanitizeHTML`:

```go
exp := html.NewExporter()
exp.SanitizeHTML = true
```

Then only the tags `b i u s strike sub sup br p span font a` with the attributes
`style color face size href` stay markup, everything else shows as text, and SVG
is embedded as an `<img>`. In `style`, only colors, the font properties,
`text-decoration` and `text-align` are kept. Link targets are checked with or without this option: URLs with
a scheme other than http, https, mailto, tel, ftp or file are dropped.

PDF text uses the embedded Go fonts unless you supply TrueType fonts. Do so for
exact Arial/Times metrics and for scripts the Go fonts lack (CJK, Thai, …):

```go
ttf, err := os.ReadFile("fonts/NotoSansThai-Regular.ttf")
if err != nil { return err }
exp := pdf.NewExporter()
// family as used in the report, bold, italic
if err := exp.AddFont("Tahoma", false, false, ttf); err != nil { return err }
```

A missing style falls back to the family's regular font. OpenType/CFF fonts and
collections (`.ttc`) are rejected, and there is no Arabic/Indic shaping. The
whole font is embedded: make sure its licence allows that.

All exporters embed `export.ExportBase`, which adds:

```go
exp.PageRange = export.PageRangeCustom
exp.PageNumbers = "1,3-5"          // subset of pages
exp.Zoom = 1.5                     // scale content
exp.OnProgress = func(page, total int) { log.Printf("%d/%d", page, total) }
```

Writing to a file — either open it yourself, or use `ExportToFile`:

```go
f, err := os.Create("report.pdf")
if err != nil { return err }
defer f.Close()
err = pdf.NewExporter().Export(r.PreparedPages(), f)

// equivalently
exp := pdf.NewExporter()
err = exp.ExportToFile(r.PreparedPages(), "report.pdf", exp)
```

`exp.ExportAndZip(pp, "report.html", exp, w)` writes a ZIP archive — useful for
the HTML multi-page mode, which emits several files.

---

## Concurrency

**Safe:** rendering many reports at once, each with its own `*Report`,
data sources, and `PreparedPages`. Package-level state (font cache, type
registry, locale, blob stores) is mutex-guarded.

```go
var wg sync.WaitGroup
for _, job := range jobs {
	wg.Add(1)
	go func(j Job) {
		defer wg.Done()
		r := reportpkg.NewReport()      // one Report per goroutine
		// … load, bind, Prepare, Export …
	}(job)
}
wg.Wait()
```

**Not safe:** sharing a single `*Report`, `DataSource`, `Dictionary`, or
`PreparedPages` between goroutines. These hold per-run cursor and expression
state and have no internal locking. Build a new `Report` per request.

Cancellation: `r.PrepareWithContext(ctx)`, or `engine.RunOptions{Context: ctx}`.
The engine stops after the current band and returns an error for which
`errors.Is(err, ctx.Err())` holds; `r.PreparedPages()` is not updated.

`r.Abort()` stops a running report from another goroutine. That is not an error:
`Prepare` returns nil, `r.PreparedPages()` holds the pages made so far, and
`r.Aborted()` is true until the next run. An `Abort` before the run starts is
lost, so use a context when that can happen.

`r.MaxPages` stops the run at a page limit, also without an error. With
`r.DoublePass`, `[TotalPages]` is then the number of pages kept.

CI runs the test suite under `go test -race`.

---

## Errors and troubleshooting

| Symptom | Cause | Fix |
|---------|-------|-----|
| `no engine registered — import the engine package` | `engine` not linked in | add `_ "…/engine"` |
| `data source: not initialized` | `Init()` not called | call `ds.Init()` after configuring the source |
| `data source %q: …` from `Prepare` | source failed to initialise | check file path / JSON / SQL query |
| Data band prints no rows | alias mismatch, or `RowCount() == 0` | compare `db.DataSourceAlias()` with `ds.Alias()` |
| Objects or data missing after `Load`, no error | element type not supported, e.g. `MsSqlDataConnection` or plugin objects | print `r.LoadWarnings()`; register the data yourself |
| Rows appear twice | data band added to both the page and a group | add only the group header to the page |
| `filter of band …` or `visible expression: …` from `Prepare` | the expression cannot be evaluated, e.g. an unknown name | correct it; test it with `r.Calc` |
| `[Name]` is printed as is | unknown name, or custom source missing `Columns` | check the name with `r.Calc`; implement `Columns` |
| Only the first group shows data | custom source missing `SetCurrentRowNo`/`Prior` | implement both |
| `[TotalPages]` renders `0` | single-pass run | set `r.DoublePass = true` |
| Total renders empty | registered with `AddTotal` | use `AddAggregateTotal` |
| Objects crammed top-left | millimetre values used as pixels | multiply by `units.Millimeters` |
| Barcode renders blank | band shorter than the auto-sized barcode | raise band height or `SetAutoSize(false)` |
| Empty export, no error | no visible pages | check `PreparedPages().Count()` and band `Visible` |

Debug helpers: `r.PreparedPages().Count()`, `r.TextExpressions()` (every
expression in the report), `r.Calc(expr)` to test one expression, and
`e.AddStateHandler(func(sender any, s engine.EngineState) { … })` to trace the
run.

---

## Known limitations

- **`.frx` scripts run only in small part.** Of a C# `ScriptText`, the engine runs
  `BeforePrint` handlers of bands, once per printed band and also when the band is
  hidden (they can set class fields, which texts show as `[field]`; not on data
  bands with columns printed across then down), `BeforePrint` handlers of
  matrix cells (the cell's `Text`, and `Fill` and `Visible` of shapes in it), and
  functions used as a sort key in a group. Common `ManualBuild` table loops are
  recognised. Statements are assignments (also `+=`, `-=`, `*=`, `/=`, `++`,
  `--`), `if`/`else`, `for`, `while`, `do`, `foreach` over a `List` or `string[]`,
  `break`, `continue`, `return` and `List`/`Hashtable` `Add`. A method ends after
  100,000 loop rounds, so an endless loop cannot hang the report. Numbers are
  floating-point: `7 / 2` gives 3.5. Everything else is skipped without an error:
  `switch`, other events and objects, and VB. Port such logic to
  `r.RegisterFunction`, the `OnStartReport` / `OnFinishReport` callbacks or
  `TableObject.ManualBuild`.
- **Interactive features are inert.** Drill-down, hyperlink navigation, and
  dialog pages exist in the object model but there is no preview UI.
- **PDF image resampling.** `ImageDpi` and `JpegQuality` are stored for
  compatibility; images are embedded as-is.
- **SVG objects and maps are not drawn in PDF and image output.** `SVGObject` shows
  only in HTML and SVG; `MapObject` is not drawn by any exporter.
- **CSV and XLSX are grid approximations.** Objects are grouped into rows by Y
  coordinate and columns by X; complex layouts do not round-trip exactly.

---

## Package map

| Package | Use it for |
|---------|-----------|
| `reportpkg` | `Report`, `ReportPage`, load/save `.frx`, `Prepare`, `Calc` |
| `engine` | `ReportEngine` when you need `RunOptions`, state handlers, or manual band control |
| `data` | `Dictionary`, `Parameter`, `DataSource`, `AggregateTotal`, `Relation` |
| `data/json`, `data/xml`, `data/csv`, `data/sql` | concrete data sources |
| `band` | the 13 band types |
| `object` | `TextObject`, `PictureObject`, shapes, gauges, charts |
| `barcode`, `table`, `matrix`, `crossview`, `gauge` | specialised report objects |
| `chart` | chart rendering primitives used by `object.MSChartObject` |
| `style` | `Font`, `Border`, `Fill`, `StyleSheet`, `HighlightCondition` |
| `format` | value formatters |
| `functions` | the built-in expression function set |
| `units` | mm/inch ↔ pixel conversion |
| `preview` | `PreparedPages` and friends — the engine's output |
| `export/*` | output filters |

Full API: `go doc github.com/andrewloable/go-fastreport/<package>`.

## Examples in this repository

| Directory | Shows |
|-----------|-------|
| [`examples/report_from_structs`](examples/report_from_structs) | code-built grouped report from a Go slice, HTML + PDF |
| [`examples/frx_json`](examples/frx_json) | load `.frx`, bind JSON, report parameters |
| [`examples/simple_html_report`](examples/simple_html_report) | minimal code-built report |
| [`examples/frx_to_html`](examples/frx_to_html) | batch-convert the `test-reports/` corpus |
| [`examples/frx_to_pdf`](examples/frx_to_pdf) | `.frx` to PDF |
| [`examples/json_datasource`](examples/json_datasource) | JSON source standalone |
| [`examples/xml_datasource`](examples/xml_datasource) | XML source standalone |
